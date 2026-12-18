// Package portal (lot L20) : portail utilisateur. Les contacts de la CMDB s'y
// connectent avec un compte local (invitation par courriel, mot de passe argon2id,
// TOTP facultatif ou imposé) pour ouvrir et suivre leurs tickets, commander dans
// le catalogue de demandes et consulter leurs équipements. Les sessions du portail
// sont distinctes de celles de la console (cookie, table et jeton CSRF propres) :
// un compte du portail n'a jamais accès à l'API de la console.
package portal

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/tickets"
	"github.com/maxb1906/regie/server/internal/rbac"
)

const (
	cookieName  = "regie_portal"
	csrfHeader  = "X-CSRF-Token"
	maxFailures = 5
	lockFor     = 15 * time.Minute
	resetTTL    = time.Hour
	inviteTTL   = 7 * 24 * time.Hour
)

func init() {
	deps.Add(deps.Feature{Name: "portal", Order: 50, Register: register, RegisterPublic: registerPublic, Start: start})
}

type feature struct{ d *deps.Deps }

// Settings : réglages du portail.
type Settings struct {
	Enabled    bool   `json:"enabled"`
	RequireMFA bool   `json:"require_mfa"`
	Title      string `json:"title"`
	Welcome    string `json:"welcome"`
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{Enabled: true, Title: "Support informatique", Welcome: "Signalez un problème ou demandez un service. Nous vous répondons par courriel et ici."}
	_, _ = core.GetSetting(ctx, f.d.DB, "portal", &s)
	return s
}

func (f *feature) tk() *tickets.Service {
	s, _ := f.d.Service("tickets").(*tickets.Service)
	return s
}

var shared *feature

func get(d *deps.Deps) *feature {
	if shared == nil {
		shared = &feature{d: d}
	}
	return shared
}

func registerPublic(r chi.Router, d *deps.Deps) {
	f := get(d)
	r.Get("/api/portal/info", f.info)
	r.Post("/api/portal/login", f.login)
	r.Post("/api/portal/mfa", f.mfa)
	r.Post("/api/portal/logout", f.logout)
	r.Get("/api/portal/me", f.me)
	r.Post("/api/portal/forgot", f.forgot)
	r.Post("/api/portal/reset", f.reset)
	r.Group(func(r chi.Router) {
		r.Use(f.middleware)
		r.Post("/api/portal/password", f.changePassword)
		r.Post("/api/portal/totp/setup", f.totpSetup)
		r.Post("/api/portal/totp/enable", f.totpEnable)
		r.Post("/api/portal/totp/disable", f.totpDisable)
		r.Get("/api/portal/tickets", f.listTickets)
		r.Post("/api/portal/tickets", f.createTicket)
		r.Get("/api/portal/tickets/{id}", f.getTicket)
		r.Post("/api/portal/tickets/{id}/comments", f.reply)
		r.Post("/api/portal/tickets/{id}/close", f.closeTicket)
		r.Post("/api/portal/tickets/{id}/transition", f.moveTicket)
		r.Get("/api/portal/ticket-form", f.ticketForm)
		r.Post("/api/portal/tickets/{id}/attachments", f.upload)
		r.Get("/api/portal/tickets/{id}/attachments/{aid}", f.download)
		r.Get("/api/portal/catalog", f.catalog)
		r.Get("/api/portal/catalog/{id}", f.catalogItem)
		r.Post("/api/portal/catalog/{id}/order", f.order)
		r.Get("/api/portal/cis", f.myCIs)
	})
}

