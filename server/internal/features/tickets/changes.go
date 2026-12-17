package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// ---------- Réglages du CAB ----------

// CABSettings : composition et règles de décision du CAB.
type CABSettings struct {
	ApproverIDs     []string `json:"approver_ids"`     // vide = comptes ayant changes.approve
	Quorum          int      `json:"quorum"`           // accords nécessaires (changement normal)
	EmergencyQuorum int      `json:"emergency_quorum"` // accords nécessaires (urgence)
	Veto            bool     `json:"veto"`             // un refus suffit à rejeter
}

func (f *feature) cabSettings(ctx context.Context) CABSettings {
	s := CABSettings{Quorum: 1, EmergencyQuorum: 1, Veto: true}
	_, _ = core.GetSetting(ctx, f.d.DB, "cab", &s)
	s.ApproverIDs = core.NonNil(s.ApproverIDs)
	if s.Quorum < 1 {
		s.Quorum = 1
	}
	if s.EmergencyQuorum < 1 {
		s.EmergencyQuorum = 1
	}
	return s
}

func (f *feature) getCABSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.cabSettings(r.Context()))
}

func (f *feature) putCABSettings(w http.ResponseWriter, r *http.Request) {
	var in CABSettings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Quorum < 1 || in.EmergencyQuorum < 1 || in.Quorum > 20 || in.EmergencyQuorum > 20 {
		core.Fail(w, r, core.ErrBadRequest("Le quorum va de 1 à 20"))
		return
	}
	in.ApproverIDs = core.NonNil(in.ApproverIDs)
	if err := core.SetSetting(r.Context(), f.d.DB, "cab", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "change.cab_settings", "CAB", "", in)
	core.OK(w, in)
}

// cabApprovers : membres du CAB actifs.
func (f *feature) cabApprovers(ctx context.Context) []string {
	s := f.cabSettings(ctx)
	out := []string{}
	q := `SELECT u.id::text FROM users u JOIN roles r ON r.name=u.role WHERE NOT u.disabled
		AND ('changes.approve' = ANY(r.permissions) OR '*' = ANY(r.permissions))`
	args := []any{}
	if len(s.ApproverIDs) > 0 {
		q = `SELECT id::text FROM users WHERE NOT disabled AND id::text = ANY($1)`
		args = append(args, s.ApproverIDs)
	}
	rows, err := f.d.DB.Query(ctx, q+` ORDER BY 1`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// ---------- Modèles ----------

// Template : modèle de changement standard.
type Template struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	ImplPlan        string `json:"impl_plan"`
	BackoutPlan     string `json:"backout_plan"`
	TestPlan        string `json:"test_plan"`
	Risk            string `json:"risk"`
	DurationMinutes int    `json:"duration_minutes"`
	Category        string `json:"category"`
	Enabled         bool   `json:"enabled"`
	Uses            int    `json:"uses"`
}

func (f *feature) templates(ctx context.Context, where string, args ...any) ([]Template, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text, m.name, m.description, m.impl_plan, m.backout_plan, m.test_plan, m.risk, m.duration_minutes,
		m.category, m.enabled, (SELECT count(*) FROM tickets WHERE template_id=m.id) FROM change_templates m `+where+` ORDER BY m.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		var t Template
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &t.ImplPlan, &t.BackoutPlan, &t.TestPlan, &t.Risk, &t.DurationMinutes,
			&t.Category, &t.Enabled, &t.Uses); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TemplateByName : modèle par nom (politique de mise à jour).
func (s *Service) TemplateByName(ctx context.Context, name string) (Template, error) {
	l, err := s.f.templates(ctx, `WHERE m.name=$1`, name)
	if err != nil {
		return Template{}, err
	}
	if len(l) == 0 {
		return Template{}, core.ErrNotFound("Modèle de changement introuvable : " + name)
	}
	return l[0], nil
}

func (f *feature) listTemplates(w http.ResponseWriter, r *http.Request) {
	l, err := f.templates(r.Context(), "")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, l)
}

