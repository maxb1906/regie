package updatepolicy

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
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/features/tickets"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

const actorName = "politique de mise à jour"

func policyCtx(ctx context.Context) context.Context {
	return core.WithActor(context.WithoutCancel(ctx), core.Actor{Username: actorName})
}

// ---------- Règles pures (testées) ----------

// Tally : résultats d'installation d'un patch dans un anneau.
type Tally struct{ OK, Failed int }

// Gate : un patch peut passer à l'anneau suivant si l'anneau précédent l'a
// installé avec un taux de réussite suffisant, ou s'il n'en avait pas besoin.
func Gate(hasPrev bool, prevWaved, prevMissing bool, t Tally, minPct int) bool {
	if !hasPrev {
		return true
	}
	if prevWaved {
		total := t.OK + t.Failed
		return total > 0 && t.OK*100 >= minPct*total
	}
	return !prevMissing
}

// Eligible : catégorie automatique, délai écoulé, application tierce suivie et non épinglée.
func Eligible(category string, firstSeen, now time.Time, ring Ring, thirdPartyAllowed bool) bool {
	if !slices.Contains(ring.AutoCategories, category) {
		return false
	}
	if category == "thirdparty" && !thirdPartyAllowed {
		return false
	}
	return !firstSeen.After(now.Add(-time.Duration(ring.DelayDays) * 24 * time.Hour))
}

// NextWindow : prochain début de fenêtre (jours 0 = dimanche, « HH:MM » local).
func NextWindow(days []int32, start string, now time.Time) time.Time {
	h, m := 22, 0
	if a, b, ok := strings.Cut(start, ":"); ok {
		h, _ = strconv.Atoi(a)
		m, _ = strconv.Atoi(b)
	}
	for i := 0; i < 8; i++ {
		d := now.AddDate(0, 0, i)
		t := time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, now.Location())
		if t.After(now) && (len(days) == 0 || slices.Contains(days, int32(t.Weekday()))) {
			return t
		}
	}
	return now.Add(time.Hour)
}

// ---------- Évaluation des anneaux ----------

func (f *feature) evaluateNow(w http.ResponseWriter, r *http.Request) {
	_ = f.d.Audit.Record(r.Context(), "updatepolicy.evaluate", "politique de mise à jour", "", nil)
	go f.evaluate(context.WithoutCancel(r.Context()))
	core.OK(w, map[string]any{"ok": true})
}

type candidate struct {
	ID, Category, Title string
	FirstSeen           time.Time
}

func (f *feature) evaluate(ctx context.Context) {
	if !f.mu.TryLock() {
		return
	}
	defer f.mu.Unlock()
	ctx = policyCtx(ctx)
	if f.settings(ctx).Enabled {
		rings, err := f.rings(ctx, true)
		if err != nil {
			return
		}
		apps := f.allowedApps(ctx)
		now := time.Now()
		for i, ring := range rings {
			var prev *Ring
			if i > 0 {
				prev = &rings[i-1]
			}
			ids := f.ringCandidates(ctx, ring, prev, apps, now)
			if len(ids) > 0 {
				if _, err := f.createWave(ctx, "ring", &ring, ring.GroupIDs, ids, ring.Reboot, false, "", ""); err != nil {
					f.d.Log.Warn("politique de mise à jour : vague non créée", "ring", ring.Name, "err", err)
				}
			}
		}
	}
	f.progress(ctx)
}

// allowedApps : identifiants tiers suivis et non épinglés.
func (f *feature) allowedApps(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	rows, err := f.d.DB.Query(ctx, `SELECT manager, package_id FROM update_apps WHERE enabled AND pinned_version = ''`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var mgr, pkg string
		if rows.Scan(&mgr, &pkg) == nil {
			out[mgr+":"+pkg] = true
			if mgr == "winget" {
				out["winget-user:"+pkg] = true
			}
		}
	}
	return out
}

