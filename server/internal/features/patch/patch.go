// Package patch (lot L14) : état des mises à jour système (Windows Update,
// apt/dnf, softwareupdate), approbation par mise à jour ou catégorie
// (globale ou par groupe), fenêtres de maintenance et rapport de conformité.
package patch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "patch", Order: 6, Register: register, Start: start})
}

type feature struct{ d *deps.Deps }

var categories = []string{"security", "critical", "feature", "driver", "thirdparty", "other"}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Hub.HandleReport(proto.ReportPatches, func(ctx context.Context, machineID string, data json.RawMessage) {
		var res proto.PatchScanResult
		if json.Unmarshal(data, &res) == nil {
			_ = f.store(ctx, machineID, res)
		}
	})
	d.Jobs.OnResult(proto.ModulePatch, f.onResult)

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.read"))
		r.Get("/api/patches", f.list)
		r.Get("/api/patches/compliance", f.compliance)
		r.Get("/api/patches/approvals", f.listApprovals)
		r.Get("/api/patches/windows", f.listWindows)
		r.Get("/api/patches/{patch}/machines", f.patchMachines)
		r.Get("/api/machines/{id}/patches", f.machinePatches)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.approve"))
		r.Post("/api/patches/scan", f.scan)
		r.Post("/api/patches/install", f.install)
		r.Post("/api/patches/approvals", f.saveApproval)
		r.Delete("/api/patches/approvals/{id}", f.deleteApproval)
		r.Post("/api/patches/windows", f.saveWindow)
		r.Put("/api/patches/windows/{id}", f.saveWindow)
		r.Delete("/api/patches/windows/{id}", f.deleteWindow)
		r.Post("/api/patches/windows/{id}/run", f.runWindowNow)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "patch.windows", 20*time.Second, time.Minute, f.checkWindows)
}

// ---------- Stockage ----------

func (f *feature) store(ctx context.Context, machineID string, res proto.PatchScanResult) error {
	tx, err := f.d.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO patch_state(machine_id, source, pending_reboot, scanned_at) VALUES ($1,$2,$3,now())
		ON CONFLICT (machine_id) DO UPDATE SET source=EXCLUDED.source, pending_reboot=EXCLUDED.pending_reboot, scanned_at=now()`,
		machineID, res.Source, res.PendingReboot); err != nil {
		return err
	}
	ids := make([]string, 0, len(res.Missing))
	for _, p := range res.Missing {
		if p.ID == "" {
			continue
		}
		cat := p.Category
		if !slices.Contains(categories, cat) {
			cat = "other"
		}
		ids = append(ids, p.ID)
		if _, err := tx.Exec(ctx, `INSERT INTO patches_missing(machine_id, patch_id, title, kb, category, severity, reboot) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (machine_id, patch_id) DO UPDATE SET title=EXCLUDED.title, kb=EXCLUDED.kb, category=EXCLUDED.category,
			severity=EXCLUDED.severity, reboot=EXCLUDED.reboot`, machineID, p.ID, p.Title, p.KB, cat, p.Severity, p.RebootRequired); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM patches_missing WHERE machine_id=$1 AND NOT (patch_id = ANY($2))`, machineID, ids); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (f *feature) onResult(ctx context.Context, r jobs.Result) {
	if r.Status != proto.StatusSuccess && r.Status != proto.StatusFailed {
		return
	}
	switch r.Action {
	case proto.PatchScan:
		var res proto.PatchScanResult
		if r.Status == proto.StatusSuccess && json.Unmarshal(r.Data, &res) == nil {
			_ = f.store(ctx, r.MachineID, res)
		}
	case proto.PatchInstall:
		var res proto.PatchInstallResult
		if json.Unmarshal(r.Data, &res) == nil {
			if res.RebootRequired && !res.Rebooting {
				_, _ = f.d.DB.Exec(ctx, `UPDATE patch_state SET pending_reboot=true WHERE machine_id=$1`, r.MachineID)
			}
			if len(res.Installed) > 0 {
				_, _ = f.d.DB.Exec(ctx, `DELETE FROM patches_missing WHERE machine_id=$1 AND patch_id = ANY($2)`, r.MachineID, res.Installed)
			}
		}
		// Nouveau scan pour rafraîchir l'état (après redémarrage éventuel).
		_, _ = f.d.Jobs.Dispatch(context.WithoutCancel(ctx), jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchScan,
			Description: "Analyse des mises à jour (après installation)", Targets: core.Targets{MachineIDs: []string{r.MachineID}},
			TimeoutSeconds: 1800, Source: "patch"})
	}
}

