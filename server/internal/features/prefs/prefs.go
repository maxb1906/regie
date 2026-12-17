// Package prefs : préférences d'affichage propres à chaque utilisateur (1.4.1).
//
// Une préférence est une valeur JSON rangée sous une clé (ex. « machines.columns »).
// Chaque compte ne lit et n'écrit que les siennes ; aucune permission n'est requise.
package prefs

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "prefs", Order: 90, Register: register})
}

type feature struct{ d *deps.Deps }

// ValidKey : clé courte, lettres, chiffres, points, tirets.
var validKey = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidKey indique si la clé de préférence est acceptable.
func ValidKey(k string) bool { return validKey.MatchString(k) }

const maxValue = 16 << 10

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Get("/api/prefs/{key}", f.get)
	r.Put("/api/prefs/{key}", f.put)
	r.Delete("/api/prefs/{key}", f.del)
}

func principal(w http.ResponseWriter, r *http.Request) (*rbac.Principal, string, bool) {
	p := rbac.From(r.Context())
	if p == nil {
		core.Fail(w, r, core.ErrUnauthorized("Authentification requise"))
		return nil, "", false
	}
	k := chi.URLParam(r, "key")
	if !ValidKey(k) {
		core.Fail(w, r, core.ErrBadRequest("Clé de préférence invalide"))
		return nil, "", false
	}
	return p, k, true
}

func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	p, k, ok := principal(w, r)
	if !ok {
		return
	}
	var v json.RawMessage
	err := f.d.DB.QueryRow(r.Context(), `SELECT value FROM user_prefs WHERE user_id::text=$1 AND key=$2`, p.UserID, k).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		core.OK(w, map[string]any{"value": nil})
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"value": v})
}

func (f *feature) put(w http.ResponseWriter, r *http.Request) {
	p, k, ok := principal(w, r)
	if !ok {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxValue+1))
	if err != nil || len(body) > maxValue {
		core.Fail(w, r, core.ErrBadRequest("Préférence trop volumineuse"))
		return
	}
	var in struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(body, &in); err != nil || len(in.Value) == 0 || !json.Valid(in.Value) {
		core.Fail(w, r, core.ErrBadRequest("Valeur JSON attendue dans « value »"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `INSERT INTO user_prefs(user_id, key, value) VALUES ($1::uuid, $2, $3)
		ON CONFLICT (user_id, key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, p.UserID, k, []byte(in.Value)); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"value": in.Value})
}

func (f *feature) del(w http.ResponseWriter, r *http.Request) {
	p, k, ok := principal(w, r)
	if !ok {
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM user_prefs WHERE user_id::text=$1 AND key=$2`, p.UserID, k); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"value": nil})
}