func (f *feature) ringCandidates(ctx context.Context, ring Ring, prev *Ring, apps map[string]bool, now time.Time) []string {
	rows, err := f.d.DB.Query(ctx, `SELECT pm.patch_id, max(pm.category), max(pm.title), (SELECT min(x.first_seen) FROM patches_missing x WHERE x.patch_id=pm.patch_id)
		FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE m.group_id::text = ANY($1) AND NOT m.revoked
		AND NOT EXISTS (SELECT 1 FROM update_waves w WHERE w.ring_id::text=$2 AND pm.patch_id = ANY(w.patch_ids) AND w.state <> 'cancelled')
		AND NOT EXISTS (SELECT 1 FROM patch_approvals a WHERE a.scope='patch' AND a.value=pm.patch_id AND a.decision='declined'
		                AND (a.group_id IS NULL OR a.group_id::text = ANY($1)))
		GROUP BY pm.patch_id ORDER BY pm.patch_id`, ring.GroupIDs, ring.ID)
	if err != nil {
		return nil
	}
	var cands []candidate
	for rows.Next() {
		var c candidate
		if rows.Scan(&c.ID, &c.Category, &c.Title, &c.FirstSeen) == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()
	var prevWaved, prevMissing map[string]bool
	tallies := map[string]Tally{}
	if prev != nil {
		prevWaved, prevMissing = map[string]bool{}, map[string]bool{}
		if rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT unnest(patch_ids) FROM update_waves WHERE ring_id::text=$1 AND state IN ('approved','done')`, prev.ID); err == nil {
			for rows.Next() {
				var p string
				if rows.Scan(&p) == nil {
					prevWaved[p] = true
				}
			}
			rows.Close()
		}
		if rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT pm.patch_id FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id
			WHERE m.group_id::text = ANY($1) AND NOT m.revoked`, prev.GroupIDs); err == nil {
			for rows.Next() {
				var p string
				if rows.Scan(&p) == nil {
					prevMissing[p] = true
				}
			}
			rows.Close()
		}
		if rows, err := f.d.DB.Query(ctx, `SELECT r.patch_id, count(*) FILTER (WHERE r.status='installed'), count(*) FILTER (WHERE r.status='failed')
			FROM update_wave_results r JOIN update_waves w ON w.id=r.wave_id WHERE w.ring_id::text=$1 GROUP BY r.patch_id`, prev.ID); err == nil {
			for rows.Next() {
				var p string
				var t Tally
				if rows.Scan(&p, &t.OK, &t.Failed) == nil {
					tallies[p] = t
				}
			}
			rows.Close()
		}
	}
	out := []string{}
	for _, c := range cands {
		if !Eligible(c.Category, c.FirstSeen, now, ring, apps[c.ID]) {
			continue
		}
		minPct := ring.MinSuccessPct
		if prev != nil && !Gate(true, prevWaved[c.ID], prevMissing[c.ID], tallies[c.ID], minPct) {
			continue
		}
		out = append(out, c.ID)
		if len(out) >= 200 {
			break
		}
	}
	return out
}

// ---------- Vagues ----------

