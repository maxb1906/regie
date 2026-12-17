// Package apitokens (1.5) : jetons d'API personnels (Bearer rg_…), description
// OpenAPI de l'API et webhooks signés.
package apitokens

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "apitokens", Order: 95, Register: register, Start: start})
}

const (
	// TokenPrefix : préfixe de tous les jetons.
	TokenPrefix = "rg_"
	// DefaultDays / MaxDays : validité par défaut et maximale.
	DefaultDays = 90
	MaxDays     = 365
)

type feature struct {
	d      *deps.Deps
	router chi.Router
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d, router: r}
	d.Provide("apitokens", f)
	auth.RegisterTokenResolver(f.resolve)
	d.Subscribe(f.onEvent)
	r.Get("/api/tokens", f.list)
	r.Get("/api/tokens/scopes", f.scopes)
	r.Post("/api/tokens", f.create)
	r.Delete("/api/tokens/{id}", f.revoke)
	r.Get("/api/openapi.json", f.openapi)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Get("/api/webhooks", f.listHooks)
		r.Post("/api/webhooks", f.saveHook)
		r.Put("/api/webhooks/{id}", f.saveHook)
		r.Delete("/api/webhooks/{id}", f.deleteHook)
		r.Post("/api/webhooks/{id}/test", f.testHook)
		r.Get("/api/webhooks/{id}/deliveries", f.deliveries)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	d.Every(ctx, "apitokens.cleanup", 15*time.Minute, 24*time.Hour, func(ctx context.Context) {
		// Jetons expirés ou révoqués depuis plus de 90 jours : supprimés.
		_, _ = d.DB.Exec(ctx, `DELETE FROM api_tokens WHERE coalesce(revoked_at, expires_at) < now() - interval '90 days'`)
	})
}

// ---------- Format et portées ----------

var tokenRe = regexp.MustCompile(`^rg_[A-Za-z0-9_-]{40}$`)

// NewToken : jeton aléatoire (240 bits) et son hachage.
func NewToken() (token, hash string) {
	token = TokenPrefix + core.RandomToken(30)
	return token, core.SHA256Hex(token)
}

// ValidFormat : le jeton a-t-il la forme attendue ?
func ValidFormat(token string) bool { return tokenRe.MatchString(token) }

