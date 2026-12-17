package probes

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// MaxMaintenance : durée maximale d'une maintenance.
const MaxMaintenance = 90 * 24 * time.Hour

// checkScope : l'utilisateur peut-il agir sur cette machine, ce groupe ou cette sonde ?
func (f *feature) checkScope(r *http.Request, kind, id string) (string, error) {
	ctx := r.Context()
	p := rbac.From(ctx)
	var name string
	switch kind {
	case "machine":
		if err := rbac.CheckMachine(ctx, f.d.DB, p, id); err != nil {
			return "", err
		}
		err := f.d.DB.QueryRow(ctx, `SELECT hostname FROM machines WHERE id::text=$1`, id).Scan(&name)
		return name, notFound(err, "Machine introuvable")
	case "group":
		if !p.CanGroup(id) {
			return "", core.ErrForbidden("Groupe hors de votre périmètre")
		}
		err := f.d.DB.QueryRow(ctx, `SELECT name FROM groups WHERE id::text=$1`, id).Scan(&name)
		return name, notFound(err, "Groupe introuvable")
	case "probe":
		pr, err := f.visible(r, id)
		return pr.Name, notFound(err, "Sonde introuvable")
	}
	return "", core.ErrBadRequest("Type invalide")
}

func notFound(err error, msg string) error {
	if core.IsNoRows(err) {
		return core.ErrNotFound(msg)
	}
	return err
}

// ---------- Dépendances ----------

type depView struct {
	ID         string    `json:"id"`
	ChildKind  string    `json:"child_kind"`
	ChildID    string    `json:"child_id"`
	ChildName  string    `json:"child_name"`
	ParentKind string    `json:"parent_kind"`
	ParentID   string    `json:"parent_id"`
	ParentName string    `json:"parent_name"`
	ParentDown bool      `json:"parent_down"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
}

func (f *feature) listDeps(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT d.id::text, d.child_kind, d.child_id::text, coalesce(cm.hostname, cp.name, '?'),
		d.parent_kind, d.parent_id::text, coalesce(pm.hostname, pp.name, '?'),
		CASE WHEN d.parent_kind='machine' THEN coalesce(NOT pm.online, false)
		     ELSE coalesce(pp.enabled AND pp.status='fail' AND pp.failures >= pp.failures_to_alert, false) END,
		d.created_by, d.created_at
		FROM monitor_dependencies d
		LEFT JOIN machines cm ON d.child_kind='machine' AND cm.id=d.child_id
		LEFT JOIN probes cp ON d.child_kind='probe' AND cp.id=d.child_id
		LEFT JOIN machines pm ON d.parent_kind='machine' AND pm.id=d.parent_id
		LEFT JOIN probes pp ON d.parent_kind='probe' AND pp.id=d.parent_id
		ORDER BY 4, 7`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	p := rbac.From(r.Context())
	out := []depView{}
	for rows.Next() {
		var d depView
		if err := rows.Scan(&d.ID, &d.ChildKind, &d.ChildID, &d.ChildName, &d.ParentKind, &d.ParentID, &d.ParentName, &d.ParentDown, &d.CreatedBy, &d.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		if !p.Unrestricted() && d.ChildKind == "machine" && rbac.CheckMachine(r.Context(), f.d.DB, p, d.ChildID) != nil {
			continue
		}
		out = append(out, d)
	}
	core.OK(w, out)
}

func (f *feature) addDep(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChildKind  string `json:"child_kind"`
		ChildID    string `json:"child_id"`
		ParentKind string `json:"parent_kind"`
		ParentID   string `json:"parent_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	kinds := []string{"machine", "probe"}
	if !slices.Contains(kinds, in.ChildKind) || !slices.Contains(kinds, in.ParentKind) {
		core.Fail(w, r, core.ErrBadRequest("Type invalide (machine ou sonde)"))
		return
	}
	if in.ChildKind == in.ParentKind && in.ChildID == in.ParentID {
		core.Fail(w, r, core.ErrBadRequest("Un élément ne peut pas dépendre de lui-même"))
		return
	}
	child, err := f.checkScope(r, in.ChildKind, in.ChildID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	parent, err := f.checkScope(r, in.ParentKind, in.ParentID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	edges, err := f.edges(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if WouldCycle(edges, in.ChildKind+":"+in.ChildID, in.ParentKind+":"+in.ParentID) {
		core.Fail(w, r, core.ErrBadRequest("Dépendance circulaire : "+parent+" dépend déjà de "+child))
		return
	}
	var id string
	err = f.d.DB.QueryRow(r.Context(), `INSERT INTO monitor_dependencies(child_kind, child_id, parent_kind, parent_id, created_by)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING id::text`,
		in.ChildKind, in.ChildID, in.ParentKind, in.ParentID, rbac.From(r.Context()).Username).Scan(&id)
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrConflict("Cette dépendance existe déjà"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.dependency_add", child+" → "+parent, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) edges(ctx context.Context) (map[string][]string, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT child_kind||':'||child_id::text, parent_kind||':'||parent_id::text FROM monitor_dependencies`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var c, p string
		if rows.Scan(&c, &p) == nil {
			out[c] = append(out[c], p)
		}
	}
	return out, rows.Err()
}