// createWave enregistre la vague et son changement (standard pré-approuvé, ou
// normal / urgent soumis au CAB).
func (f *feature) createWave(ctx context.Context, kind string, ring *Ring, groupIDs, patchIDs []string, reboot string, emergency bool, title, justification string) (string, error) {
	svc := f.tk()
	if svc == nil {
		return "", core.ErrUnavailable("Ticketing indisponible")
	}
	st := f.settings(ctx)
	tp, err := svc.TemplateByName(ctx, st.TemplateName)
	if err != nil {
		return "", err
	}
	ringName := "hors politique"
	var ringID any
	cab := kind == "manual"
	if ring != nil {
		ringName, ringID, cab = ring.Name, ring.ID, ring.RequireCAB
	}
	var waveID string
	if err := f.d.DB.QueryRow(ctx, `INSERT INTO update_waves(kind, ring_id, ring_name, group_ids, patch_ids, reboot, created_by)
		VALUES ($1,$2,$3,$4::text[]::uuid[],$5,$6,$7) RETURNING id::text`, kind, ringID, ringName, groupIDs, patchIDs, reboot,
		core.ActorFrom(ctx).Username).Scan(&waveID); err != nil {
		return "", err
	}
	// Machines concernées et titres des mises à jour.
	machines := []string{}
	if rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT pm.machine_id::text FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id
		WHERE m.group_id::text = ANY($1) AND pm.patch_id = ANY($2) AND NOT m.revoked`, groupIDs, patchIDs); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				machines = append(machines, id)
			}
		}
		rows.Close()
	}
	var lines []string
	if rows, err := f.d.DB.Query(ctx, `SELECT patch_id, max(title), max(category), count(DISTINCT machine_id) FROM patches_missing WHERE patch_id = ANY($1)
		GROUP BY patch_id ORDER BY max(title) LIMIT 60`, patchIDs); err == nil {
		for rows.Next() {
			var id, t, c string
			var n int
			if rows.Scan(&id, &t, &c, &n) == nil {
				lines = append(lines, fmt.Sprintf("- %s (%s, %d poste(s))", t, c, n))
			}
		}
		rows.Close()
	}
	if len(patchIDs) > len(lines) {
		lines = append(lines, fmt.Sprintf("… %d mise(s) à jour au total", len(patchIDs)))
	}
	if title == "" {
		title = fmt.Sprintf("Mises à jour — anneau « %s » (%d)", ringName, len(patchIDs))
	}
	desc := "Vague de déploiement créée par la politique de mise à jour.\n\n" + strings.Join(lines, "\n")
	start := time.Now().Add(10 * time.Minute)
	if ring != nil && ring.WindowID != nil {
		var days []int32
		var at string
		if f.d.DB.QueryRow(ctx, `SELECT days, start_time FROM maintenance_windows WHERE id::text=$1`, *ring.WindowID).Scan(&days, &at) == nil {
			start = NextWindow(days, at, time.Now())
		}
	}
	var change tickets.Ticket
	if cab {
		integ := tc.Of(f.d).Current().Types.Integrations
		ctype := ""
		if emergency {
			ctype = waveEmergency(tc.Of(f.d).Current(), integ.Wave)
		}
		end := start.Add(time.Duration(tp.DurationMinutes) * time.Minute)
		if justification == "" {
			justification = "Maintien des postes à jour (politique de mise à jour)."
		}
		change, err = svc.Create(ctx, tickets.CreateInput{Type: integ.Wave, ChangeType: ctype, Title: title, Description: desc, Category: tp.Category,
			ImplPlan: tp.ImplPlan, BackoutPlan: tp.BackoutPlan, TestPlan: tp.TestPlan, Risk: tp.Risk, PlannedStart: &start, PlannedEnd: &end,
			MachineIDs: machines, Justification: justification, TemplateID: tp.ID, Source: "updatepolicy"})
		if err == nil {
			if serr := svc.Submit(ctx, change); serr != nil {
				_ = svc.AddComment(ctx, change.ID, "internal", "Soumission automatique au CAB impossible : "+serr.Error(), nil)
			}
		}
	} else {
		change, err = svc.FromTemplate(ctx, tickets.TemplateInput{TemplateID: tp.ID, Title: title, Description: desc, PlannedStart: &start,
			MachineIDs: machines, Source: "updatepolicy"})
	}
	if err != nil {
		_, _ = f.d.DB.Exec(ctx, `UPDATE update_waves SET state='cancelled', finished_at=now() WHERE id=$1`, waveID)
		return "", err
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE update_waves SET change_id=$2 WHERE id=$1`, waveID, change.ID); err != nil {
		return "", err
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.wave_create", title, "", map[string]any{"wave": waveID, "change": change.Ref, "patches": len(patchIDs), "machines": len(machines)})
	// Changement standard : déjà approuvé.
	if cur, err := svc.Get(ctx, change.ID); err == nil && cur.StatusPurpose == tc.PurposeApproved {
		f.approveWave(ctx, waveID)
	}
	return waveID, nil
}

// waveEmergency : variante d'urgence du type des vagues (« emergency » du préréglage).
func waveEmergency(c *tc.Config, typ string) string {
	if v := c.Type(typ).Variant("emergency"); v != nil {
		return v.Key
	}
	return ""
}

// move fait avancer le changement vers un rôle technique ou une catégorie ; un
// workflow qui ne le permet pas laisse une note au lieu de bloquer la vague.
func (f *feature) move(ctx context.Context, ch tickets.Ticket, to string, in tickets.UpdateInput) {
	if err := f.tk().MoveTo(ctx, ch, to, in); err != nil {
		_ = f.tk().AddComment(ctx, ch.ID, "internal", strings.TrimSpace(in.Note+"\n\nStatut inchangé : "+err.Error()), nil)
	}
}