func register(r chi.Router, d *deps.Deps) {
	f := get(d)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("cmdb.read"))
		r.Get("/api/contacts/{id}/portal", f.accountStatus)
		r.Get("/api/portal-admin/settings", f.getSettings)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("cmdb.write"))
		r.Post("/api/contacts/{id}/portal/invite", f.invite)
		r.Post("/api/contacts/{id}/portal/disable", f.disable)
		r.Post("/api/contacts/{id}/portal/reset-mfa", f.resetMFA)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/portal-admin/settings", f.putSettings)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	d.Every(ctx, "portal.sessions", time.Minute, time.Hour, func(ctx context.Context) {
		_, _ = d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE expires_at < now()`)
	})
}

// ---------- Session ----------

type session struct {
	ContactID string
	Name      string
	Email     string
	CSRF      string
	MFAOK     bool
	TOTP      bool
}

type ctxKey struct{}

func from(ctx context.Context) *session {
	s, _ := ctx.Value(ctxKey{}).(*session)
	return s
}

func (f *feature) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: strings.HasPrefix(f.d.Cfg.PublicURL, "https://"), SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func tokenOf(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func (f *feature) lookup(ctx context.Context, token string) (*session, error) {
	if token == "" {
		return nil, core.ErrUnauthorized("Session absente")
	}
	var s session
	err := f.d.DB.QueryRow(ctx, `SELECT c.id::text, c.name, c.email, s.csrf_token, s.mfa_ok, c.totp_enabled FROM portal_sessions s JOIN contacts c ON c.id=s.contact_id
		WHERE s.id_hash=$1 AND s.expires_at > now() AND c.active AND c.portal_enabled AND c.anonymized_at IS NULL`, core.SHA256Hex(token)).
		Scan(&s.ContactID, &s.Name, &s.Email, &s.CSRF, &s.MFAOK, &s.TOTP)
	if core.IsNoRows(err) {
		return nil, core.ErrUnauthorized("Session expirée")
	}
	return &s, err
}

func (f *feature) actorCtx(r *http.Request, name string) context.Context {
	return core.WithActor(r.Context(), core.Actor{Username: "portail : " + name, IP: core.ClientIP(r, f.d.Cfg.TrustProxy)})
}

func (f *feature) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := f.settings(r.Context())
		if !st.Enabled {
			core.Fail(w, r, core.ErrForbidden("Le portail est fermé"))
			return
		}
		s, err := f.lookup(r.Context(), tokenOf(r))
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if !s.MFAOK {
			core.Fail(w, r, &core.APIError{Status: http.StatusUnauthorized, Code: "mfa_required", Message: "Second facteur requis"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get(csrfHeader) != s.CSRF {
			core.Fail(w, r, core.ErrForbidden("Jeton CSRF invalide"))
			return
		}
		if st.RequireMFA && !s.TOTP && !strings.HasPrefix(r.URL.Path, "/api/portal/totp/") && r.URL.Path != "/api/portal/password" {
			core.Fail(w, r, &core.APIError{Status: http.StatusForbidden, Code: "mfa_setup_required", Message: "Activez la double authentification pour continuer"})
			return
		}
		ctx := context.WithValue(f.actorCtx(r, s.Name), ctxKey{}, s)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ---------- Authentification ----------

func (f *feature) info(w http.ResponseWriter, r *http.Request) {
	st := f.settings(r.Context())
	core.OK(w, map[string]any{"enabled": st.Enabled, "title": st.Title, "welcome": st.Welcome})
}

var errBad = core.ErrUnauthorized("Adresse ou mot de passe incorrect")

func (f *feature) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := f.actorCtx(r, strings.TrimSpace(in.Email))
	if !f.settings(ctx).Enabled {
		core.Fail(w, r, core.ErrForbidden("Le portail est fermé"))
		return
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email == "" || in.Password == "" {
		core.Fail(w, r, errBad)
		return
	}
	var id, name string
	var hash *string
	var locked *time.Time
	var totp, enabled bool
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, password_hash, locked_until, totp_enabled, portal_enabled AND active AND anonymized_at IS NULL
		FROM contacts WHERE lower(email)=lower($1) AND email<>''`, in.Email).Scan(&id, &name, &hash, &locked, &totp, &enabled)
	if err != nil && !core.IsNoRows(err) {
		core.Fail(w, r, err)
		return
	}
	if id == "" {
		dummyVerify(in.Password)
		_ = f.d.Audit.Record(ctx, "portal.login_failed", in.Email, "", nil)
		core.Fail(w, r, errBad)
		return
	}
	if locked != nil && locked.After(time.Now()) {
		_ = f.d.Audit.Record(ctx, "portal.login_locked", in.Email, "", nil)
		core.Fail(w, r, core.ErrUnauthorized(fmt.Sprintf("Compte verrouillé jusqu'à %s après trop d'échecs", locked.Local().Format("15:04"))))
		return
	}
	if hash == nil || !auth.VerifyPassword(in.Password, *hash) || !enabled {
		_, _ = f.d.DB.Exec(ctx, `UPDATE contacts SET failed_logins=failed_logins+1,
			locked_until = CASE WHEN failed_logins+1 >= $2 THEN now() + $3::interval ELSE locked_until END WHERE id=$1`,
			id, maxFailures, fmt.Sprintf("%d seconds", int(lockFor.Seconds())))
		_ = f.d.Audit.Record(ctx, "portal.login_failed", in.Email, "", nil)
		core.Fail(w, r, errBad)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE contacts SET failed_logins=0, locked_until=NULL WHERE id=$1`, id)
	token, csrf := core.RandomToken(32), core.RandomToken(24)
	ua := r.UserAgent()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO portal_sessions(id_hash, contact_id, csrf_token, mfa_ok, ip, user_agent, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6, now() + $7::interval)`, core.SHA256Hex(token), id, csrf, !totp, core.ClientIP(r, f.d.Cfg.TrustProxy), ua,
		fmt.Sprintf("%d hours", f.d.Cfg.SessionHours)); err != nil {
		core.Fail(w, r, err)
		return
	}
	f.setCookie(w, token, f.d.Cfg.SessionHours*3600)
	if !totp {
		_, _ = f.d.DB.Exec(ctx, `UPDATE contacts SET last_login=now() WHERE id=$1`, id)
		_ = f.d.Audit.Record(f.actorCtx(r, name), "portal.login", name, "", map[string]any{"mfa": false})
	}
	core.OK(w, map[string]any{"mfa_required": totp, "csrf": csrf})
}

