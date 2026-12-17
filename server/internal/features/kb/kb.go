// Package kb (1.5) : base de connaissances. Articles pour les techniciens ou
// publics (portail), erreurs connues reliées aux incidents (gestion des
// problèmes légère), suggestions pendant la saisie d'un ticket, création d'un
// article à partir d'un ticket résolu.
package kb

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/portal"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "kb", Order: 60, Register: register, RegisterPublic: registerPublic})
}

type feature struct{ d *deps.Deps }

// Article : article ou erreur connue.
type Article struct {
	ID             string    `json:"id"`
	Ref            string    `json:"ref"`
	Kind           string    `json:"kind"` // article | known_error
	Title          string    `json:"title"`
	Body           string    `json:"body"`
	Symptoms       string    `json:"symptoms"`
	Cause          string    `json:"cause"`
	Workaround     string    `json:"workaround"`
	KEStatus       string    `json:"ke_status"` // open | fixed
	Category       string    `json:"category"`
	Tags           []string  `json:"tags"`
	Public         bool      `json:"public"`
	Status         string    `json:"status"` // draft | published
	SourceTicketID *string   `json:"source_ticket_id"`
	SourceRef      string    `json:"source_ticket_ref,omitempty"`
	Views          int       `json:"views"`
	Helpful        int       `json:"helpful"`
	Unhelpful      int       `json:"unhelpful"`
	Tickets        int       `json:"ticket_count"`
	OpenTickets    int       `json:"open_ticket_count"`
	CreatedBy      string    `json:"created_by"`
	UpdatedBy      string    `json:"updated_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

const cols = `a.id, a.ref, a.kind, a.title, a.body, a.symptoms, a.cause, a.workaround, a.ke_status, a.category, a.tags,
	a.public, a.status, a.source_ticket_id, coalesce(st.ref,''), a.views, a.helpful, a.unhelpful,
	(SELECT count(*) FROM kb_ticket_links l WHERE l.article_id=a.id),
	(SELECT count(*) FROM kb_ticket_links l JOIN tickets t ON t.id=l.ticket_id WHERE l.article_id=a.id AND t.status NOT IN ('resolved','closed','rejected','cancelled')),
	a.created_by, a.updated_by, a.created_at, a.updated_at`

const from = ` FROM kb_articles a LEFT JOIN tickets st ON st.id = a.source_ticket_id`

func scan(row pgx.Row) (Article, error) {
	var a Article
	err := row.Scan(&a.ID, &a.Ref, &a.Kind, &a.Title, &a.Body, &a.Symptoms, &a.Cause, &a.Workaround, &a.KEStatus, &a.Category, &a.Tags,
		&a.Public, &a.Status, &a.SourceTicketID, &a.SourceRef, &a.Views, &a.Helpful, &a.Unhelpful, &a.Tickets, &a.OpenTickets,
		&a.CreatedBy, &a.UpdatedBy, &a.CreatedAt, &a.UpdatedAt)
	a.Tags = core.NonNil(a.Tags)
	return a, err
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("kb.read"))
		r.Get("/api/kb", f.list)
		r.Get("/api/kb/suggest", f.suggest)
		r.Get("/api/kb/{id}", f.get)
		r.Get("/api/kb/ticket/{ticketID}", f.forTicket)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("kb.write"))
		r.Post("/api/kb", f.create)
		r.Put("/api/kb/{id}", f.update)
		r.Delete("/api/kb/{id}", f.remove)
		r.With(rbac.Require("tickets.read")).Post("/api/kb/from-ticket/{ticketID}", f.fromTicket)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("kb.read"), rbac.Require("tickets.write"))
		r.Post("/api/kb/{id}/tickets/{ticketID}", f.link)
		r.Delete("/api/kb/{id}/tickets/{ticketID}", f.unlink)
	})
}

func registerPublic(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(portal.RequireContact(d))
		r.Get("/api/portal/kb", f.portalList)
		r.Get("/api/portal/kb/{id}", f.portalGet)
		r.Post("/api/portal/kb/{id}/vote", f.portalVote)
	})
}

// ---------- Console ----------

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p := core.ParsePage(r)
	var args []any
	where := []string{"TRUE"}
	rank := "0::real"
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		args = append(args, SearchQuery(s, true), core.LikePattern(s))
		where = append(where, fmt.Sprintf("((%s <> '' AND a.tsv @@ to_tsquery('french', $%d)) OR a.title ILIKE $%d OR a.ref ILIKE $%d)", ph(len(args)-1), len(args)-1, len(args), len(args)))
		rank = fmt.Sprintf("CASE WHEN %s <> '' THEN ts_rank(a.tsv, to_tsquery('french', $%d)) ELSE 0 END", ph(len(args)-1), len(args)-1)
	}
	for _, k := range []string{"kind", "status", "category"} {
		if v := q.Get(k); v != "" {
			args = append(args, v)
			where = append(where, fmt.Sprintf("a.%s = $%d", k, len(args)))
		}
	}
	if v := q.Get("public"); v == "1" || v == "0" {
		where = append(where, "a.public = "+map[string]string{"1": "true", "0": "false"}[v])
	}
	if q.Get("ke_open") == "1" {
		where = append(where, "a.kind = 'known_error' AND a.ke_status = 'open'")
	}
	w2 := strings.Join(where, " AND ")
	var total int
	if err := f.d.DB.QueryRow(r.Context(), `SELECT count(*)`+from+` WHERE `+w2, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	args = append(args, p.PerPage, p.Offset())
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+cols+from+` WHERE `+w2+
		fmt.Sprintf(` ORDER BY %s DESC, a.updated_at DESC LIMIT $%d OFFSET $%d`, rank, len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Article{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		a.Body = excerpt(a.Body, 240)
		out = append(out, a)
	}
	core.OK(w, core.NewPaged(out, total, p))
}

// ph : paramètre positionnel n (pour comparer la requête construite à ”).
func ph(n int) string { return fmt.Sprintf("$%d", n) }

// mdMarks : balises Markdown retirées des extraits (titres, listes, gras, code).
var mdMarks = regexp.MustCompile(`(?m)^\s*(#{1,6}|[-*+]|\d+[.)]|>)\s+|\*\*|` + "`" + `{1,3}|\[([^\]]*)\]\([^)]*\)`)

func excerpt(s string, n int) string {
	s = mdMarks.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "[") {
			return m[1:strings.Index(m, "]")]
		}
		return ""
	})
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// suggest : articles publiés les plus proches d'un texte (titre + description d'un ticket).
func (f *feature) suggest(w http.ResponseWriter, r *http.Request) {
	out, err := f.search(r.Context(), r.URL.Query().Get("q"), false, 5)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

type suggestion struct {
	ID       string  `json:"id"`
	Ref      string  `json:"ref"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Excerpt  string  `json:"excerpt"`
	Public   bool    `json:"public"`
	KEStatus string  `json:"ke_status"`
	Rank     float32 `json:"rank"`
}

func (f *feature) search(ctx context.Context, text string, publicOnly bool, limit int) ([]suggestion, error) {
	out := []suggestion{}
	tq := SearchQuery(text, true)
	if tq == "" {
		return out, nil
	}
	pub := ""
	if publicOnly {
		pub = " AND public"
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id, ref, kind, title, CASE WHEN symptoms <> '' THEN symptoms ELSE body END, public, ke_status,
		ts_rank(tsv, to_tsquery('french', $1)) AS rk
		FROM kb_articles WHERE status = 'published'`+pub+` AND tsv @@ to_tsquery('french', $1)
		ORDER BY rk DESC, helpful - unhelpful DESC LIMIT $2`, tq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s suggestion
		if err := rows.Scan(&s.ID, &s.Ref, &s.Kind, &s.Title, &s.Excerpt, &s.Public, &s.KEStatus, &s.Rank); err != nil {
			return nil, err
		}
		s.Excerpt = excerpt(s.Excerpt, 180)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (f *feature) load(ctx context.Context, id string) (Article, error) {
	a, err := scan(f.d.DB.QueryRow(ctx, `SELECT `+cols+from+` WHERE a.id::text = $1 OR a.ref = $1`, id))
	if core.IsNoRows(err) {
		return a, core.ErrNotFound("Article introuvable")
	}
	return a, err
}

func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	a, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(r.Context(), `UPDATE kb_articles SET views = views + 1 WHERE id = $1`, a.ID)
	type ci struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Class string `json:"class"`
	}
	cis := []ci{}
	if rows, err := f.d.DB.Query(r.Context(), `SELECT c.id, c.name, c.class_id FROM kb_article_cis k JOIN cis c ON c.id = k.ci_id WHERE k.article_id = $1 ORDER BY c.name`, a.ID); err == nil {
		for rows.Next() {
			var c ci
			if rows.Scan(&c.ID, &c.Name, &c.Class) == nil {
				cis = append(cis, c)
			}
		}
		rows.Close()
	}
	type tk struct {
		ID       string    `json:"id"`
		Ref      string    `json:"ref"`
		Title    string    `json:"title"`
		Status   string    `json:"status"`
		Type     string    `json:"type"`
		LinkedAt time.Time `json:"linked_at"`
	}
	tickets := []tk{}
	p := rbac.From(r.Context())
	if p.Can("tickets.read") {
		if rows, err := f.d.DB.Query(r.Context(), `SELECT t.id, t.ref, t.title, t.status, t.type, l.linked_at FROM kb_ticket_links l
			JOIN tickets t ON t.id = l.ticket_id WHERE l.article_id = $1 ORDER BY l.linked_at DESC LIMIT 200`, a.ID); err == nil {
			for rows.Next() {
				var t tk
				if rows.Scan(&t.ID, &t.Ref, &t.Title, &t.Status, &t.Type, &t.LinkedAt) == nil {
					tickets = append(tickets, t)
				}
			}
			rows.Close()
		}
	}
	core.OK(w, map[string]any{"article": a, "cis": cis, "tickets": tickets})
}

