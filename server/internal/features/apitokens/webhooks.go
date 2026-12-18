package apitokens

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Events : événements proposés aux webhooks.
var Events = []string{"ticket.created", "ticket.updated", "ticket.status_changed", "ticket.commented", "ci.created", "ci.updated", "ci.deleted"}

// Retries : délais entre les nouvelles tentatives (3 au plus).
var Retries = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute}

// KeepDeliveries : livraisons conservées par webhook.
const KeepDeliveries = 200

// Sign : signature HMAC-SHA256 du corps, au format « sha256=<hex> ».
func Sign(secret, body []byte) string {
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Envelope : corps envoyé au webhook.
type Envelope struct {
	Event      string    `json:"event"`
	DeliveryID string    `json:"delivery_id"`
	SentAt     time.Time `json:"sent_at"`
	Data       any       `json:"data"`
}

type hook struct {
	ID     string
	Name   string
	URL    string
	Secret []byte
}

var hookClient = &http.Client{
	Timeout: 10 * time.Second,
	// Pas de redirection suivie : la signature vaut pour l'adresse configurée.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// onEvent : abonné au bus d'événements interne.
func (f *feature) onEvent(ctx context.Context, event string, payload any) {
	if !slices.Contains(Events, event) {
		return
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, name, url, secret_enc FROM webhooks WHERE enabled AND $1 = ANY(events)`, event)
	if err != nil {
		return
	}
	var hooks []hook
	for rows.Next() {
		var h hook
		var enc []byte
		if rows.Scan(&h.ID, &h.Name, &h.URL, &enc) != nil {
			continue
		}
		if h.Secret, err = f.d.Secrets.Open(enc); err == nil {
			hooks = append(hooks, h)
		}
	}
	rows.Close()
	for _, h := range hooks {
		go f.deliver(context.WithoutCancel(ctx), h, event, payload, Retries)
	}
}

// DeliverTo envoie un événement à un webhook désigné par son nom (règles du ticketing).
func (f *feature) DeliverTo(ctx context.Context, name, event string, payload any) error {
	var id string
	err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM webhooks WHERE enabled AND lower(name)=lower($1) ORDER BY created_at LIMIT 1`, name).Scan(&id)
	if core.IsNoRows(err) {
		return core.ErrNotFound("Webhook introuvable ou désactivé : " + name)
	}
	if err != nil {
		return err
	}
	h, err := f.loadHook(ctx, id)
	if err != nil {
		return err
	}
	go f.deliver(context.WithoutCancel(ctx), h, event, payload, Retries)
	return nil
}

// deliver envoie un événement avec nouvelles tentatives et note le résultat.
func (f *feature) deliver(ctx context.Context, h hook, event string, payload any, retries []time.Duration) (int, string) {
	var id string
	if err := f.d.DB.QueryRow(ctx, `INSERT INTO webhook_deliveries(webhook_id, event) VALUES ($1,$2) RETURNING id::text`, h.ID, event).Scan(&id); err != nil {
		return 0, err.Error()
	}
	body, err := json.Marshal(Envelope{Event: event, DeliveryID: id, SentAt: time.Now().UTC(), Data: payload})
	if err != nil {
		return 0, err.Error()
	}
	var status int
	var msg string
	for attempt := 0; ; attempt++ {
		start := time.Now()
		status, msg = post(ctx, h, event, id, body)
		ok := status >= 200 && status < 300
		_, _ = f.d.DB.Exec(ctx, `UPDATE webhook_deliveries SET status=$2, ok=$3, attempts=$4, error=$5, duration_ms=$6, finished_at=CASE WHEN $3 OR $7 THEN now() END WHERE id=$1`,
			id, status, ok, attempt+1, msg, time.Since(start).Milliseconds(), attempt >= len(retries))
		if ok || attempt >= len(retries) {
			break
		}
		select {
		case <-ctx.Done():
			return status, msg
		case <-time.After(retries[attempt]):
		}
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM webhook_deliveries WHERE webhook_id=$1 AND id NOT IN
		(SELECT id FROM webhook_deliveries WHERE webhook_id=$1 ORDER BY created_at DESC LIMIT $2)`, h.ID, KeepDeliveries)
	return status, msg
}

func post(ctx context.Context, h hook, event, id string, body []byte) (int, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Regie-Webhook")
	req.Header.Set("X-Regie-Event", event)
	req.Header.Set("X-Regie-Delivery", id)
	req.Header.Set("X-Regie-Signature", Sign(h.Secret, body))
	res, err := hookClient.Do(req)
	if err != nil {
		return 0, short(err.Error())
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return res.StatusCode, fmt.Sprintf("réponse HTTP %d", res.StatusCode)
	}
	return res.StatusCode, ""
}

func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

// ---------- API ----------

type hookView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	URL        string     `json:"url"`
	Events     []string   `json:"events"`
	Enabled    bool       `json:"enabled"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastAt     *time.Time `json:"last_at"`
	LastOK     *bool      `json:"last_ok"`
	LastStatus *int       `json:"last_status"`
	Failures   int        `json:"failures_24h"`
}

func (f *feature) listHooks(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT h.id::text, h.name, h.url, h.events, h.enabled, h.created_by, h.created_at,
		l.created_at, l.ok, l.status,
		(SELECT count(*) FROM webhook_deliveries d WHERE d.webhook_id=h.id AND NOT d.ok AND d.finished_at IS NOT NULL AND d.created_at > now() - interval '24 hours')
		FROM webhooks h LEFT JOIN LATERAL (SELECT created_at, ok, status FROM webhook_deliveries d WHERE d.webhook_id=h.id ORDER BY created_at DESC LIMIT 1) l ON true
		ORDER BY h.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []hookView{}
	for rows.Next() {
		var h hookView
		if err := rows.Scan(&h.ID, &h.Name, &h.URL, &h.Events, &h.Enabled, &h.CreatedBy, &h.CreatedAt, &h.LastAt, &h.LastOK, &h.LastStatus, &h.Failures); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, h)
	}
	core.OK(w, map[string]any{"webhooks": out, "events": Events})
}

func (f *feature) saveHook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name         string   `json:"name"`
		URL          string   `json:"url"`
		Events       []string `json:"events"`
		Enabled      *bool    `json:"enabled"`
		RotateSecret bool     `json:"rotate_secret"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name, in.URL = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
		core.Fail(w, r, core.ErrBadRequest("Adresse invalide : https://… attendu (sans identifiants dans l'adresse)"))
		return
	}
	if len(in.Events) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Choisissez au moins un événement"))
		return
	}
	for _, e := range in.Events {
		if !slices.Contains(Events, e) {
			core.Fail(w, r, core.ErrBadRequest("Événement inconnu : "+e))
			return
		}
	}
	enabled := in.Enabled == nil || *in.Enabled
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var secret string
	if id == "" || in.RotateSecret {
		secret = "whsec_" + core.RandomToken(24)
	}
	var enc []byte
	if secret != "" {
		if enc, err = f.d.Secrets.Seal([]byte(secret)); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO webhooks(name, url, events, secret_enc, enabled, created_by) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`,
			in.Name, in.URL, in.Events, enc, enabled, rbac.From(ctx).Username).Scan(&id)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = f.d.DB.Exec(ctx, `UPDATE webhooks SET name=$2, url=$3, events=$4, enabled=$5, secret_enc=coalesce($6, secret_enc) WHERE id::text=$1`,
			id, in.Name, in.URL, in.Events, enabled, enc)
		if err == nil && tag.RowsAffected() == 0 {
			err = core.ErrNotFound("Webhook introuvable")
		}
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "webhook.save", in.Name, "", map[string]any{"url": in.URL, "events": in.Events, "enabled": enabled, "secret_rotated": secret != ""}); err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"id": id}
	if secret != "" {
		out["secret"] = secret // affiché une seule fois
	}
	core.OK(w, out)
}

