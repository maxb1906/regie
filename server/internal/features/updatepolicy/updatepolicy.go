// Package updatepolicy (lots L24-L25) : politique de mise à jour. Anneaux de
// déploiement (pilote, large, critique) qui approuvent automatiquement les
// mises à jour après un délai et un taux de réussite, applications tierces
// suivies (winget, Homebrew), référentiel de firmware. Chaque vague de
// déploiement est portée par un changement (standard pré-approuvé ou normal
// soumis au CAB) : les approbations de patchs ne sont écrites qu'une fois le
// changement approuvé, et les échecs ouvrent des incidents liés.
package updatepolicy

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/tickets"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "updatepolicy", Order: 70, Register: register, Start: start})
}

type feature struct {
	d  *deps.Deps
	mu sync.Mutex // une seule évaluation à la fois
}

var shared *feature

func get(d *deps.Deps) *feature {
	if shared == nil {
		shared = &feature{d: d}
	}
	return shared
}

func (f *feature) tk() *tickets.Service {
	s, _ := f.d.Service("tickets").(*tickets.Service)
	return s
}

// Settings : réglages de la politique.
type Settings struct {
	Enabled            bool     `json:"enabled"`
	TemplateName       string   `json:"template_name"`        // modèle de changement des vagues
	IncidentOnFailure  bool     `json:"incident_on_failure"`  // incident par poste en échec
	FirmwareChannelIDs []string `json:"firmware_channel_ids"` // alertes de firmware obsolète
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{Enabled: true, TemplateName: "Patchs mensuels", IncidentOnFailure: true}
	_, _ = core.GetSetting(ctx, f.d.DB, "updatepolicy", &s)
	s.FirmwareChannelIDs = core.NonNil(s.FirmwareChannelIDs)
	if s.TemplateName == "" {
		s.TemplateName = "Patchs mensuels"
	}
	return s
}

func register(r chi.Router, d *deps.Deps) {
	f := get(d)
	d.Jobs.OnResult(proto.ModulePatch, f.onPatchResult)

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("updatepolicy.read"))
		r.Get("/api/updatepolicy/overview", f.overview)
		r.Get("/api/updatepolicy/rings", f.listRings)
		r.Get("/api/updatepolicy/waves", f.listWaves)
		r.Get("/api/updatepolicy/waves/{id}", f.getWave)
		r.Get("/api/updatepolicy/apps", f.listApps)
		r.Get("/api/updatepolicy/apps/seen", f.seenApps)
		r.Get("/api/updatepolicy/firmware", f.listFirmware)
		r.Get("/api/updatepolicy/firmware/compliance", f.firmwareCompliance)
		r.Get("/api/updatepolicy/settings", f.getSettings)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("updatepolicy.manage"))
		r.Post("/api/updatepolicy/rings", f.saveRing)
		r.Put("/api/updatepolicy/rings/{id}", f.saveRing)
		r.Delete("/api/updatepolicy/rings/{id}", f.deleteRing)
		r.Post("/api/updatepolicy/evaluate", f.evaluateNow)
		r.Post("/api/updatepolicy/waves", f.manualWave)
		r.Post("/api/updatepolicy/waves/{id}/cancel", f.cancelWave)
		r.Post("/api/updatepolicy/waves/{id}/force", f.forceWave)
		r.Post("/api/updatepolicy/apps", f.saveApp)
		r.Put("/api/updatepolicy/apps/{id}", f.saveApp)
		r.Delete("/api/updatepolicy/apps/{id}", f.deleteApp)
		r.Post("/api/updatepolicy/firmware", f.saveFirmware)
		r.Put("/api/updatepolicy/firmware/{id}", f.saveFirmware)
		r.Delete("/api/updatepolicy/firmware/{id}", f.deleteFirmware)
		r.Put("/api/updatepolicy/settings", f.putSettings)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := get(d)
	if s := f.tk(); s != nil {
		s.OnChangeStatus(f.onChange)
	}
	d.Every(ctx, "updatepolicy.rings", 3*time.Minute, 10*time.Minute, f.evaluate)
	d.Every(ctx, "updatepolicy.firmware", 5*time.Minute, time.Hour, f.checkFirmware)
}

// ---------- Réglages ----------

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.TemplateName = strings.TrimSpace(in.TemplateName)
	if s := f.tk(); s != nil && in.TemplateName != "" {
		if _, err := s.TemplateByName(r.Context(), in.TemplateName); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	in.FirmwareChannelIDs = core.NonNil(in.FirmwareChannelIDs)
	if err := core.SetSetting(r.Context(), f.d.DB, "updatepolicy", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "updatepolicy.settings", "politique de mise à jour", "", in)
	core.OK(w, in)
}