// onChange : décision du CAB (ou changement standard) → vague.
func (f *feature) onChange(ctx context.Context, changeID, purpose string) {
	ctx = policyCtx(ctx)
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM update_waves WHERE change_id::text=$1 AND state='awaiting_change'`, changeID)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		switch purpose {
		case tc.PurposeApproved:
			f.approveWave(ctx, id)
		case tc.PurposeRejected, tc.PurposeCancelled:
			_, _ = f.d.DB.Exec(ctx, `UPDATE update_waves SET state=$2, finished_at=now() WHERE id::text=$1 AND state='awaiting_change'`, id, purpose)
		}
	}
}

type wave struct {
	ID, Kind, RingName, Reboot, State string
	RingID, ChangeID                  *string
	GroupIDs, PatchIDs                []string
	DeadlineAt, ForcedAt, ApprovedAt  *time.Time
}

func (f *feature) loadWave(ctx context.Context, id string) (wave, error) {
	var w wave
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, kind, ring_id::text, ring_name, group_ids::text[], patch_ids, change_id::text, state, reboot, deadline_at, forced_at, approved_at
		FROM update_waves WHERE id::text=$1`, id).Scan(&w.ID, &w.Kind, &w.RingID, &w.RingName, &w.GroupIDs, &w.PatchIDs, &w.ChangeID, &w.State, &w.Reboot,
		&w.DeadlineAt, &w.ForcedAt, &w.ApprovedAt)
	if core.IsNoRows(err) {
		return w, core.ErrNotFound("Vague introuvable")
	}
	return w, err
}

// approveWave écrit les approbations de patchs pour les groupes de la vague.
func (f *feature) approveWave(ctx context.Context, id string) {
	var deadlineDays int
	_ = f.d.DB.QueryRow(ctx, `SELECT coalesce(r.deadline_days, 0) FROM update_waves w LEFT JOIN update_rings r ON r.id=w.ring_id WHERE w.id::text=$1`, id).Scan(&deadlineDays)
	tag, err := f.d.DB.Exec(ctx, `UPDATE update_waves SET state='approved', approved_at=now(), deadline_at=now() + make_interval(days => $2)
		WHERE id::text=$1 AND state='awaiting_change'`, id, deadlineDays)
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	w, err := f.loadWave(ctx, id)
	if err != nil {
		return
	}
	ref := ""
	svc := f.tk()
	var ch tickets.Ticket
	if svc != nil && w.ChangeID != nil {
		if ch, err = svc.Get(ctx, *w.ChangeID); err == nil {
			ref = " (" + ch.Ref + ")"
		}
	}
	by := "politique : " + w.RingName + ref
	for _, g := range w.GroupIDs {
		for _, p := range w.PatchIDs {
			_, _ = f.d.DB.Exec(ctx, `INSERT INTO patch_approvals(scope, value, group_id, decision, created_by) VALUES ('patch',$1,$2,'approved',$3)
				ON CONFLICT DO NOTHING`, p, g, by)
		}
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.wave_approved", w.RingName+ref, "", map[string]any{"wave": w.ID, "patches": len(w.PatchIDs), "groups": len(w.GroupIDs)})
	if svc != nil && w.ChangeID != nil && ch.StatusPurpose == tc.PurposeApproved {
		f.move(ctx, ch, tc.PurposeImplementation, tickets.UpdateInput{Note: fmt.Sprintf("Approbations écrites pour %d mise(s) à jour ; installation dans les fenêtres de maintenance, échéance forcée le %s",
			len(w.PatchIDs), time.Now().AddDate(0, 0, deadlineDays).Format("02/01/2006"))})
	}
	if w.Kind == "manual" || deadlineDays == 0 {
		f.forceInstall(ctx, w)
	}
}

// forceInstall installe immédiatement sur les postes encore en retard.
func (f *feature) forceInstall(ctx context.Context, w wave) int {
	rows, err := f.d.DB.Query(ctx, `SELECT coalesce(m.group_id::text,''), pm.machine_id::text, pm.patch_id FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id
		WHERE m.group_id::text = ANY($1) AND pm.patch_id = ANY($2) AND NOT m.revoked`, w.GroupIDs, w.PatchIDs)
	if err != nil {
		return 0
	}
	// Machines regroupées par liste identique de patchs.
	perMachine := map[string][]string{}
	for rows.Next() {
		var g, m, p string
		if rows.Scan(&g, &m, &p) == nil {
			perMachine[m] = append(perMachine[m], p)
		}
	}
	rows.Close()
	sets := map[string][]string{}
	lists := map[string][]string{}
	for m, ps := range perMachine {
		slices.Sort(ps)
		k := strings.Join(ps, "\x00")
		sets[k] = append(sets[k], m)
		lists[k] = ps
	}
	n := 0
	for k, machines := range sets {
		_, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchInstall,
			Description: fmt.Sprintf("Échéance de la vague « %s » : %d mise(s) à jour", w.RingName, len(lists[k])),
			Payload:     proto.PatchInstallRequest{IDs: lists[k], Reboot: w.Reboot}, Targets: core.Targets{MachineIDs: machines},
			TimeoutSeconds: 4 * 3600, ExpiresIn: 3 * 24 * time.Hour, Source: "updatepolicy:" + w.ID})
		if err == nil {
			n += len(machines)
		}
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE update_waves SET forced_at=now() WHERE id=$1`, w.ID)
	return n
}

// progress : échéances et clôture des vagues.
func (f *feature) progress(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM update_waves WHERE state='approved'`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		w, err := f.loadWave(ctx, id)
		if err != nil {
			continue
		}
		var remaining int
		_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id
			WHERE m.group_id::text = ANY($1) AND pm.patch_id = ANY($2) AND NOT m.revoked`, w.GroupIDs, w.PatchIDs).Scan(&remaining)
		switch {
		case remaining == 0:
			f.finish(ctx, w)
		case w.ForcedAt == nil && w.DeadlineAt != nil && w.DeadlineAt.Before(time.Now()):
			f.forceInstall(ctx, w)
		case w.ForcedAt != nil && time.Since(*w.ForcedAt) > 72*time.Hour:
			f.finish(ctx, w)
		}
	}
}

func (f *feature) finish(ctx context.Context, w wave) {
	tag, err := f.d.DB.Exec(ctx, `UPDATE update_waves SET state='done', finished_at=now() WHERE id=$1 AND state='approved'`, w.ID)
	if err != nil || tag.RowsAffected() == 0 {
		return
	}
	var ok, failed, remaining int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='installed'), count(*) FILTER (WHERE status='failed') FROM update_wave_results WHERE wave_id=$1`, w.ID).Scan(&ok, &failed)
	_ = f.d.DB.QueryRow(ctx, `SELECT count(DISTINCT pm.machine_id) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id
		WHERE m.group_id::text = ANY($1) AND pm.patch_id = ANY($2)`, w.GroupIDs, w.PatchIDs).Scan(&remaining)
	result := "success"
	if failed > 0 || remaining > 0 {
		result = "partial"
		if ok == 0 {
			result = "failed"
		}
	}
	review := fmt.Sprintf("Bilan automatique : %d installation(s) réussie(s), %d échec(s), %d poste(s) encore en retard.", ok, failed, remaining)
	_ = f.d.Audit.Record(ctx, "updatepolicy.wave_done", w.RingName, "", map[string]any{"wave": w.ID, "installed": ok, "failed": failed, "remaining": remaining})
	svc := f.tk()
	if svc == nil || w.ChangeID == nil {
		return
	}
	ch, err := svc.Get(ctx, *w.ChangeID)
	if err != nil || !ch.Open() {
		return
	}
	if ch.StatusPurpose == tc.PurposeApproved {
		f.move(ctx, ch, tc.PurposeImplementation, tickets.UpdateInput{})
		if cur, err := svc.Get(ctx, ch.ID); err == nil {
			ch = cur
		}
	}
	// Un changement pré-approuvé se clôt seul ; les autres attendent leur revue.
	to := tc.PurposeReview
	if v := tc.Of(f.d).Current().Type(ch.Type).Variant(ch.ChangeType); v != nil && v.TemplateOnly {
		to = tc.CatClosed
	}
	f.move(ctx, ch, to, tickets.UpdateInput{Review: &review, ReviewResult: &result, Note: "Vague terminée"})
}