// Input : champs modifiables d'un article.
type Input struct {
	Kind       string   `json:"kind"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Symptoms   string   `json:"symptoms"`
	Cause      string   `json:"cause"`
	Workaround string   `json:"workaround"`
	KEStatus   string   `json:"ke_status"`
	Category   string   `json:"category"`
	Tags       []string `json:"tags"`
	Public     bool     `json:"public"`
	Status     string   `json:"status"`
	CIIDs      []string `json:"ci_ids"`
	TicketID   string   `json:"source_ticket_id"`
}

func (in *Input) validate() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 200 {
		return core.ErrBadRequest("Titre obligatoire (200 caractères au plus)")
	}
	if in.Kind == "" {
		in.Kind = "article"
	}
	if in.Kind != "article" && in.Kind != "known_error" {
		return core.ErrBadRequest("Type d'article invalide")
	}
	if in.KEStatus == "" {
		in.KEStatus = "open"
	}
	if in.KEStatus != "open" && in.KEStatus != "fixed" {
		return core.ErrBadRequest("État d'erreur connue invalide")
	}
	if in.Status == "" {
		in.Status = "draft"
	}
	if in.Status != "draft" && in.Status != "published" {
		return core.ErrBadRequest("Statut invalide")
	}
	if len(in.Body)+len(in.Symptoms)+len(in.Cause)+len(in.Workaround) > 200<<10 {
		return core.ErrBadRequest("Article trop long (200 Kio au plus)")
	}
	tags := []string{}
	seen := map[string]bool{}
	for _, t := range in.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !seen[t] && len(t) <= 40 {
			seen[t] = true
			tags = append(tags, t)
		}
	}
	in.Tags = tags
	return nil
}

func (f *feature) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := in.validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.insert(r.Context(), in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	a, err := f.load(r.Context(), id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "kb.create", a.Ref, "", map[string]any{"title": a.Title, "kind": a.Kind, "public": a.Public})
	core.JSON(w, http.StatusCreated, a)
}

func (f *feature) insert(ctx context.Context, in Input) (string, error) {
	who := core.ActorFrom(ctx).Username
	var id string
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var src any
		if in.TicketID != "" {
			src = in.TicketID
		}
		if err := tx.QueryRow(ctx, `INSERT INTO kb_articles(ref, kind, title, body, symptoms, cause, workaround, ke_status, category, tags, public, status, source_ticket_id, created_by, updated_by)
			VALUES ('KB-' || lpad(nextval('kb_seq')::text, 6, '0'), $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13) RETURNING id`,
			in.Kind, in.Title, in.Body, in.Symptoms, in.Cause, in.Workaround, in.KEStatus, in.Category, in.Tags, in.Public, in.Status, src, who).Scan(&id); err != nil {
			return err
		}
		if in.TicketID != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO kb_ticket_links(article_id, ticket_id, linked_by) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, id, in.TicketID, who); err != nil {
				return err
			}
		}
		return setCIs(ctx, tx, id, in.CIIDs)
	})
	return id, err
}

func setCIs(ctx context.Context, tx pgx.Tx, id string, ciIDs []string) error {
	if ciIDs == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM kb_article_cis WHERE article_id = $1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO kb_article_cis(article_id, ci_id) SELECT $1, c.id FROM cis c WHERE c.id::text = ANY($2::text[]) ON CONFLICT DO NOTHING`, id, ciIDs)
	return err
}