func (f *feature) mfa(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	token := tokenOf(r)
	s, err := f.lookup(r.Context(), token)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := f.actorCtx(r, s.Name)
	if !s.MFAOK {
		var enc []byte
		if err := f.d.DB.QueryRow(ctx, `SELECT totp_secret FROM contacts WHERE id::text=$1`, s.ContactID).Scan(&enc); err != nil || enc == nil {
			core.Fail(w, r, core.ErrUnauthorized("Double authentification non configurée"))
			return
		}
		secret, err := f.d.Secrets.Open(enc)
		if err != nil || !auth.VerifyTOTP(string(secret), in.Code, time.Now()) {
			_ = f.d.Audit.Record(ctx, "portal.mfa_failed", s.Name, "", nil)
			core.Fail(w, r, core.ErrUnauthorized("Code de vérification invalide"))
			return
		}
		_, _ = f.d.DB.Exec(ctx, `UPDATE portal_sessions SET mfa_ok=true WHERE id_hash=$1`, core.SHA256Hex(token))
		_, _ = f.d.DB.Exec(ctx, `UPDATE contacts SET last_login=now() WHERE id::text=$1`, s.ContactID)
		_ = f.d.Audit.Record(ctx, "portal.login", s.Name, "", map[string]any{"mfa": true})
	}
	core.OK(w, map[string]any{"ok": true, "csrf": s.CSRF})
}

func (f *feature) logout(w http.ResponseWriter, r *http.Request) {
	if t := tokenOf(r); t != "" {
		_, _ = f.d.DB.Exec(r.Context(), `DELETE FROM portal_sessions WHERE id_hash=$1`, core.SHA256Hex(t))
	}
	f.setCookie(w, "", -1)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) me(w http.ResponseWriter, r *http.Request) {
	s, err := f.lookup(r.Context(), tokenOf(r))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if !s.MFAOK {
		core.Fail(w, r, &core.APIError{Status: http.StatusUnauthorized, Code: "mfa_required", Message: "Second facteur requis"})
		return
	}
	st := f.settings(r.Context())
	core.OK(w, map[string]any{"contact": map[string]any{"id": s.ContactID, "name": s.Name, "email": s.Email, "totp_enabled": s.TOTP},
		"csrf": s.CSRF, "mfa_setup_required": st.RequireMFA && !s.TOTP, "title": st.Title, "welcome": st.Welcome})
}