// ---------- Approbations ----------

type approval struct {
	ID        string    `json:"id"`
	Scope     string    `json:"scope"`
	Value     string    `json:"value"`
	GroupID   *string   `json:"group_id"`
	GroupName *string   `json:"group_name"`
	Decision  string    `json:"decision"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

func (f *feature) loadApprovals(ctx context.Context) ([]approval, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT a.id::text, a.scope, a.value, a.group_id::text, g.name, a.decision, a.created_by, a.created_at
		FROM patch_approvals a LEFT JOIN groups g ON g.id=a.group_id ORDER BY a.scope, a.value`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []approval{}
	for rows.Next() {
		var a approval
		if err := rows.Scan(&a.ID, &a.Scope, &a.Value, &a.GroupID, &a.GroupName, &a.Decision, &a.CreatedBy, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Decide renvoie "approved", "declined" ou "" (non décidé). Priorité : règle
// de groupe avant règle globale ; mise à jour précise avant catégorie.
func Decide(list []approval, patchID, category, groupID string) string {
	find := func(scope, value string, group bool) string {
		for _, a := range list {
			if a.Scope != scope || a.Value != value {
				continue
			}
			if group && a.GroupID != nil && *a.GroupID == groupID {
				return a.Decision
			}
			if !group && a.GroupID == nil {
				return a.Decision
			}
		}
		return ""
	}
	for _, step := range []struct {
		scope, value string
		group        bool
	}{{"patch", patchID, true}, {"patch", patchID, false}, {"category", category, true}, {"category", category, false}} {
		if step.group && groupID == "" {
			continue
		}
		if d := find(step.scope, step.value, step.group); d != "" {
			return d
		}
	}
	return ""
}

func (f *feature) listApprovals(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadApprovals(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) saveApproval(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope    string   `json:"scope"`
		Values   []string `json:"values"`
		GroupID  string   `json:"group_id"`
		Decision string   `json:"decision"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Scope != "patch" && in.Scope != "category" {
		core.Fail(w, r, core.ErrBadRequest("Portée invalide (patch ou category)"))
		return
	}
	if in.Decision != "declined" {
		in.Decision = "approved"
	}
	if len(in.Values) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Aucune valeur"))
		return
	}
	p := rbac.From(r.Context())
	var group any
	if in.GroupID != "" {
		if err := rbac.CheckTargets(r.Context(), f.d.DB, p, core.Targets{GroupIDs: []string{in.GroupID}}); err != nil {
			core.Fail(w, r, err)
			return
		}
		group = in.GroupID
	} else if !p.Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Approbation globale réservée aux comptes sans restriction de groupe"))
		return
	}
	for _, v := range in.Values {
		if in.Scope == "category" && !slices.Contains(categories, v) {
			core.Fail(w, r, core.ErrBadRequest("Catégorie inconnue : "+v))
			return
		}
		if _, err := f.d.DB.Exec(r.Context(), `INSERT INTO patch_approvals(scope, value, group_id, decision, created_by) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (scope, value, coalesce(group_id, '00000000-0000-0000-0000-000000000000'::uuid))
			DO UPDATE SET decision=EXCLUDED.decision, created_by=EXCLUDED.created_by, created_at=now()`,
			in.Scope, v, group, in.Decision, p.Username); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(r.Context(), "patch.approval", in.Scope, "", in)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) deleteApproval(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM patch_approvals WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "patch.approval_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Consultation ----------

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	where := "NOT m.revoked AND " + scope
	if v := r.URL.Query().Get("group_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND m.group_id::text=$%d", len(args))
	}
	if v := r.URL.Query().Get("category"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND pm.category=$%d", len(args))
	}
	if v := r.URL.Query().Get("q"); v != "" {
		args = append(args, core.LikePattern(v))
		where += fmt.Sprintf(" AND (pm.title ILIKE $%d OR pm.kb ILIKE $%d OR pm.patch_id ILIKE $%d)", len(args), len(args), len(args))
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT pm.patch_id, max(pm.title), max(pm.kb), max(pm.category), max(pm.severity), bool_or(pm.reboot),
		count(*), min(pm.first_seen) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE `+where+`
		GROUP BY pm.patch_id ORDER BY count(*) DESC, max(pm.title) LIMIT 2000`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	approvals, _ := f.loadApprovals(r.Context())
	group := r.URL.Query().Get("group_id")
	type item struct {
		ID        string    `json:"id"`
		Title     string    `json:"title"`
		KB        string    `json:"kb"`
		Category  string    `json:"category"`
		Severity  string    `json:"severity"`
		Reboot    bool      `json:"reboot"`
		Machines  int       `json:"machines"`
		FirstSeen time.Time `json:"first_seen"`
		Decision  string    `json:"decision"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.ID, &it.Title, &it.KB, &it.Category, &it.Severity, &it.Reboot, &it.Machines, &it.FirstSeen); err != nil {
			core.Fail(w, r, err)
			return
		}
		it.Decision = Decide(approvals, it.ID, it.Category, group)
		out = append(out, it)
	}
	core.OK(w, out)
}

func (f *feature) patchMachines(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{chi.URLParam(r, "patch")}
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT m.id::text, m.hostname, coalesce(g.name,''), m.online, pm.first_seen FROM patches_missing pm
		JOIN machines m ON m.id=pm.machine_id LEFT JOIN groups g ON g.id=m.group_id WHERE pm.patch_id=$1 AND NOT m.revoked AND `+scope+` ORDER BY m.hostname`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type item struct {
		ID        string    `json:"id"`
		Hostname  string    `json:"hostname"`
		Group     string    `json:"group"`
		Online    bool      `json:"online"`
		FirstSeen time.Time `json:"first_seen"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		if rows.Scan(&it.ID, &it.Hostname, &it.Group, &it.Online, &it.FirstSeen) == nil {
			out = append(out, it)
		}
	}
	core.OK(w, out)
}

func (f *feature) machinePatches(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var source string
	var reboot bool
	var scanned *time.Time
	_ = f.d.DB.QueryRow(r.Context(), `SELECT source, pending_reboot, scanned_at FROM patch_state WHERE machine_id=$1`, id).Scan(&source, &reboot, &scanned)
	var groupID *string
	_ = f.d.DB.QueryRow(r.Context(), `SELECT group_id::text FROM machines WHERE id=$1`, id).Scan(&groupID)
	g := ""
	if groupID != nil {
		g = *groupID
	}
	approvals, _ := f.loadApprovals(r.Context())
	rows, err := f.d.DB.Query(r.Context(), `SELECT patch_id, title, kb, category, severity, reboot, first_seen FROM patches_missing WHERE machine_id=$1 ORDER BY category, title`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type item struct {
		ID        string    `json:"id"`
		Title     string    `json:"title"`
		KB        string    `json:"kb"`
		Category  string    `json:"category"`
		Severity  string    `json:"severity"`
		Reboot    bool      `json:"reboot"`
		FirstSeen time.Time `json:"first_seen"`
		Decision  string    `json:"decision"`
	}
	list := []item{}
	for rows.Next() {
		var it item
		if rows.Scan(&it.ID, &it.Title, &it.KB, &it.Category, &it.Severity, &it.Reboot, &it.FirstSeen) == nil {
			it.Decision = Decide(approvals, it.ID, it.Category, g)
			list = append(list, it)
		}
	}
	core.OK(w, map[string]any{"source": source, "pending_reboot": reboot, "scanned_at": scanned, "missing": list})
}

func (f *feature) compliance(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	ctx := r.Context()
	approvals, _ := f.loadApprovals(ctx)
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text, coalesce(m.group_id::text,''), coalesce(g.name,'(sans groupe)'), ps.machine_id IS NOT NULL,
		coalesce(ps.pending_reboot,false) FROM machines m LEFT JOIN groups g ON g.id=m.group_id LEFT JOIN patch_state ps ON ps.machine_id=m.id
		WHERE NOT m.revoked AND `+scope, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	type machine struct {
		group, groupName string
		scanned, reboot  bool
	}
	machines := map[string]*machine{}
	for rows.Next() {
		var id string
		m := &machine{}
		if rows.Scan(&id, &m.group, &m.groupName, &m.scanned, &m.reboot) == nil {
			machines[id] = m
		}
	}
	rows.Close()
	// Mises à jour approuvées manquantes par machine.
	missingApproved := map[string]int{}
	missingAny := map[string]int{}
	prow, err := f.d.DB.Query(ctx, `SELECT pm.machine_id::text, pm.patch_id, pm.category FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE NOT m.revoked AND `+scope, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for prow.Next() {
		var mid, pid, cat string
		if prow.Scan(&mid, &pid, &cat) != nil {
			continue
		}
		m := machines[mid]
		if m == nil {
			continue
		}
		missingAny[mid]++
		if Decide(approvals, pid, cat, m.group) == "approved" {
			missingApproved[mid]++
		}
	}
	prow.Close()
	type row struct {
		GroupID         string  `json:"group_id"`
		Group           string  `json:"group"`
		Machines        int     `json:"machines"`
		Scanned         int     `json:"scanned"`
		UpToDate        int     `json:"up_to_date"`
		MissingApproved int     `json:"missing_approved"`
		MissingAny      int     `json:"missing_any"`
		RebootPending   int     `json:"reboot_pending"`
		CompliancePct   float64 `json:"compliance_pct"`
	}
	byGroup := map[string]*row{}
	for id, m := range machines {
		g := byGroup[m.group]
		if g == nil {
			g = &row{GroupID: m.group, Group: m.groupName}
			byGroup[m.group] = g
		}
		g.Machines++
		if m.scanned {
			g.Scanned++
			if missingApproved[id] == 0 {
				g.UpToDate++
			}
		}
		if missingApproved[id] > 0 {
			g.MissingApproved++
		}
		if missingAny[id] > 0 {
			g.MissingAny++
		}
		if m.reboot {
			g.RebootPending++
		}
	}
	out := []row{}
	for _, g := range byGroup {
		if g.Scanned > 0 {
			g.CompliancePct = float64(g.UpToDate) * 100 / float64(g.Scanned)
		}
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b row) int { return strings.Compare(a.Group, b.Group) })
	core.OK(w, out)
}

// ---------- Actions ----------

func (f *feature) scan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Targets core.Targets `json:"targets"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Targets.Empty() {
		core.Fail(w, r, core.ErrBadRequest("Aucune cible"))
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.d.Jobs.Dispatch(r.Context(), jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchScan, Description: "Analyse des mises à jour",
		Targets: in.Targets, TimeoutSeconds: 1800, Source: "patch"})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": id})
}

// approvedFor calcule, pour chaque groupe des machines ciblées, la liste des
// mises à jour approuvées manquantes.
func (f *feature) approvedFor(ctx context.Context, machineIDs []string) (map[string][]string, map[string][]string, error) {
	approvals, err := f.loadApprovals(ctx)
	if err != nil {
		return nil, nil, err
	}
	rows, err := f.d.DB.Query(ctx, `SELECT pm.machine_id::text, coalesce(m.group_id::text,''), pm.patch_id, pm.category FROM patches_missing pm
		JOIN machines m ON m.id=pm.machine_id WHERE pm.machine_id::text = ANY($1)`, machineIDs)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	patches := map[string][]string{} // groupe -> patchs
	members := map[string][]string{} // groupe -> machines
	for rows.Next() {
		var mid, gid, pid, cat string
		if rows.Scan(&mid, &gid, &pid, &cat) != nil {
			continue
		}
		if Decide(approvals, pid, cat, gid) != "approved" {
			continue
		}
		if !slices.Contains(patches[gid], pid) {
			patches[gid] = append(patches[gid], pid)
		}
		if !slices.Contains(members[gid], mid) {
			members[gid] = append(members[gid], mid)
		}
	}
	return patches, members, rows.Err()
}

func validReboot(s string) string {
	if s == "never" || s == "always" {
		return s
	}
	return "if_required"
}

// deployApproved crée un job d'installation par groupe.
func (f *feature) deployApproved(ctx context.Context, targets core.Targets, reboot, label string) ([]string, error) {
	ids, err := core.ResolveTargets(ctx, f.d.DB, targets)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	patches, members, err := f.approvedFor(ctx, ids)
	if err != nil {
		return nil, err
	}
	jobsIDs := []string{}
	for g, list := range patches {
		id, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchInstall,
			Description: fmt.Sprintf("%s : %d mise(s) à jour approuvée(s)", label, len(list)),
			Payload:     proto.PatchInstallRequest{IDs: list, Reboot: reboot},
			Targets:     core.Targets{MachineIDs: members[g]}, TimeoutSeconds: 4 * 3600, ExpiresIn: 6 * time.Hour, Source: "patch"})
		if err != nil {
			return jobsIDs, err
		}
		jobsIDs = append(jobsIDs, id)
	}
	return jobsIDs, nil
}

func (f *feature) install(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Targets core.Targets `json:"targets"`
		IDs     []string     `json:"ids"` // vide = toutes les mises à jour approuvées
		Reboot  string       `json:"reboot"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Targets.Empty() {
		core.Fail(w, r, core.ErrBadRequest("Aucune cible"))
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	reboot := validReboot(in.Reboot)
	var ids []string
	var err error
	if len(in.IDs) > 0 {
		var id string
		id, err = f.d.Jobs.Dispatch(r.Context(), jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchInstall,
			Description: fmt.Sprintf("Installation de %d mise(s) à jour", len(in.IDs)),
			Payload:     proto.PatchInstallRequest{IDs: in.IDs, Reboot: reboot}, Targets: in.Targets, TimeoutSeconds: 4 * 3600, Source: "patch"})
		ids = []string{id}
	} else {
		ids, err = f.deployApproved(r.Context(), in.Targets, reboot, "Installation immédiate")
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "patch.install", "", "", in)
	core.OK(w, map[string]any{"job_ids": core.NonNil(ids)})
}

// ---------- Fenêtres de maintenance ----------

type window struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Targets         core.Targets `json:"targets"`
	Days            []int32      `json:"days"`
	StartTime       string       `json:"start_time"`
	DurationMinutes int          `json:"duration_minutes"`
	Reboot          string       `json:"reboot"`
	Enabled         bool         `json:"enabled"`
	LastRun         *time.Time   `json:"last_run"`
}

func (f *feature) loadWindows(ctx context.Context) ([]window, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, name, targets, days, start_time, duration_minutes, reboot, enabled, last_run FROM maintenance_windows ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []window{}
	for rows.Next() {
		var mw window
		var t []byte
		if err := rows.Scan(&mw.ID, &mw.Name, &t, &mw.Days, &mw.StartTime, &mw.DurationMinutes, &mw.Reboot, &mw.Enabled, &mw.LastRun); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(t, &mw.Targets)
		out = append(out, mw)
	}
	return out, rows.Err()
}

func (f *feature) listWindows(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadWindows(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func parseHHMM(s string) (int, int, bool) {
	h, m, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, 0, false
	}
	return hh, mm, true
}

func (f *feature) saveWindow(w http.ResponseWriter, r *http.Request) {
	var in window
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" || in.Targets.Empty() {
		core.Fail(w, r, core.ErrBadRequest("Nom et cibles obligatoires"))
		return
	}
	if _, _, ok := parseHHMM(in.StartTime); !ok {
		core.Fail(w, r, core.ErrBadRequest("Heure de début invalide (HH:MM)"))
		return
	}
	for _, d := range in.Days {
		if d < 0 || d > 6 {
			core.Fail(w, r, core.ErrBadRequest("Jour invalide (0 = dimanche … 6 = samedi)"))
			return
		}
	}
	if in.DurationMinutes < 15 {
		in.DurationMinutes = 15
	}
	in.Reboot = validReboot(in.Reboot)
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	t, _ := json.Marshal(in.Targets)
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO maintenance_windows(name, targets, days, start_time, duration_minutes, reboot, enabled)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, in.Name, t, core.NonNil(in.Days), in.StartTime, in.DurationMinutes, in.Reboot, in.Enabled).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE maintenance_windows SET name=$2, targets=$3, days=$4, start_time=$5, duration_minutes=$6, reboot=$7, enabled=$8 WHERE id=$1`,
			id, in.Name, t, core.NonNil(in.Days), in.StartTime, in.DurationMinutes, in.Reboot, in.Enabled)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "patch.window_save", in.Name, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteWindow(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM maintenance_windows WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "patch.window_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) runWindowNow(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadWindows(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, mw := range list {
		if mw.ID == chi.URLParam(r, "id") {
			if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), mw.Targets); err != nil {
				core.Fail(w, r, err)
				return
			}
			ids, err := f.runWindow(r.Context(), mw)
			if err != nil {
				core.Fail(w, r, err)
				return
			}
			_ = f.d.Audit.Record(r.Context(), "patch.window_run", mw.Name, "", nil)
			core.OK(w, map[string]any{"job_ids": core.NonNil(ids)})
			return
		}
	}
	core.Fail(w, r, core.ErrNotFound("Fenêtre introuvable"))
}

func (f *feature) runWindow(ctx context.Context, mw window) ([]string, error) {
	_, _ = f.d.DB.Exec(ctx, `UPDATE maintenance_windows SET last_run=now() WHERE id=$1`, mw.ID)
	return f.deployApproved(ctx, mw.Targets, mw.Reboot, "Fenêtre « "+mw.Name+" »")
}

// WindowDue indique si la fenêtre doit démarrer à l'instant now (heure locale
// du serveur) : jour autorisé, dans les 10 minutes suivant l'heure de début,
// et pas déjà lancée depuis 12 h.
func WindowDue(mw window, now time.Time) bool {
	if !mw.Enabled {
		return false
	}
	h, m, ok := parseHHMM(mw.StartTime)
	if !ok || !slices.Contains(mw.Days, int32(now.Weekday())) {
		return false
	}
	startAt := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location())
	if now.Before(startAt) || now.Sub(startAt) > 10*time.Minute {
		return false
	}
	return mw.LastRun == nil || now.Sub(*mw.LastRun) > 12*time.Hour
}

func (f *feature) checkWindows(ctx context.Context) {
	list, err := f.loadWindows(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, mw := range list {
		if WindowDue(mw, now) {
			if ids, err := f.runWindow(ctx, mw); err != nil {
				f.d.Log.Warn("fenêtre de maintenance", "window", mw.Name, "err", err)
			} else {
				f.d.Log.Info("fenêtre de maintenance lancée", "window", mw.Name, "jobs", len(ids))
			}
		}
	}
}