func (f *feature) deleteHook(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM webhooks WHERE id::text=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		if core.IsNoRows(err) {
			err = core.ErrNotFound("Webhook introuvable")
		}
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "webhook.delete", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) loadHook(ctx context.Context, id string) (hook, error) {
	var h hook
	var enc []byte
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, url, secret_enc FROM webhooks WHERE id::text=$1`, id).Scan(&h.ID, &h.Name, &h.URL, &enc)
	if core.IsNoRows(err) {
		return h, core.ErrNotFound("Webhook introuvable")
	}
	if err != nil {
		return h, err
	}
	h.Secret, err = f.d.Secrets.Open(enc)
	return h, err
}

// testHook envoie un événement « ping » (une seule tentative) et rend le résultat.
func (f *feature) testHook(w http.ResponseWriter, r *http.Request) {
	h, err := f.loadHook(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	status, msg := f.deliver(r.Context(), h, "ping", map[string]any{"message": "Test de webhook depuis Régie", "webhook": h.Name}, nil)
	core.OK(w, map[string]any{"ok": status >= 200 && status < 300, "status": status, "error": msg})
}

func (f *feature) deliveries(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, event, status, ok, attempts, error, duration_ms, created_at, finished_at
		FROM webhook_deliveries WHERE webhook_id::text=$1 ORDER BY created_at DESC LIMIT $2`, chi.URLParam(r, "id"), KeepDeliveries)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type delivery struct {
		ID         string     `json:"id"`
		Event      string     `json:"event"`
		Status     int        `json:"status"`
		OK         bool       `json:"ok"`
		Attempts   int        `json:"attempts"`
		Error      string     `json:"error"`
		DurationMS int        `json:"duration_ms"`
		CreatedAt  time.Time  `json:"created_at"`
		FinishedAt *time.Time `json:"finished_at"`
	}
	out := []delivery{}
	for rows.Next() {
		var d delivery
		if err := rows.Scan(&d.ID, &d.Event, &d.Status, &d.OK, &d.Attempts, &d.Error, &d.DurationMS, &d.CreatedAt, &d.FinishedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	core.OK(w, out)
}