// forgot envoie un lien de réinitialisation (réponse identique que l'adresse existe ou non).
func (f *feature) forgot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := f.actorCtx(r, strings.TrimSpace(in.Email))
	var id, name, email string
	var exp *time.Time
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, email, reset_expires FROM contacts WHERE lower(email)=lower($1) AND email<>''
		AND portal_enabled AND active AND anonymized_at IS NULL`, strings.TrimSpace(in.Email)).Scan(&id, &name, &email, &exp)
	// Un lien au plus toutes les 5 minutes.
	if err == nil && (exp == nil || time.Until(*exp) < resetTTL-5*time.Minute) {
		link, err := f.newResetToken(ctx, id, resetTTL)
		if err == nil {
			_ = f.d.Audit.Record(ctx, "portal.reset_requested", name, "", nil)
			go f.mailTo(context.WithoutCancel(ctx), email, "Réinitialisation de votre mot de passe",
				"Bonjour "+name+",\n\nPour choisir un nouveau mot de passe, ouvrez ce lien (valable une heure) :\n\n"+link+
					"\n\nSi vous n'êtes pas à l'origine de cette demande, ignorez ce message.", link)
		}
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) newResetToken(ctx context.Context, contactID string, ttl time.Duration) (string, error) {
	tok := core.RandomToken(32)
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET reset_hash=$2, reset_expires=now() + $3::interval WHERE id::text=$1`, contactID,
		core.SHA256Hex(tok), fmt.Sprintf("%d seconds", int(ttl.Seconds()))); err != nil {
		return "", err
	}
	return strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/portal/reset?token=" + url.QueryEscape(tok), nil
}

func (f *feature) mailTo(ctx context.Context, to, title, body, link string) {
	if s := f.tk(); s != nil && to != "" {
		s.Mail(ctx, []string{to}, title, body, link)
	}
}