// onPatchResult enregistre les résultats d'installation des vagues approuvées
// et ouvre un incident par poste en échec.
func (f *feature) onPatchResult(ctx context.Context, r jobs.Result) {
	if r.Action != proto.PatchInstall || (r.Status != proto.StatusSuccess && r.Status != proto.StatusFailed) {
		return
	}
	ctx = policyCtx(ctx)
	var res proto.PatchInstallResult
	if json.Unmarshal(r.Data, &res) != nil || (len(res.Installed) == 0 && len(res.Failed) == 0) {
		var req proto.PatchInstallRequest
		if r.Status != proto.StatusFailed || json.Unmarshal(r.Payload, &req) != nil {
			return
		}
		res.Failed = req.IDs
	}
	var group string
	_ = f.d.DB.QueryRow(ctx, `SELECT coalesce(group_id::text,'') FROM machines WHERE id::text=$1`, r.MachineID).Scan(&group)
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM update_waves WHERE state IN ('approved','done') AND $1 = ANY(group_ids::text[])
		AND patch_ids && $2 AND coalesce(finished_at, now()) > now() - interval '7 days'`, group, append(append([]string{}, res.Installed...), res.Failed...))
	if err != nil {
		return
	}
	var waves []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			waves = append(waves, id)
		}
	}
	rows.Close()
	for _, id := range waves {
		w, err := f.loadWave(ctx, id)
		if err != nil {
			continue
		}
		var failed []string
		for _, p := range res.Installed {
			if slices.Contains(w.PatchIDs, p) {
				_, _ = f.d.DB.Exec(ctx, `INSERT INTO update_wave_results(wave_id, machine_id, patch_id, status, job_id) VALUES ($1,$2,$3,'installed',$4)
					ON CONFLICT (wave_id, machine_id, patch_id) DO UPDATE SET status='installed', job_id=EXCLUDED.job_id, ts=now()`, w.ID, r.MachineID, p, r.JobID)
			}
		}
		for _, p := range res.Failed {
			if slices.Contains(w.PatchIDs, p) {
				failed = append(failed, p)
				_, _ = f.d.DB.Exec(ctx, `INSERT INTO update_wave_results(wave_id, machine_id, patch_id, status, job_id) VALUES ($1,$2,$3,'failed',$4)
					ON CONFLICT (wave_id, machine_id, patch_id) DO UPDATE SET status='failed', job_id=EXCLUDED.job_id, ts=now()`, w.ID, r.MachineID, p, r.JobID)
			}
		}
		if len(failed) > 0 && f.settings(ctx).IncidentOnFailure {
			f.failureIncident(ctx, w, r.MachineID, r.JobID, failed)
		}
	}
}

func (f *feature) failureIncident(ctx context.Context, w wave, machineID, jobID string, failed []string) {
	svc := f.tk()
	if svc == nil {
		return
	}
	var existing *string
	_ = f.d.DB.QueryRow(ctx, `SELECT incident_id::text FROM update_wave_results WHERE wave_id=$1 AND machine_id::text=$2 AND incident_id IS NOT NULL LIMIT 1`,
		w.ID, machineID).Scan(&existing)
	var host string
	_ = f.d.DB.QueryRow(ctx, `SELECT hostname FROM machines WHERE id::text=$1`, machineID).Scan(&host)
	titles := []string{}
	if rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT title FROM patches_missing WHERE machine_id::text=$1 AND patch_id = ANY($2)`, machineID, failed); err == nil {
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				titles = append(titles, "- "+t)
			}
		}
		rows.Close()
	}
	if len(titles) == 0 {
		for _, p := range failed {
			titles = append(titles, "- "+p)
		}
	}
	body := fmt.Sprintf("Échec d'installation (vague « %s ») :\n%s", w.RingName, strings.Join(titles, "\n"))
	if existing != nil {
		_ = svc.AddComment(ctx, *existing, "internal", body, map[string]any{"job_id": jobID})
		return
	}
	inc, err := svc.Create(ctx, tickets.CreateInput{Type: tc.Of(f.d).Current().Types.Integrations.Failure, Title: "Échec de mise à jour sur " + host, Description: body,
		Impact: 3, Urgency: 2, Category: "Mises à jour", MachineIDs: []string{machineID}, Source: "updatepolicy"})
	if err != nil {
		return
	}
	svc.RecordAction(ctx, inc.ID, "patch", jobID, machineID, "Installation des mises à jour en échec")
	if w.ChangeID != nil {
		_ = svc.Link(ctx, inc.ID, *w.ChangeID, "failure")
		_ = svc.AddComment(ctx, *w.ChangeID, "system", "Échec de déploiement : "+inc.Ref+" ("+host+")", nil)
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE update_wave_results SET incident_id=$3 WHERE wave_id=$1 AND machine_id::text=$2 AND patch_id = ANY($4)`, w.ID, machineID, inc.ID, failed)
}

// ---------- API des vagues ----------

func (f *feature) listWaves(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	where, args := "", []any{}
	if s := r.URL.Query().Get("state"); s != "" {
		args = append(args, s)
		where = ` WHERE w.state=$1`
	}
	rows, err := f.d.DB.Query(ctx, `SELECT w.id::text, w.kind, w.ring_name, cardinality(w.patch_ids), w.state, w.reboot, w.deadline_at, w.forced_at, w.created_at,
		w.approved_at, w.finished_at, w.change_id::text, t.ref, t.status, t.change_type,
		(SELECT count(*) FROM update_wave_results x WHERE x.wave_id=w.id AND x.status='installed'),
		(SELECT count(*) FROM update_wave_results x WHERE x.wave_id=w.id AND x.status='failed'),
		(SELECT count(DISTINCT pm.machine_id) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE m.group_id = ANY(w.group_ids) AND pm.patch_id = ANY(w.patch_ids))
		FROM update_waves w LEFT JOIN tickets t ON t.id=w.change_id`+where+` ORDER BY w.created_at DESC LIMIT 200`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, kind, ring, state, reboot string
		var n, ok, failed, remaining int
		var dl, forced, approved, finished *time.Time
		var created time.Time
		var chID, chRef, chStatus, chType *string
		if err := rows.Scan(&id, &kind, &ring, &n, &state, &reboot, &dl, &forced, &created, &approved, &finished, &chID, &chRef, &chStatus, &chType, &ok, &failed, &remaining); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "kind": kind, "ring_name": ring, "patches": n, "state": state, "reboot": reboot, "deadline_at": dl,
			"forced_at": forced, "created_at": created, "approved_at": approved, "finished_at": finished, "change_id": chID, "change_ref": chRef,
			"change_status": chStatus, "change_type": chType, "installed": ok, "failed": failed, "remaining": remaining})
	}
	core.OK(w, out)
}

func (f *feature) getWave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	wv, err := f.loadWave(ctx, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	patches := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT p.id, coalesce((SELECT max(title) FROM patches_missing WHERE patch_id=p.id), p.id),
		coalesce((SELECT max(category) FROM patches_missing WHERE patch_id=p.id), ''),
		(SELECT count(DISTINCT pm.machine_id) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE pm.patch_id=p.id AND m.group_id::text = ANY($2)),
		(SELECT count(*) FROM update_wave_results x WHERE x.wave_id::text=$3 AND x.patch_id=p.id AND x.status='installed'),
		(SELECT count(*) FROM update_wave_results x WHERE x.wave_id::text=$3 AND x.patch_id=p.id AND x.status='failed')
		FROM unnest($1::text[]) AS p(id) ORDER BY 2`, wv.PatchIDs, wv.GroupIDs, wv.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var id, title, cat string
		var missing, ok, failed int
		if rows.Scan(&id, &title, &cat, &missing, &ok, &failed) == nil {
			patches = append(patches, map[string]any{"id": id, "title": title, "category": cat, "missing": missing, "installed": ok, "failed": failed})
		}
	}
	rows.Close()
	results := []map[string]any{}
	rows, err = f.d.DB.Query(ctx, `SELECT x.machine_id::text, m.hostname, x.patch_id, x.status, x.job_id::text, x.incident_id::text, t.ref, x.ts
		FROM update_wave_results x JOIN machines m ON m.id=x.machine_id LEFT JOIN tickets t ON t.id=x.incident_id WHERE x.wave_id::text=$1 ORDER BY x.status, m.hostname`, wv.ID)
	if err == nil {
		for rows.Next() {
			var mid, host, pid, status string
			var job, inc, ref *string
			var ts time.Time
			if rows.Scan(&mid, &host, &pid, &status, &job, &inc, &ref, &ts) == nil {
				results = append(results, map[string]any{"machine_id": mid, "hostname": host, "patch_id": pid, "status": status, "job_id": job,
					"incident_id": inc, "incident_ref": ref, "ts": ts})
			}
		}
		rows.Close()
	}
	core.OK(w, map[string]any{"wave": map[string]any{"id": wv.ID, "kind": wv.Kind, "ring_name": wv.RingName, "state": wv.State, "reboot": wv.Reboot,
		"deadline_at": wv.DeadlineAt, "forced_at": wv.ForcedAt, "approved_at": wv.ApprovedAt, "change_id": wv.ChangeID, "group_ids": wv.GroupIDs},
		"patches": patches, "results": results})
}