func (f *feature) saveTemplate(w http.ResponseWriter, r *http.Request) {
	var in Template
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || strings.TrimSpace(in.ImplPlan) == "" || strings.TrimSpace(in.BackoutPlan) == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom, plan de mise en œuvre et plan de retour arrière sont obligatoires"))
		return
	}
	if !slices.Contains([]string{"low", "medium", "high"}, in.Risk) {
		in.Risk = "low"
	}
	if in.DurationMinutes < 5 {
		in.DurationMinutes = 60
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO change_templates(name, description, impl_plan, backout_plan, test_plan, risk, duration_minutes, category, enabled)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`, in.Name, in.Description, in.ImplPlan, in.BackoutPlan, in.TestPlan, in.Risk,
			in.DurationMinutes, in.Category, in.Enabled).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE change_templates SET name=$2, description=$3, impl_plan=$4, backout_plan=$5, test_plan=$6, risk=$7,
			duration_minutes=$8, category=$9, enabled=$10 WHERE id::text=$1`, id, in.Name, in.Description, in.ImplPlan, in.BackoutPlan, in.TestPlan,
			in.Risk, in.DurationMinutes, in.Category, in.Enabled)
	}
	if core.IsUniqueViolation(err) {
		core.Fail(w, r, core.ErrConflict("Un modèle porte déjà ce nom"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "change.template_save", in.Name, "", map[string]any{"id": id})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var name string
	_ = f.d.DB.QueryRow(ctx, `SELECT name FROM change_templates WHERE id::text=$1`, id).Scan(&name)
	if name == "Patchs mensuels" {
		core.Fail(w, r, core.ErrConflict("Ce modèle est utilisé par la politique de mise à jour : désactivez-le plutôt"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM change_templates WHERE id::text=$1`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "change.template_delete", name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// TemplateInput : changement créé depuis un modèle.
type TemplateInput struct {
	TemplateID   string     `json:"template_id"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	PlannedStart *time.Time `json:"planned_start"`
	CIIDs        []string   `json:"ci_ids"`
	MachineIDs   []string   `json:"machine_ids"`
	// Normal : changement à soumettre au CAB plutôt que standard pré-approuvé.
	Normal bool   `json:"normal"`
	Source string `json:"-"`
}

// FromTemplate crée un changement standard (pré-approuvé) ou normal (brouillon).
func (s *Service) FromTemplate(ctx context.Context, in TemplateInput) (Ticket, error) {
	f := s.f
	l, err := f.templates(ctx, `WHERE m.id::text=$1`, in.TemplateID)
	if err != nil {
		return Ticket{}, err
	}
	if len(l) == 0 || !l[0].Enabled {
		return Ticket{}, core.ErrNotFound("Modèle de changement introuvable ou désactivé")
	}
	tp := l[0]
	if in.PlannedStart == nil {
		return Ticket{}, core.ErrBadRequest("Indiquez le début prévu")
	}
	end := in.PlannedStart.Add(time.Duration(tp.DurationMinutes) * time.Minute)
	ctype, status := "standard", "approved"
	if in.Normal {
		ctype, status = "normal", "draft"
	} else if fr := f.freezesOverlapping(ctx, in.PlannedStart, &end); len(fr) > 0 {
		return Ticket{}, core.ErrConflict(fmt.Sprintf("La fenêtre tombe dans la période de gel « %v »", fr[0]["name"]))
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = tp.Name
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		desc = tp.Description
	}
	src := in.Source
	if src == "" {
		src = "console"
	}
	ci := CreateInput{Type: "change", Title: title, Description: desc, Category: tp.Category, ChangeType: ctype, ImplPlan: tp.ImplPlan,
		BackoutPlan: tp.BackoutPlan, TestPlan: tp.TestPlan, Risk: tp.Risk, PlannedStart: in.PlannedStart, PlannedEnd: &end,
		CIIDs: in.CIIDs, MachineIDs: in.MachineIDs, TemplateID: tp.ID, Status: status, Source: src}
	if ctype == "standard" {
		ci.ApprovalState = "approved"
	}
	t, err := s.Create(ctx, ci)
	if err != nil {
		return t, err
	}
	if ctype == "standard" {
		_ = addComment(ctx, f.d.DB, t.ID, "system", "Changement standard pré-approuvé (modèle « "+tp.Name+" »)", "", nil)
		f.storeImpact(ctx, t.ID)
		s.fireChange(ctx, t.ID, "approved")
	}
	return t, nil
}

func (f *feature) fromTemplate(w http.ResponseWriter, r *http.Request) {
	var in TemplateInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	if err := rbac.CheckMachines(ctx, f.d.DB, p, in.MachineIDs); err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, id := range in.CIIDs {
		if _, err := cmdb.LoadCI(ctx, f.d, p, id); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	t, err := f.svc.FromTemplate(ctx, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, t)
}

// ---------- Gel ----------

func (f *feature) freezes(ctx context.Context, where string, args ...any) []map[string]any {
	out := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, name, starts_at, ends_at, reason, created_by FROM change_freezes `+where+` ORDER BY starts_at`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, reason, by string
		var a, b time.Time
		if rows.Scan(&id, &name, &a, &b, &reason, &by) == nil {
			out = append(out, map[string]any{"id": id, "name": name, "starts_at": a, "ends_at": b, "reason": reason, "created_by": by})
		}
	}
	return out
}

// freezesOverlapping : périodes de gel qui recouvrent la fenêtre.
func (f *feature) freezesOverlapping(ctx context.Context, start, end *time.Time) []map[string]any {
	if start == nil {
		return []map[string]any{}
	}
	e := *start
	if end != nil {
		e = *end
	}
	return f.freezes(ctx, `WHERE starts_at < $2 AND ends_at > $1`, *start, e)
}

func (f *feature) listFreezes(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("all") == "1" {
		core.OK(w, f.freezes(r.Context(), ""))
		return
	}
	core.OK(w, f.freezes(r.Context(), `WHERE ends_at > now() - interval '30 days'`))
}

func (f *feature) saveFreeze(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string    `json:"name"`
		StartsAt time.Time `json:"starts_at"`
		EndsAt   time.Time `json:"ends_at"`
		Reason   string    `json:"reason"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || in.StartsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		core.Fail(w, r, core.ErrBadRequest("Nom et période valide obligatoires"))
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO change_freezes(name, starts_at, ends_at, reason, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			in.Name, in.StartsAt, in.EndsAt, in.Reason, core.ActorFrom(ctx).Username).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE change_freezes SET name=$2, starts_at=$3, ends_at=$4, reason=$5 WHERE id::text=$1`, id, in.Name, in.StartsAt, in.EndsAt, in.Reason)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "change.freeze_save", in.Name, "", map[string]any{"from": in.StartsAt, "to": in.EndsAt})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteFreeze(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM change_freezes WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "change.freeze_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Calendrier et conflits ----------

func (f *feature) calendar(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from, err1 := time.Parse(time.RFC3339, r.URL.Query().Get("from"))
	to, err2 := time.Parse(time.RFC3339, r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil {
		now := time.Now()
		from = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
		to = from.AddDate(0, 1, 0)
	}
	if to.Sub(from) > 400*24*time.Hour {
		core.Fail(w, r, core.ErrBadRequest("Période trop longue"))
		return
	}
	p := rbac.From(ctx)
	args := []any{from, to}
	q := `SELECT ` + tCols + tFrom + ` WHERE t.type='change' AND t.planned_start IS NOT NULL AND t.planned_start < $2
		AND coalesce(t.planned_end, t.planned_start) > $1 AND t.status NOT IN ('cancelled') AND ` + scopeSQL(p, &args) + ` ORDER BY t.planned_start`
	rows, err := f.d.DB.Query(ctx, q, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	warn := f.settings(ctx).WarnPct
	changes := []Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows, warn)
		if err != nil {
			rows.Close()
			core.Fail(w, r, err)
			return
		}
		changes = append(changes, t)
	}
	rows.Close()
	core.OK(w, map[string]any{"changes": changes, "freezes": f.freezes(ctx, `WHERE starts_at < $2 AND ends_at > $1`, from, to)})
}

// changeConflicts : autres changements ouverts sur une fenêtre qui se recouvre
// et touchant au moins un CI commun.
func (f *feature) changeConflicts(ctx context.Context, t Ticket) []map[string]any {
	out := []map[string]any{}
	if t.PlannedStart == nil || t.PlannedEnd == nil || !IsOpen(t.Status) {
		return out
	}
	rows, err := f.d.DB.Query(ctx, `SELECT o.id::text, o.ref, o.title, o.status, o.planned_start, o.planned_end, array_agg(DISTINCT c.name ORDER BY c.name)
		FROM tickets o JOIN ticket_cis oc ON oc.ticket_id=o.id JOIN ticket_cis mc ON mc.ci_id=oc.ci_id AND mc.ticket_id=$1 JOIN cis c ON c.id=oc.ci_id
		WHERE o.type='change' AND o.id<>$1 AND o.status NOT IN ('closed','cancelled','rejected') AND o.planned_start < $3 AND o.planned_end > $2
		GROUP BY o.id ORDER BY o.planned_start`, t.ID, *t.PlannedStart, *t.PlannedEnd)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, ref, title, status string
		var a, b *time.Time
		var cis []string
		if rows.Scan(&id, &ref, &title, &status, &a, &b, &cis) == nil {
			out = append(out, map[string]any{"id": id, "ref": ref, "title": title, "status": status, "planned_start": a, "planned_end": b, "cis": cis})
		}
	}
	return out
}

func (f *feature) conflicts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"conflicts": f.changeConflicts(ctx, t), "freezes": f.freezesOverlapping(ctx, t.PlannedStart, t.PlannedEnd)})
}

// ---------- Analyse d'impact ----------

func (f *feature) storeImpact(ctx context.Context, ticketID string) (cmdb.Impact, error) {
	svc, ok := f.d.Service("cmdb").(*cmdb.Service)
	if !ok {
		return cmdb.Impact{}, core.ErrUnavailable("CMDB indisponible")
	}
	ids := []string{}
	rows, err := f.d.DB.Query(ctx, `SELECT ci_id::text FROM ticket_cis WHERE ticket_id=$1`, ticketID)
	if err != nil {
		return cmdb.Impact{}, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	imp, err := svc.Impact(ctx, ids)
	if err != nil {
		return imp, err
	}
	raw, _ := json.Marshal(map[string]any{"computed_at": time.Now(), "impact": imp})
	_, err = f.d.DB.Exec(ctx, `UPDATE tickets SET impact_analysis=$2 WHERE id=$1`, ticketID, raw)
	return imp, err
}

func (f *feature) refreshImpact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	imp, err := f.storeImpact(ctx, t.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, imp)
}

// ---------- Soumission et décision ----------

// Submit envoie un changement normal ou urgent au CAB.
func (s *Service) Submit(ctx context.Context, t Ticket) error {
	f := s.f
	if t.Type != "change" {
		return core.ErrBadRequest("Seul un changement se soumet au CAB")
	}
	if t.ChangeType == "standard" {
		return core.ErrBadRequest("Un changement standard est pré-approuvé")
	}
	if t.Status != "draft" && t.Status != "rejected" {
		return core.ErrConflict("Ce changement a déjà été soumis")
	}
	var missing []string
	if strings.TrimSpace(t.ImplPlan) == "" {
		missing = append(missing, "plan de mise en œuvre")
	}
	if strings.TrimSpace(t.BackoutPlan) == "" {
		missing = append(missing, "plan de retour arrière")
	}
	if t.PlannedStart == nil || t.PlannedEnd == nil {
		missing = append(missing, "fenêtre prévue")
	}
	if t.CICount == 0 {
		missing = append(missing, "au moins un CI concerné")
	}
	if len(missing) > 0 {
		return core.ErrBadRequest("À compléter avant soumission : " + strings.Join(missing, ", "))
	}
	if fr := f.freezesOverlapping(ctx, t.PlannedStart, t.PlannedEnd); len(fr) > 0 && t.ChangeType != "emergency" && !t.FreezeOverride {
		return core.ErrConflict(fmt.Sprintf("La fenêtre tombe dans la période de gel « %v » : déplacez-la, passez en urgence ou cochez la dérogation", fr[0]["name"]))
	}
	approvers := f.cabApprovers(ctx)
	if len(approvers) == 0 {
		return core.ErrUnavailable("Aucun membre du CAB : attribuez la permission changes.approve")
	}
	if _, err := f.storeImpact(ctx, t.ID); err != nil {
		return err
	}
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM ticket_approvals WHERE ticket_id=$1 AND kind='cab'`, t.ID); err != nil {
		return err
	}
	for _, u := range approvers {
		if _, err := f.d.DB.Exec(ctx, `INSERT INTO ticket_approvals(ticket_id, approver_id, kind) VALUES ($1,$2,'cab')`, t.ID, u); err != nil {
			return err
		}
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE tickets SET status='assessment', approval_state='pending', updated_at=now() WHERE id=$1`, t.ID); err != nil {
		return err
	}
	cab := f.cabSettings(ctx)
	quorum := cab.Quorum
	if t.ChangeType == "emergency" {
		quorum = cab.EmergencyQuorum
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", fmt.Sprintf("Soumis au CAB (%d membre(s), %d accord(s) nécessaire(s))", len(approvers), min(quorum, len(approvers))), "", nil)
	_ = f.d.Audit.Record(ctx, "change.submit", t.Ref+" "+t.Title, firstMachine(ctx, f, t.ID), map[string]any{"type": t.ChangeType, "approvers": len(approvers)})
	what := "Changement"
	if t.ChangeType == "emergency" {
		what = "Changement urgent"
	}
	go f.notifyApprovers(context.WithoutCancel(ctx), t.ID, approvers, what)
	s.fireChange(ctx, t.ID, "assessment")
	return nil
}

func (f *feature) submitChange(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.svc.Submit(ctx, t); err != nil {
		core.Fail(w, r, err)
		return
	}
	nt, _ := f.load(ctx, nil, t.ID)
	core.OK(w, nt)
}

func (f *feature) decideChange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	t, err := f.load(ctx, p, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if t.Type != "change" || t.Status != "assessment" {
		core.Fail(w, r, core.ErrConflict("Ce changement n'attend pas de décision du CAB"))
		return
	}
	if in.Decision != "approved" && in.Decision != "rejected" {
		core.Fail(w, r, core.ErrBadRequest("Décision invalide"))
		return
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if in.Decision == "rejected" && in.Comment == "" {
		core.Fail(w, r, core.ErrBadRequest("Motivez le refus"))
		return
	}
	tag, err := f.d.DB.Exec(ctx, `UPDATE ticket_approvals SET decision=$3, comment=$4, decided_at=now() WHERE ticket_id=$1 AND approver_id::text=$2
		AND kind='cab' AND decision='pending'`, t.ID, p.UserID, in.Decision, in.Comment)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrForbidden("Vous n'êtes pas membre du CAB pour ce changement ou avez déjà voté"))
		return
	}
	label := map[string]string{"approved": "Accord", "rejected": "Refus"}[in.Decision]
	note := label + " de " + p.Username
	if in.Comment != "" {
		note += " : " + in.Comment
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", note, "", nil)
	_ = f.d.Audit.Record(ctx, "change.vote", t.Ref, firstMachine(ctx, f, t.ID), map[string]any{"decision": in.Decision, "comment": in.Comment})

	var yes, no, pending int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE decision='approved'), count(*) FILTER (WHERE decision='rejected'),
		count(*) FILTER (WHERE decision='pending') FROM ticket_approvals WHERE ticket_id=$1 AND kind='cab'`, t.ID).Scan(&yes, &no, &pending)
	cab := f.cabSettings(ctx)
	quorum := cab.Quorum
	if t.ChangeType == "emergency" {
		quorum = cab.EmergencyQuorum
	}
	quorum = min(quorum, yes+no+pending)
	outcome := ""
	switch {
	case no > 0 && cab.Veto:
		outcome = "rejected"
	case yes >= quorum:
		outcome = "approved"
	case pending == 0 || yes+pending < quorum:
		outcome = "rejected"
	}
	if outcome != "" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE ticket_approvals SET decision='skipped' WHERE ticket_id=$1 AND kind='cab' AND decision='pending'`, t.ID)
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET status=$2, approval_state=$2, updated_at=now() WHERE id=$1`, t.ID, outcome)
		msg := map[string]string{"approved": "Changement approuvé par le CAB", "rejected": "Changement refusé par le CAB"}[outcome]
		_ = addComment(ctx, f.d.DB, t.ID, "system", fmt.Sprintf("%s (%d accord(s), %d refus)", msg, yes, no), "", nil)
		_ = f.d.Audit.Record(ctx, "change.decision", t.Ref+" "+t.Title, firstMachine(ctx, f, t.ID), map[string]any{"outcome": outcome, "yes": yes, "no": no})
		if t.AssigneeID != nil {
			go f.mail(context.WithoutCancel(ctx), f.userEmails(ctx, *t.AssigneeID), fmt.Sprintf("[%s] %s", t.Ref, msg), msg+" : "+t.Title, f.consoleURL(t.ID))
		}
		f.svc.fireChange(ctx, t.ID, outcome)
	}
	nt, _ := f.load(ctx, nil, t.ID)
	core.OK(w, map[string]any{"ticket": nt, "outcome": outcome})
}

// changeFromIncident : changement correctif lié à un incident.
func (f *feature) changeFromIncident(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChangeType string `json:"change_type"`
	}
	_ = core.Decode(r, &in)
	ctx := r.Context()
	inc, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if inc.Type != "incident" {
		core.Fail(w, r, core.ErrBadRequest("Un changement correctif part d'un incident"))
		return
	}
	if in.ChangeType != "emergency" {
		in.ChangeType = "normal"
	}
	ciIDs := []string{}
	for _, c := range f.ticketCIs(ctx, inc.ID) {
		ciIDs = append(ciIDs, c.ID)
	}
	ch, err := f.svc.Create(ctx, CreateInput{Type: "change", ChangeType: in.ChangeType, Title: "Correctif : " + inc.Title,
		Description: "Changement correctif pour " + inc.Ref + ".\n\n" + inc.Description, Category: inc.Category, CIIDs: ciIDs,
		Justification: "Résolution de l'incident " + inc.Ref, Source: "console", Impact: inc.Impact, Urgency: inc.Urgency})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.svc.Link(ctx, inc.ID, ch.ID, "fix"); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addComment(ctx, f.d.DB, inc.ID, "system", "Changement correctif créé : "+ch.Ref, "", nil)
	core.OK(w, ch)
}

// ---------- SLA (administration) ----------

func (f *feature) getSLA(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	targets := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT type, priority, respond_minutes, resolve_minutes, calendar_id::text FROM sla_targets ORDER BY type, priority`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var typ string
		var p, r1, r2 int
		var cal *string
		if rows.Scan(&typ, &p, &r1, &r2, &cal) == nil {
			targets = append(targets, map[string]any{"type": typ, "priority": p, "respond_minutes": r1, "resolve_minutes": r2, "calendar_id": cal})
		}
	}
	rows.Close()
	cals := []map[string]any{}
	rows, err = f.d.DB.Query(ctx, `SELECT id::text, name, timezone, hours, belgian_holidays, extra_holidays::text[] FROM sla_calendars ORDER BY name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var id, name, tz string
		var hours json.RawMessage
		var bel bool
		var extra []string
		if rows.Scan(&id, &name, &tz, &hours, &bel, &extra) == nil {
			cals = append(cals, map[string]any{"id": id, "name": name, "timezone": tz, "hours": hours, "belgian_holidays": bel, "extra_holidays": core.NonNil(extra)})
		}
	}
	rows.Close()
	y := time.Now().Year()
	hol := []map[string]string{}
	for _, yy := range []int{y, y + 1} {
		for d, n := range BelgianHolidays(yy) {
			hol = append(hol, map[string]string{"date": d, "name": n})
		}
	}
	slices.SortFunc(hol, func(a, b map[string]string) int { return strings.Compare(a["date"], b["date"]) })
	core.OK(w, map[string]any{"targets": targets, "calendars": cals, "holidays": hol})
}