// ---------- Anneaux ----------

// Ring : anneau de déploiement.
type Ring struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Position       int      `json:"position"`
	GroupIDs       []string `json:"group_ids"`
	GroupNames     []string `json:"group_names"`
	DelayDays      int      `json:"delay_days"`
	AutoCategories []string `json:"auto_categories"`
	DeadlineDays   int      `json:"deadline_days"`
	Reboot         string   `json:"reboot"`
	WindowID       *string  `json:"window_id"`
	WindowName     *string  `json:"window_name"`
	MinSuccessPct  int      `json:"min_success_pct"`
	RequireCAB     bool     `json:"require_cab"`
	Enabled        bool     `json:"enabled"`
	Machines       int      `json:"machines"`
}

var autoCats = []string{"security", "critical", "feature", "driver", "thirdparty", "other"}

func (f *feature) rings(ctx context.Context, onlyEnabled bool) ([]Ring, error) {
	q := `SELECT r.id::text, r.name, r.position, r.group_ids::text[], coalesce((SELECT array_agg(g.name ORDER BY g.name) FROM groups g WHERE g.id = ANY(r.group_ids)), '{}'),
		r.delay_days, r.auto_categories, r.deadline_days, r.reboot, r.window_id::text, w.name, r.min_success_pct, r.require_cab, r.enabled,
		(SELECT count(*) FROM machines m WHERE m.group_id = ANY(r.group_ids) AND NOT m.revoked)
		FROM update_rings r LEFT JOIN maintenance_windows w ON w.id=r.window_id`
	if onlyEnabled {
		q += ` WHERE r.enabled`
	}
	rows, err := f.d.DB.Query(ctx, q+` ORDER BY r.position, r.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ring{}
	for rows.Next() {
		var x Ring
		if err := rows.Scan(&x.ID, &x.Name, &x.Position, &x.GroupIDs, &x.GroupNames, &x.DelayDays, &x.AutoCategories, &x.DeadlineDays, &x.Reboot,
			&x.WindowID, &x.WindowName, &x.MinSuccessPct, &x.RequireCAB, &x.Enabled, &x.Machines); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (f *feature) listRings(w http.ResponseWriter, r *http.Request) {
	l, err := f.rings(r.Context(), false)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, l)
}

func (f *feature) saveRing(w http.ResponseWriter, r *http.Request) {
	var in Ring
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	if len(in.GroupIDs) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Choisissez au moins un groupe de machines"))
		return
	}
	for _, c := range in.AutoCategories {
		if !slices.Contains(autoCats, c) {
			core.Fail(w, r, core.ErrBadRequest("Catégorie inconnue : "+c))
			return
		}
	}
	if in.DelayDays < 0 || in.DelayDays > 90 || in.DeadlineDays < 0 || in.DeadlineDays > 90 || in.MinSuccessPct < 0 || in.MinSuccessPct > 100 {
		core.Fail(w, r, core.ErrBadRequest("Délais de 0 à 90 jours, seuil de 0 à 100 %"))
		return
	}
	if in.Reboot != "never" && in.Reboot != "always" {
		in.Reboot = "if_required"
	}
	if in.WindowID != nil && *in.WindowID == "" {
		in.WindowID = nil
	}
	ctx := r.Context()
	// Un groupe n'appartient qu'à un anneau.
	var clash string
	_ = f.d.DB.QueryRow(ctx, `SELECT name FROM update_rings WHERE id::text <> $1 AND group_ids && $2::text[]::uuid[] LIMIT 1`, chi.URLParam(r, "id"), in.GroupIDs).Scan(&clash)
	if clash != "" {
		core.Fail(w, r, core.ErrConflict("Un des groupes appartient déjà à l'anneau « "+clash+" »"))
		return
	}
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO update_rings(name, position, group_ids, delay_days, auto_categories, deadline_days, reboot, window_id, min_success_pct,
			require_cab, enabled) VALUES ($1,$2,$3::text[]::uuid[],$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id::text`, in.Name, in.Position, in.GroupIDs, in.DelayDays,
			core.NonNil(in.AutoCategories), in.DeadlineDays, in.Reboot, in.WindowID, in.MinSuccessPct, in.RequireCAB, in.Enabled).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE update_rings SET name=$2, position=$3, group_ids=$4::text[]::uuid[], delay_days=$5, auto_categories=$6, deadline_days=$7,
			reboot=$8, window_id=$9, min_success_pct=$10, require_cab=$11, enabled=$12 WHERE id::text=$1`, id, in.Name, in.Position, in.GroupIDs, in.DelayDays,
			core.NonNil(in.AutoCategories), in.DeadlineDays, in.Reboot, in.WindowID, in.MinSuccessPct, in.RequireCAB, in.Enabled)
	}
	if core.IsUniqueViolation(err) {
		core.Fail(w, r, core.ErrConflict("Un anneau porte déjà ce nom"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.ring_save", in.Name, "", map[string]any{"delay_days": in.DelayDays, "categories": in.AutoCategories,
		"deadline_days": in.DeadlineDays, "require_cab": in.RequireCAB, "enabled": in.Enabled})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteRing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var name string
	if err := f.d.DB.QueryRow(ctx, `DELETE FROM update_rings WHERE id::text=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.ring_delete", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Applications tierces ----------

func (f *feature) listApps(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT a.id::text, a.manager, a.package_id, a.name, a.pinned_version, a.enabled,
		(SELECT count(DISTINCT machine_id) FROM patches_missing pm WHERE `+appMatch+`)
		FROM update_apps a ORDER BY a.name, a.package_id`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, mgr, pkg, name, pin string
		var en bool
		var pending int
		if rows.Scan(&id, &mgr, &pkg, &name, &pin, &en, &pending) == nil {
			out = append(out, map[string]any{"id": id, "manager": mgr, "package_id": pkg, "name": name, "pinned_version": pin, "enabled": en, "pending": pending})
		}
	}
	core.OK(w, out)
}

// seenApps : mises à jour tierces remontées par les agents et non encore suivies.
func (f *feature) seenApps(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT regexp_replace(pm.patch_id, '^winget-user:', 'winget:'), max(pm.title), count(DISTINCT pm.machine_id) FROM patches_missing pm
		WHERE pm.category='thirdparty' AND NOT EXISTS (SELECT 1 FROM update_apps a WHERE `+appMatch+`)
		GROUP BY 1 ORDER BY 3 DESC, 1 LIMIT 500`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, title string
		var n int
		if rows.Scan(&id, &title, &n) == nil {
			mgr, pkg, _ := strings.Cut(id, ":")
			out = append(out, map[string]any{"patch_id": id, "manager": mgr, "package_id": pkg, "title": title, "machines": n})
		}
	}
	core.OK(w, out)
}