// manualWave : déploiement hors politique, porté par un changement normal ou urgent.
func (f *feature) manualWave(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PatchIDs      []string `json:"patch_ids"`
		GroupIDs      []string `json:"group_ids"`
		Reboot        string   `json:"reboot"`
		Emergency     bool     `json:"emergency"`
		Title         string   `json:"title"`
		Justification string   `json:"justification"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	if len(in.PatchIDs) == 0 || len(in.GroupIDs) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Choisissez des mises à jour et des groupes"))
		return
	}
	for _, g := range in.GroupIDs {
		if !p.CanGroup(g) {
			core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
			return
		}
	}
	if strings.TrimSpace(in.Justification) == "" {
		core.Fail(w, r, core.ErrBadRequest("Justifiez ce déploiement hors politique"))
		return
	}
	if in.Reboot != "never" && in.Reboot != "always" {
		in.Reboot = "if_required"
	}
	id, err := f.createWave(ctx, "manual", nil, in.GroupIDs, in.PatchIDs, in.Reboot, in.Emergency, strings.TrimSpace(in.Title), strings.TrimSpace(in.Justification))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) cancelWave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	wv, err := f.loadWave(ctx, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if wv.State != "awaiting_change" && wv.State != "approved" {
		core.Fail(w, r, core.ErrConflict("Cette vague est terminée"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE update_waves SET state='cancelled', finished_at=now() WHERE id=$1`, wv.ID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if svc := f.tk(); svc != nil && wv.ChangeID != nil {
		if ch, err := svc.Get(ctx, *wv.ChangeID); err == nil && ch.Open() {
			f.move(ctx, ch, tc.PurposeCancelled, tickets.UpdateInput{Note: "Vague annulée par " + core.ActorFrom(ctx).Username})
		}
	}
	_ = f.d.Audit.Record(ctx, "updatepolicy.wave_cancel", wv.RingName, "", map[string]any{"wave": wv.ID})
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) forceWave(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	wv, err := f.loadWave(ctx, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if wv.State != "approved" {
		core.Fail(w, r, core.ErrConflict("Seule une vague approuvée s'installe"))
		return
	}
	p := rbac.From(ctx)
	for _, g := range wv.GroupIDs {
		if !p.CanGroup(g) {
			core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
			return
		}
	}
	n := f.forceInstall(ctx, wv)
	_ = f.d.Audit.Record(ctx, "updatepolicy.wave_force", wv.RingName, "", map[string]any{"wave": wv.ID, "machines": n})
	core.OK(w, map[string]any{"machines": n})
}

// overview : conformité par anneau.
func (f *feature) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rings, err := f.rings(ctx, false)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	type ringStat struct {
		Ring
		UpToDate int     `json:"up_to_date"`
		Missing  int     `json:"missing"`
		Waiting  int     `json:"waves_waiting"`
		Active   int     `json:"waves_active"`
		Rate     *int    `json:"success_pct"`
		LastWave *string `json:"last_wave_at"`
	}
	out := []ringStat{}
	for _, x := range rings {
		s := ringStat{Ring: x}
		_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM patches_missing pm WHERE pm.machine_id=m.id AND pm.category = ANY($2))),
			(SELECT count(*) FROM patches_missing pm JOIN machines mm ON mm.id=pm.machine_id WHERE mm.group_id::text = ANY($1) AND pm.category = ANY($2) AND NOT mm.revoked)
			FROM machines m WHERE m.group_id::text = ANY($1) AND NOT m.revoked`, x.GroupIDs, x.AutoCategories).Scan(&s.UpToDate, &s.Missing)
		var ok, failed int
		_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE w.state='awaiting_change'), count(*) FILTER (WHERE w.state='approved'),
			to_char(max(w.created_at), 'YYYY-MM-DD"T"HH24:MI:SSOF'),
			(SELECT count(*) FROM update_wave_results r JOIN update_waves w2 ON w2.id=r.wave_id WHERE w2.ring_id::text=$1 AND r.status='installed'),
			(SELECT count(*) FROM update_wave_results r JOIN update_waves w2 ON w2.id=r.wave_id WHERE w2.ring_id::text=$1 AND r.status='failed')
			FROM update_waves w WHERE w.ring_id::text=$1`, x.ID).Scan(&s.Waiting, &s.Active, &s.LastWave, &ok, &failed)
		if ok+failed > 0 {
			pct := ok * 100 / (ok + failed)
			s.Rate = &pct
		}
		out = append(out, s)
	}
	var thirdParty, fwOutdated, unassigned int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(DISTINCT patch_id) FROM patches_missing WHERE category='thirdparty'`).Scan(&thirdParty)
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM machines m WHERE NOT m.revoked AND NOT EXISTS (SELECT 1 FROM update_rings r WHERE m.group_id = ANY(r.group_ids) AND r.enabled)`).Scan(&unassigned)
	fw, _ := f.firmwareRows(ctx)
	for _, x := range fw {
		if x.State == "outdated" {
			fwOutdated++
		}
	}
	core.OK(w, map[string]any{"rings": out, "thirdparty_pending": thirdParty, "firmware_outdated": fwOutdated, "machines_without_ring": unassigned,
		"enabled": f.settings(ctx).Enabled})
}