func (f *feature) update(w http.ResponseWriter, r *http.Request) {
	a, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var in Input
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := in.validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	who := core.ActorFrom(r.Context()).Username
	err = pgx.BeginFunc(r.Context(), f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `UPDATE kb_articles SET kind=$2, title=$3, body=$4, symptoms=$5, cause=$6, workaround=$7, ke_status=$8,
			category=$9, tags=$10, public=$11, status=$12, updated_by=$13, updated_at=now() WHERE id=$1`,
			a.ID, in.Kind, in.Title, in.Body, in.Symptoms, in.Cause, in.Workaround, in.KEStatus, in.Category, in.Tags, in.Public, in.Status, who); err != nil {
			return err
		}
		return setCIs(r.Context(), tx, a.ID, in.CIIDs)
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "kb.update", a.Ref, "", map[string]any{"title": in.Title, "status": in.Status, "public": in.Public})
	b, err := f.load(r.Context(), a.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, b)
}

func (f *feature) remove(w http.ResponseWriter, r *http.Request) {
	a, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM kb_articles WHERE id = $1`, a.ID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "kb.delete", a.Ref, "", map[string]any{"title": a.Title})
	core.OK(w, map[string]any{"deleted": true})
}

// ticketSource : champs d'un ticket repris dans un article.
type ticketSource struct {
	ID, Ref, Title, Description, Resolution, Category, Type, Status string
}

// articleFromTicket : brouillon interne prérempli à partir d'un ticket résolu.
func articleFromTicket(t ticketSource) Input {
	body := strings.TrimSpace(t.Resolution)
	if body != "" {
		body += "\n\n"
	}
	body += "_Rédigé à partir du ticket " + t.Ref + "._"
	return Input{Kind: "article", Title: t.Title, Symptoms: strings.TrimSpace(t.Description), Body: body,
		Category: t.Category, Status: "draft", TicketID: t.ID, KEStatus: "open"}
}

func (f *feature) loadTicket(ctx context.Context, p *rbac.Principal, id string) (ticketSource, error) {
	var t ticketSource
	err := f.d.DB.QueryRow(ctx, `SELECT id, ref, title, description, resolution, category, type, status FROM tickets WHERE id::text = $1`, id).
		Scan(&t.ID, &t.Ref, &t.Title, &t.Description, &t.Resolution, &t.Category, &t.Type, &t.Status)
	if core.IsNoRows(err) {
		return t, core.ErrNotFound("Ticket introuvable")
	}
	if err != nil {
		return t, err
	}
	// Même périmètre que la fiche ticket : un ticket lié à une machine hors du
	// périmètre du compte reste invisible.
	if !p.Unrestricted() {
		var outside bool
		_ = f.d.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ticket_cis tc JOIN cis c ON c.id = tc.ci_id JOIN machines m ON m.id = c.machine_id
			WHERE tc.ticket_id = $1 AND (m.group_id IS NULL OR NOT (m.group_id::text = ANY($2::text[]))))
			AND NOT EXISTS(SELECT 1 FROM tickets WHERE id = $1 AND assignee_id::text = $3)`, t.ID, core.NonNil(p.GroupIDs), p.UserID).Scan(&outside)
		if outside {
			return t, core.ErrNotFound("Ticket introuvable")
		}
	}
	return t, nil
}