func (f *feature) deleteDep(w http.ResponseWriter, r *http.Request) {
	var kind, id string
	err := f.d.DB.QueryRow(r.Context(), `SELECT child_kind, child_id::text FROM monitor_dependencies WHERE id::text=$1`, chi.URLParam(r, "id")).Scan(&kind, &id)
	if err != nil {
		core.Fail(w, r, notFound(err, "Dépendance introuvable"))
		return
	}
	if _, err := f.checkScope(r, kind, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM monitor_dependencies WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.dependency_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Maintenances ----------

type maintView struct {
	ID        string    `json:"id"`
	ScopeKind string    `json:"scope_kind"`
	ScopeID   string    `json:"scope_id"`
	ScopeName string    `json:"scope_name"`
	Reason    string    `json:"reason"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Active    bool      `json:"active"`
	CreatedBy string    `json:"created_by"`
}

const maintSelect = `SELECT mt.id::text, mt.scope_kind, mt.scope_id::text, coalesce(m.hostname, g.name, p.name, '?'), mt.reason,
	mt.starts_at, mt.ends_at, now() BETWEEN mt.starts_at AND mt.ends_at, mt.created_by
	FROM maintenances mt
	LEFT JOIN machines m ON mt.scope_kind='machine' AND m.id=mt.scope_id
	LEFT JOIN groups g ON mt.scope_kind='group' AND g.id=mt.scope_id
	LEFT JOIN probes p ON mt.scope_kind='probe' AND p.id=mt.scope_id`

func (f *feature) queryMaint(ctx context.Context, where string, args ...any) ([]maintView, error) {
	rows, err := f.d.DB.Query(ctx, maintSelect+" WHERE "+where+" ORDER BY mt.ends_at DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []maintView{}
	for rows.Next() {
		var v maintView
		if err := rows.Scan(&v.ID, &v.ScopeKind, &v.ScopeID, &v.ScopeName, &v.Reason, &v.StartsAt, &v.EndsAt, &v.Active, &v.CreatedBy); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (f *feature) listMaint(w http.ResponseWriter, r *http.Request) {
	where := "mt.ends_at > now()"
	if r.URL.Query().Get("all") == "1" {
		where = "mt.ends_at > now() - interval '30 days'"
	}
	list, err := f.queryMaint(r.Context(), where)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) addMaint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ScopeKind string     `json:"scope_kind"`
		ScopeID   string     `json:"scope_id"`
		Reason    string     `json:"reason"`
		StartsAt  *time.Time `json:"starts_at"`
		EndsAt    time.Time  `json:"ends_at"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		core.Fail(w, r, core.ErrBadRequest("Motif obligatoire"))
		return
	}
	now := time.Now()
	starts := now
	if in.StartsAt != nil && in.StartsAt.After(now) {
		starts = *in.StartsAt
	}
	if !in.EndsAt.After(starts) || !in.EndsAt.After(now) {
		core.Fail(w, r, core.ErrBadRequest("La fin doit être dans le futur et après le début"))
		return
	}
	if in.EndsAt.Sub(starts) > MaxMaintenance {
		core.Fail(w, r, core.ErrBadRequest("Durée maximale : 90 jours"))
		return
	}
	name, err := f.checkScope(r, in.ScopeKind, in.ScopeID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var id string
	err = f.d.DB.QueryRow(r.Context(), `INSERT INTO maintenances(scope_kind, scope_id, reason, starts_at, ends_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`, in.ScopeKind, in.ScopeID, in.Reason, starts, in.EndsAt, rbac.From(r.Context()).Username).Scan(&id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	machineID := ""
	if in.ScopeKind == "machine" {
		machineID = in.ScopeID
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.maintenance_add", name, machineID, in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) endMaint(w http.ResponseWriter, r *http.Request) {
	var kind, scopeID string
	id := chi.URLParam(r, "id")
	if err := f.d.DB.QueryRow(r.Context(), `SELECT scope_kind, scope_id::text FROM maintenances WHERE id::text=$1`, id).Scan(&kind, &scopeID); err != nil {
		core.Fail(w, r, notFound(err, "Maintenance introuvable"))
		return
	}
	name, err := f.checkScope(r, kind, scopeID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	// Pas encore commencée : supprimée ; en cours : terminée maintenant.
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM maintenances WHERE id::text=$1 AND starts_at > now()`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE maintenances SET starts_at=least(starts_at, now() - interval '1 second'), ends_at=now() WHERE id::text=$1 AND ends_at > now()`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.maintenance_end", name, "", map[string]any{"id": id})
	core.OK(w, map[string]any{"ok": true})
}

// machineSupervision : maintenance en cours / à venir et dépendances d'une machine (fiche).
func (f *feature) machineSupervision(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	if err := rbac.CheckMachine(ctx, f.d.DB, rbac.From(ctx), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	maint, err := f.queryMaint(ctx, `mt.ends_at > now() AND ((mt.scope_kind='machine' AND mt.scope_id::text=$1)
		OR (mt.scope_kind='group' AND mt.scope_id=(SELECT group_id FROM machines WHERE id::text=$1)))`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"maintenances": maint, "parents": core.NonNil(f.parents(ctx, "machine", id))})
}