func (f *feature) putSLA(w http.ResponseWriter, r *http.Request) {
	var in []struct {
		Type           string  `json:"type"`
		Priority       int     `json:"priority"`
		RespondMinutes int     `json:"respond_minutes"`
		ResolveMinutes int     `json:"resolve_minutes"`
		CalendarID     *string `json:"calendar_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	for _, t := range in {
		if (t.Type != "incident" && t.Type != "request") || t.Priority < 1 || t.Priority > 4 || t.RespondMinutes < 1 || t.ResolveMinutes < t.RespondMinutes {
			core.Fail(w, r, core.ErrBadRequest(fmt.Sprintf("Objectif invalide (%s P%d) : la résolution doit être au moins égale à la prise en charge", t.Type, t.Priority)))
			return
		}
	}
	for _, t := range in {
		if _, err := f.d.DB.Exec(ctx, `INSERT INTO sla_targets(type, priority, respond_minutes, resolve_minutes, calendar_id) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (type, priority) DO UPDATE SET respond_minutes=EXCLUDED.respond_minutes, resolve_minutes=EXCLUDED.resolve_minutes, calendar_id=EXCLUDED.calendar_id`,
			t.Type, t.Priority, t.RespondMinutes, t.ResolveMinutes, nullStr(ptr(t.CalendarID))); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(ctx, "ticket.sla_save", "SLA", "", in)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) saveCalendar(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name            string          `json:"name"`
		Timezone        string          `json:"timezone"`
		Hours           json.RawMessage `json:"hours"`
		BelgianHolidays bool            `json:"belgian_holidays"`
		ExtraHolidays   []string        `json:"extra_holidays"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Timezone == "" {
		in.Timezone = "Europe/Brussels"
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil {
		core.Fail(w, r, core.ErrBadRequest("Fuseau horaire inconnu"))
		return
	}
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	hours, err := ParseHours(in.Hours)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Horaires invalides : "+err.Error()))
		return
	}
	if len(hours) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Indiquez au moins une plage horaire"))
		return
	}
	extra := []string{}
	for _, d := range in.ExtraHolidays {
		if _, err := time.Parse("2006-01-02", d); err != nil {
			core.Fail(w, r, core.ErrBadRequest("Date de fermeture invalide : "+d))
			return
		}
		extra = append(extra, d)
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO sla_calendars(name, timezone, hours, belgian_holidays, extra_holidays) VALUES ($1,$2,$3,$4,$5::text[]::date[]) RETURNING id::text`,
			in.Name, in.Timezone, []byte(in.Hours), in.BelgianHolidays, extra).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE sla_calendars SET name=$2, timezone=$3, hours=$4, belgian_holidays=$5, extra_holidays=$6::text[]::date[] WHERE id::text=$1`,
			id, in.Name, in.Timezone, []byte(in.Hours), in.BelgianHolidays, extra)
	}
	if core.IsUniqueViolation(err) {
		core.Fail(w, r, core.ErrConflict("Un calendrier porte déjà ce nom"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "ticket.calendar_save", in.Name, "", nil)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteCalendar(w http.ResponseWriter, r *http.Request) {
	var used int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*) FROM sla_targets WHERE calendar_id::text=$1`, chi.URLParam(r, "id")).Scan(&used)
	if used > 0 {
		core.Fail(w, r, core.ErrConflict("Calendrier utilisé par des objectifs SLA"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM sla_calendars WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "ticket.calendar_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}