func (f *feature) fromTicket(w http.ResponseWriter, r *http.Request) {
	t, err := f.loadTicket(r.Context(), rbac.From(r.Context()), chi.URLParam(r, "ticketID"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if t.Status != "resolved" && t.Status != "closed" {
		core.Fail(w, r, core.ErrConflict("Le ticket doit être résolu pour en tirer un article"))
		return
	}
	in := articleFromTicket(t)
	if err := in.validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.insert(r.Context(), in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	a, err := f.load(r.Context(), id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "kb.create", a.Ref, "", map[string]any{"title": a.Title, "from_ticket": t.Ref})
	core.JSON(w, http.StatusCreated, a)
}

func (f *feature) forTicket(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	if !p.Can("tickets.read") {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : tickets.read"))
		return
	}
	t, err := f.loadTicket(r.Context(), p, chi.URLParam(r, "ticketID"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+cols+from+` JOIN kb_ticket_links l ON l.article_id = a.id WHERE l.ticket_id = $1 ORDER BY l.linked_at`, t.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	linked := []Article{}
	for rows.Next() {
		a, err := scan(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		a.Body = excerpt(a.Body, 240)
		linked = append(linked, a)
	}
	sugg, err := f.search(r.Context(), t.Title+" "+t.Description, false, 5)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	isLinked := map[string]bool{}
	for _, a := range linked {
		isLinked[a.ID] = true
	}
	filtered := []suggestion{}
	for _, s := range sugg {
		if !isLinked[s.ID] {
			filtered = append(filtered, s)
		}
	}
	core.OK(w, map[string]any{"linked": linked, "suggested": filtered})
}

func (f *feature) link(w http.ResponseWriter, r *http.Request) {
	f.setLink(w, r, true)
}

func (f *feature) unlink(w http.ResponseWriter, r *http.Request) {
	f.setLink(w, r, false)
}

func (f *feature) setLink(w http.ResponseWriter, r *http.Request, on bool) {
	a, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	t, err := f.loadTicket(r.Context(), rbac.From(r.Context()), chi.URLParam(r, "ticketID"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	who := core.ActorFrom(r.Context()).Username
	if on {
		_, err = f.d.DB.Exec(r.Context(), `INSERT INTO kb_ticket_links(article_id, ticket_id, linked_by) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, a.ID, t.ID, who)
		if err == nil {
			label := "Article rattaché : "
			if a.Kind == "known_error" {
				label = "Erreur connue rattachée : "
			}
			_, _ = f.d.DB.Exec(r.Context(), `INSERT INTO ticket_comments(ticket_id, kind, body, author_name) VALUES ($1, 'system', $2, $3)`, t.ID, label+a.Ref+" "+a.Title, who)
		}
	} else {
		_, err = f.d.DB.Exec(r.Context(), `DELETE FROM kb_ticket_links WHERE article_id=$1 AND ticket_id=$2`, a.ID, t.ID)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"linked": on})
}

// ---------- Portail ----------

type publicArticle struct {
	ID         string    `json:"id"`
	Ref        string    `json:"ref"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	Symptoms   string    `json:"symptoms"`
	Workaround string    `json:"workaround"`
	KEStatus   string    `json:"ke_status"`
	Category   string    `json:"category"`
	UpdatedAt  time.Time `json:"updated_at"`
	Voted      *bool     `json:"voted,omitempty"`
}

func (f *feature) portalList(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q != "" {
		out, err := f.search(r.Context(), q, true, 8)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		core.OK(w, out)
		return
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT id, ref, kind, title, CASE WHEN symptoms <> '' THEN symptoms ELSE body END, public, ke_status, 0::real
		FROM kb_articles WHERE status='published' AND public ORDER BY helpful - unhelpful DESC, views DESC, updated_at DESC LIMIT 12`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []suggestion{}
	for rows.Next() {
		var s suggestion
		if err := rows.Scan(&s.ID, &s.Ref, &s.Kind, &s.Title, &s.Excerpt, &s.Public, &s.KEStatus, &s.Rank); err != nil {
			core.Fail(w, r, err)
			return
		}
		s.Excerpt = excerpt(s.Excerpt, 180)
		out = append(out, s)
	}
	core.OK(w, out)
}

func (f *feature) portalGet(w http.ResponseWriter, r *http.Request) {
	var a publicArticle
	// Seuls les articles publiés ET publics existent pour le portail : un article
	// interne répond « introuvable », même désigné par son identifiant.
	err := f.d.DB.QueryRow(r.Context(), `SELECT id, ref, kind, title, body, symptoms, workaround, ke_status, category, updated_at
		FROM kb_articles WHERE (id::text = $1 OR ref = $1) AND status = 'published' AND public`, chi.URLParam(r, "id")).
		Scan(&a.ID, &a.Ref, &a.Kind, &a.Title, &a.Body, &a.Symptoms, &a.Workaround, &a.KEStatus, &a.Category, &a.UpdatedAt)
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Article introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var v bool
	if f.d.DB.QueryRow(r.Context(), `SELECT helpful FROM kb_votes WHERE article_id=$1 AND contact_id::text=$2`, a.ID, portal.ContactID(r.Context())).Scan(&v) == nil {
		a.Voted = &v
	}
	_, _ = f.d.DB.Exec(r.Context(), `UPDATE kb_articles SET views = views + 1 WHERE id = $1`, a.ID)
	core.OK(w, a)
}

func (f *feature) portalVote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Helpful bool `json:"helpful"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	contact := portal.ContactID(r.Context())
	err := pgx.BeginFunc(r.Context(), f.d.DB, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(r.Context(), `SELECT id FROM kb_articles WHERE id::text=$1 AND status='published' AND public FOR UPDATE`, chi.URLParam(r, "id")).Scan(&id); err != nil {
			if core.IsNoRows(err) {
				return core.ErrNotFound("Article introuvable")
			}
			return err
		}
		var prev *bool
		var p bool
		if tx.QueryRow(r.Context(), `SELECT helpful FROM kb_votes WHERE article_id=$1 AND contact_id::text=$2`, id, contact).Scan(&p) == nil {
			prev = &p
		}
		if prev != nil && *prev == in.Helpful {
			return nil
		}
		if prev != nil {
			col := "unhelpful"
			if *prev {
				col = "helpful"
			}
			if _, err := tx.Exec(r.Context(), `UPDATE kb_articles SET `+col+` = greatest(`+col+` - 1, 0) WHERE id=$1`, id); err != nil {
				return err
			}
		}
		col := "unhelpful"
		if in.Helpful {
			col = "helpful"
		}
		if _, err := tx.Exec(r.Context(), `UPDATE kb_articles SET `+col+` = `+col+` + 1 WHERE id=$1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO kb_votes(article_id, contact_id, helpful) VALUES ($1,$2::uuid,$3)
			ON CONFLICT (article_id, contact_id) DO UPDATE SET helpful = EXCLUDED.helpful`, id, contact, in.Helpful)
		return err
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"helpful": in.Helpful})
}