var managers = []string{"winget", "brew", "brew-cask"}

func (f *feature) saveApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Manager       string `json:"manager"`
		PackageID     string `json:"package_id"`
		Name          string `json:"name"`
		PinnedVersion string `json:"pinned_version"`
		Enabled       bool   `json:"enabled"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.PackageID = strings.TrimSpace(in.PackageID)
	if !slices.Contains(managers, in.Manager) || in.PackageID == "" || strings.ContainsAny(in.PackageID, " ;&|\"'`$") {
		core.Fail(w, r, core.ErrBadRequest("Gestionnaire ou identifiant de paquet invalide"))
		return
	}
	if in.Name == "" {
		in.Name = in.PackageID
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO update_apps(manager, package_id, name, pinned_version, enabled) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			in.Manager, in.PackageID, strings.TrimSpace(in.Name), strings.TrimSpace(in.PinnedVersion), in.Enabled).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE update_apps SET manager=$2, package_id=$3, name=$4, pinned_version=$5, enabled=$6 WHERE id::text=$1`,
			id, in.Manager, in.PackageID, strings.TrimSpace(in.Name), strings.TrimSpace(in.PinnedVersion), in.Enabled)
	}
	if core.IsUniqueViolation(err) {
		core.Fail(w, r, core.ErrConflict("Application déjà suivie"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.app_save", in.Manager+":"+in.PackageID, "", map[string]any{"pinned": in.PinnedVersion, "enabled": in.Enabled})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteApp(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM update_apps WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "updatepolicy.app_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// appMatch : une application suivie « winget » couvre aussi ses installations
// dans le profil de l'utilisateur (« winget-user:<Id> », 1.5).
const appMatch = `(pm.patch_id = a.manager || ':' || a.package_id OR (a.manager = 'winget' AND pm.patch_id = 'winget-user:' || a.package_id))`