// Intersect : droits effectifs d'un jeton = portées ∩ droits actuels du propriétaire.
// « * » dans les portées vaut tous les droits du propriétaire.
func Intersect(owner, scopes []string) []string {
	ownerAll := slices.Contains(owner, "*")
	if slices.Contains(scopes, "*") {
		return slices.Clone(owner)
	}
	out := []string{}
	for _, s := range scopes {
		if (ownerAll || slices.Contains(owner, s)) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// ---------- Authentification ----------

var errBadToken = &core.APIError{Status: http.StatusUnauthorized, Code: "invalid_token", Message: "Jeton d'API invalide, expiré ou révoqué"}

func (f *feature) resolve(ctx context.Context, token, ip string) (*rbac.Principal, string, error) {
	if !ValidFormat(token) {
		return nil, "", errBadToken
	}
	var id, userID, name string
	var scopes []string
	err := f.d.DB.QueryRow(ctx, `SELECT t.id::text, t.user_id::text, t.name, t.scopes FROM api_tokens t JOIN users u ON u.id=t.user_id
		WHERE t.hash=$1 AND t.revoked_at IS NULL AND t.expires_at > now() AND NOT u.disabled`, core.SHA256Hex(token)).Scan(&id, &userID, &name, &scopes)
	if err != nil {
		if core.IsNoRows(err) {
			return nil, "", errBadToken
		}
		return nil, "", err
	}
	p, _, err := f.d.Auth.LoadPrincipal(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	// Périmètre de groupes du propriétaire conservé ; un administrateur reste sans restriction de groupes.
	if p.Unrestricted() {
		p.AllGroups = true
	}
	p.Permissions = Intersect(p.Permissions, scopes)
	// Dernière utilisation : au plus une écriture par minute.
	_, _ = f.d.DB.Exec(context.WithoutCancel(ctx), `UPDATE api_tokens SET last_used_at=now(), last_ip=$2 WHERE id=$1
		AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute')`, id, ip)
	return p, name, nil
}

// ---------- API ----------

type tokenView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	Scopes     []string   `json:"scopes"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	LastIP     string     `json:"last_ip"`
	RevokedAt  *time.Time `json:"revoked_at"`
	RevokedBy  string     `json:"revoked_by"`
	CreatedAt  time.Time  `json:"created_at"`
	Owner      string     `json:"owner"`
	Active     bool       `json:"active"`
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	where, args := "t.user_id::text=$1", []any{p.UserID}
	if r.URL.Query().Get("all") == "1" && p.Can("users.admin") {
		where, args = "TRUE", nil
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT t.id::text, t.name, t.hint, t.scopes, t.expires_at, t.last_used_at, t.last_ip, t.revoked_at, t.revoked_by,
		t.created_at, u.username, t.revoked_at IS NULL AND t.expires_at > now()
		FROM api_tokens t JOIN users u ON u.id=t.user_id WHERE `+where+` ORDER BY t.revoked_at IS NULL DESC, t.created_at DESC`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tokenView{}
	for rows.Next() {
		var t tokenView
		if err := rows.Scan(&t.ID, &t.Name, &t.Hint, &t.Scopes, &t.ExpiresAt, &t.LastUsedAt, &t.LastIP, &t.RevokedAt, &t.RevokedBy, &t.CreatedAt, &t.Owner, &t.Active); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	core.OK(w, out)
}

// grantable : droits que l'utilisateur peut déléguer à un jeton.
func grantable(p *rbac.Principal) []string {
	out := []string{}
	for _, perm := range rbac.AllPermissions {
		if p.Can(perm) {
			out = append(out, perm)
		}
	}
	return out
}

func (f *feature) scopes(w http.ResponseWriter, r *http.Request) {
	core.OK(w, grantable(rbac.From(r.Context())))
}

func (f *feature) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string   `json:"name"`
		Scopes      []string `json:"scopes"`
		ExpiresDays int      `json:"expires_days"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire (100 caractères au plus)"))
		return
	}
	if len(in.Scopes) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Choisissez au moins une portée"))
		return
	}
	can := grantable(p)
	for _, s := range in.Scopes {
		if !slices.Contains(can, s) {
			core.Fail(w, r, core.ErrForbidden("Portée non autorisée : "+s))
			return
		}
	}
	if in.ExpiresDays == 0 {
		in.ExpiresDays = DefaultDays
	}
	if in.ExpiresDays < 1 || in.ExpiresDays > MaxDays {
		core.Fail(w, r, core.ErrBadRequest("Validité : 1 à 365 jours"))
		return
	}
	token, hash := NewToken()
	expires := time.Now().Add(time.Duration(in.ExpiresDays) * 24 * time.Hour)
	var id string
	err := f.d.DB.QueryRow(r.Context(), `INSERT INTO api_tokens(user_id, name, hint, hash, scopes, expires_at) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`,
		p.UserID, in.Name, token[:7]+"…", hash, in.Scopes, expires).Scan(&id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "apitoken.create", in.Name, "", map[string]any{"id": id, "scopes": in.Scopes, "expires_at": expires}); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Le jeton n'est renvoyé qu'ici, une seule fois.
	core.OK(w, map[string]any{"id": id, "token": token, "expires_at": expires})
}

func (f *feature) revoke(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	var owner, name string
	if err := f.d.DB.QueryRow(r.Context(), `SELECT user_id::text, name FROM api_tokens WHERE id::text=$1`, chi.URLParam(r, "id")).Scan(&owner, &name); err != nil {
		if core.IsNoRows(err) {
			err = core.ErrNotFound("Jeton introuvable")
		}
		core.Fail(w, r, err)
		return
	}
	if owner != p.UserID && !p.Can("users.admin") {
		core.Fail(w, r, core.ErrNotFound("Jeton introuvable"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE api_tokens SET revoked_at=now(), revoked_by=$2 WHERE id::text=$1 AND revoked_at IS NULL`,
		chi.URLParam(r, "id"), p.Username); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "apitoken.revoke", name, "", map[string]any{"id": chi.URLParam(r, "id")}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}