func (f *feature) reset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := auth.CheckPasswordPolicy(in.Password); err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	var id, name string
	err := f.d.DB.QueryRow(r.Context(), `SELECT id::text, name FROM contacts WHERE reset_hash=$1 AND reset_expires > now() AND portal_enabled AND active`,
		core.SHA256Hex(strings.TrimSpace(in.Token))).Scan(&id, &name)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Lien invalide ou expiré : demandez-en un nouveau"))
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := f.actorCtx(r, name)
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET password_hash=$2, reset_hash=NULL, reset_expires=NULL, failed_logins=0, locked_until=NULL WHERE id::text=$1`, id, hash); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE contact_id::text=$1`, id)
	_ = f.d.Audit.Record(ctx, "portal.password_reset", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	s := from(ctx)
	var hash *string
	_ = f.d.DB.QueryRow(ctx, `SELECT password_hash FROM contacts WHERE id::text=$1`, s.ContactID).Scan(&hash)
	if hash == nil || !auth.VerifyPassword(in.Current, *hash) {
		core.Fail(w, r, core.ErrBadRequest("Mot de passe actuel incorrect"))
		return
	}
	if err := auth.CheckPasswordPolicy(in.New); err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	nh, err := auth.HashPassword(in.New)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET password_hash=$2 WHERE id::text=$1`, s.ContactID, nh); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE contact_id::text=$1 AND id_hash<>$2`, s.ContactID, core.SHA256Hex(tokenOf(r)))
	_ = f.d.Audit.Record(ctx, "portal.password_change", s.Name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) totpSetup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s := from(ctx)
	if s.TOTP {
		core.Fail(w, r, core.ErrConflict("La double authentification est déjà active"))
		return
	}
	secret := auth.NewTOTPSecret()
	enc, err := f.d.Secrets.Seal([]byte(secret))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET totp_secret=$2 WHERE id::text=$1`, s.ContactID, enc); err != nil {
		core.Fail(w, r, err)
		return
	}
	u := auth.TOTPURL("Régie (portail)", s.Email, secret)
	png, err := qrcode.Encode(u, qrcode.Medium, 220)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"secret": secret, "url": u, "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}

func (f *feature) totpEnable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	s := from(ctx)
	var enc []byte
	_ = f.d.DB.QueryRow(ctx, `SELECT totp_secret FROM contacts WHERE id::text=$1`, s.ContactID).Scan(&enc)
	if enc == nil {
		core.Fail(w, r, core.ErrBadRequest("Commencez par générer le code QR"))
		return
	}
	secret, err := f.d.Secrets.Open(enc)
	if err != nil || !auth.VerifyTOTP(string(secret), in.Code, time.Now()) {
		core.Fail(w, r, core.ErrBadRequest("Code invalide : vérifiez l'heure du téléphone"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET totp_enabled=true WHERE id::text=$1`, s.ContactID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "portal.totp_enable", s.Name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) totpDisable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	s := from(ctx)
	if f.settings(ctx).RequireMFA {
		core.Fail(w, r, core.ErrForbidden("La double authentification est obligatoire"))
		return
	}
	var hash *string
	_ = f.d.DB.QueryRow(ctx, `SELECT password_hash FROM contacts WHERE id::text=$1`, s.ContactID).Scan(&hash)
	if hash == nil || !auth.VerifyPassword(in.Password, *hash) {
		core.Fail(w, r, core.ErrBadRequest("Mot de passe incorrect"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET totp_enabled=false, totp_secret=NULL WHERE id::text=$1`, s.ContactID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "portal.totp_disable", s.Name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Administration (console) ----------

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "Support informatique"
	}
	if len(in.Welcome) > 2000 {
		core.Fail(w, r, core.ErrBadRequest("Message d'accueil trop long"))
		return
	}
	if err := core.SetSetting(r.Context(), f.d.DB, "portal", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "portal.settings", "portail", "", in)
	core.OK(w, in)
}

func (f *feature) accountStatus(w http.ResponseWriter, r *http.Request) {
	var enabled, totp, hasPassword bool
	var last, locked, invite *time.Time
	err := f.d.DB.QueryRow(r.Context(), `SELECT portal_enabled, totp_enabled, password_hash IS NOT NULL, last_login, locked_until,
		CASE WHEN reset_expires > now() THEN reset_expires END FROM contacts WHERE id::text=$1`, chi.URLParam(r, "id")).
		Scan(&enabled, &totp, &hasPassword, &last, &locked, &invite)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if locked != nil && locked.Before(time.Now()) {
		locked = nil
	}
	core.OK(w, map[string]any{"enabled": enabled, "totp_enabled": totp, "activated": hasPassword, "last_login": last, "locked_until": locked, "pending_link_until": invite})
}

func (f *feature) invite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var name, email string
	var active bool
	if err := f.d.DB.QueryRow(ctx, `SELECT name, email, active AND anonymized_at IS NULL FROM contacts WHERE id::text=$1`, id).Scan(&name, &email, &active); err != nil {
		core.Fail(w, r, err)
		return
	}
	if !active {
		core.Fail(w, r, core.ErrConflict("Contact inactif"))
		return
	}
	if strings.TrimSpace(email) == "" {
		core.Fail(w, r, core.ErrBadRequest("Le contact n'a pas d'adresse électronique : elle sert d'identifiant"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE contacts SET portal_enabled=true WHERE id::text=$1`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	link, err := f.newResetToken(ctx, id, inviteTTL)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	st := f.settings(ctx)
	go f.mailTo(context.WithoutCancel(ctx), email, "Votre accès au portail « "+st.Title+" »",
		"Bonjour "+name+",\n\nUn accès au portail de support vous a été ouvert. Pour choisir votre mot de passe, ouvrez ce lien (valable 7 jours) :\n\n"+link+
			"\n\nVotre identifiant est votre adresse électronique : "+email, link)
	_ = f.d.Audit.Record(ctx, "portal.invite", name, "", map[string]any{"email": email})
	core.OK(w, map[string]any{"ok": true, "link": link, "email": email})
}

func (f *feature) disable(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var name string
	if err := f.d.DB.QueryRow(ctx, `UPDATE contacts SET portal_enabled=false, reset_hash=NULL, reset_expires=NULL WHERE id::text=$1 RETURNING name`, id).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE contact_id::text=$1`, id)
	_ = f.d.Audit.Record(ctx, "portal.disable", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) resetMFA(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var name string
	if err := f.d.DB.QueryRow(ctx, `UPDATE contacts SET totp_enabled=false, totp_secret=NULL WHERE id::text=$1 RETURNING name`, id).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE contact_id::text=$1`, id)
	_ = f.d.Audit.Record(ctx, "portal.reset_mfa", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Extension (1.5) ----------

// RequireContact : middleware de session du portail, pour les routes que
// d'autres fonctionnalités ajoutent sous /api/portal/ (base de connaissances,
// annonces). Le portail fermé, une session absente ou un second facteur
// manquant sont refusés comme pour les routes du portail.
func RequireContact(d *deps.Deps) func(http.Handler) http.Handler { return get(d).middleware }

// ContactID : contact connecté au portail (vide hors des routes RequireContact).
func ContactID(ctx context.Context) string {
	if s := from(ctx); s != nil {
		return s.ContactID
	}
	return ""
}
