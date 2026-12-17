package inventory

import (
	"net/http"
	"time"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

type plotLamp struct {
	ID        string     `json:"id"`
	Hostname  string     `json:"hostname"`
	Online    bool       `json:"online"`
	GroupName *string    `json:"group_name"`
	LastSeen  *time.Time `json:"last_seen"`
}

// plot : vue minimale de tout le parc (sans pagination) pour le plan de feu
// du tableau de bord. Quelques dizaines d'octets par machine.
func (f *feature) plot(w http.ResponseWriter, r *http.Request) {
	args := []any{}
	scope := rbac.From(r.Context()).Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT m.id::text, m.hostname, m.online, g.name, m.last_seen
		FROM machines m LEFT JOIN groups g ON g.id=m.group_id
		WHERE NOT m.revoked AND `+scope+` ORDER BY g.name NULLS FIRST, lower(m.hostname)`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []plotLamp{}
	for rows.Next() {
		var l plotLamp
		if err := rows.Scan(&l.ID, &l.Hostname, &l.Online, &l.GroupName, &l.LastSeen); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, l)
	}
	core.OK(w, out)
}
