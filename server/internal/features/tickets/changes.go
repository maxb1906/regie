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
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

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
	args := []any{from, to, f.cfg().PlannedTypes()}
	changes, err := f.query(ctx, ` WHERE t.type=ANY($3::text[]) AND t.planned_start IS NOT NULL AND t.planned_start < $2
		AND coalesce(t.planned_end, t.planned_start) > $1 AND t.status_purpose<>'cancelled' AND `+scopeSQL(p, &args)+` ORDER BY t.planned_start`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"changes": changes, "freezes": f.freezes(ctx, `WHERE starts_at < $2 AND ends_at > $1`, from, to)})
}

// changeConflicts : autres changements ouverts sur une fenêtre qui se recouvre
// et touchant au moins un CI commun.
func (f *feature) changeConflicts(ctx context.Context, t Ticket) []map[string]any {
	out := []map[string]any{}
	if t.PlannedStart == nil || t.PlannedEnd == nil || !t.Open() {
		return out
	}
	rows, err := f.d.DB.Query(ctx, `SELECT o.id::text, o.ref, o.title, o.status, o.planned_start, o.planned_end, array_agg(DISTINCT c.name ORDER BY c.name)
		FROM tickets o JOIN ticket_cis oc ON oc.ticket_id=o.id JOIN ticket_cis mc ON mc.ci_id=oc.ci_id AND mc.ticket_id=$1 JOIN cis c ON c.id=oc.ci_id
		WHERE o.type=ANY($4::text[]) AND o.id<>$1 AND o.status_category<>'closed' AND o.planned_start < $3 AND o.planned_end > $2
		GROUP BY o.id ORDER BY o.planned_start`, t.ID, *t.PlannedStart, *t.PlannedEnd, f.cfg().PlannedTypes())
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

// ---------- Soumission ----------

// Submit envoie un changement à son étape d'approbation (CAB). Le workflow porte
// les champs obligatoires et la règle des périodes de gel.
func (s *Service) Submit(ctx context.Context, t Ticket) error {
	f := s.f
	st := f.workflow(ctx, &t).ApprovalStatus()
	if st == nil {
		return core.ErrBadRequest("Le workflow de ce ticket ne prévoit pas d'approbation")
	}
	if t.Status == st.Key || t.ApprovalState == "pending" || t.StatusPurpose == tc.PurposeApproved {
		return core.ErrConflict("Ce changement a déjà été soumis")
	}
	return s.Update(ctx, t, UpdateInput{Status: &st.Key})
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

// templateType : type et variante d'un changement créé depuis un modèle.
func (f *feature) templateType(normal bool) (typ *tc.TicketType, variant string, approved bool, err error) {
	c := f.cfg()
	typ = c.Type(c.Types.Integrations.Wave)
	if typ == nil || !typ.Active || !typ.Planned {
		return nil, "", false, core.ErrConflict("Aucun type de ticket planifié n'est configuré pour les changements")
	}
	variant = typ.DefaultVariant
	if !normal {
		for _, v := range typ.Variants {
			if v.TemplateOnly {
				return typ, v.Key, true, nil
			}
		}
	}
	return typ, variant, false, nil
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
	typ, variant, approved, err := f.templateType(in.Normal)
	if err != nil {
		return Ticket{}, err
	}
	end := in.PlannedStart.Add(time.Duration(tp.DurationMinutes) * time.Minute)
	ci := CreateInput{Type: typ.Key, ChangeType: variant, Title: firstNonEmpty(in.Title, tp.Name), Description: firstNonEmpty(in.Description, tp.Description),
		Category: tp.Category, ImplPlan: tp.ImplPlan, BackoutPlan: tp.BackoutPlan, TestPlan: tp.TestPlan, Risk: tp.Risk,
		PlannedStart: in.PlannedStart, PlannedEnd: &end, CIIDs: in.CIIDs, MachineIDs: in.MachineIDs, TemplateID: tp.ID,
		Source: firstNonEmpty(in.Source, "console"), Derived: true}
	if approved {
		if fr := f.freezesOverlapping(ctx, in.PlannedStart, &end); len(fr) > 0 {
			return Ticket{}, core.ErrConflict(fmt.Sprintf("La fenêtre tombe dans la période de gel « %v »", fr[0]["name"]))
		}
		ci.ApprovalState = "approved"
	}
	t, err := s.Create(ctx, ci)
	if err != nil || !approved {
		return t, err
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", t.TypeLabel+" "+strings.ToLower(t.VariantLabel)+" pré-approuvé (modèle « "+tp.Name+" »)", "", nil)
	if _, err := f.storeImpact(ctx, t.ID); err != nil {
		f.d.Log.Warn("analyse d'impact", "ticket", t.Ref, "err", err)
	}
	s.fireChange(ctx, t.ID, tc.PurposeApproved)
	return t, nil
}

// changeFromIncident : changement correctif lié à un ticket.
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
	if inc.Planned {
		core.Fail(w, r, core.ErrBadRequest("Un changement correctif part d'un incident ou d'une demande"))
		return
	}
	c := f.cfg()
	typ := c.Type(c.Types.Integrations.Fix)
	if typ == nil {
		core.Fail(w, r, core.ErrConflict("Aucun type de ticket n'est configuré pour les changements correctifs"))
		return
	}
	if v := typ.Variant(in.ChangeType); v == nil || v.TemplateOnly {
		in.ChangeType = typ.DefaultVariant
	}
	ids, err := f.ciIDs(ctx, &inc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ch, err := f.svc.Create(ctx, CreateInput{Type: typ.Key, ChangeType: in.ChangeType, Title: "Correctif : " + inc.Title,
		Description: "Changement correctif pour " + inc.Ref + ".\n\n" + inc.Description, Category: firstNonEmpty(inc.CategoryKey, inc.Category), CIIDs: ids,
		Justification: "Résolution de " + inc.Ref, Source: "console", Impact: inc.Impact, Urgency: inc.Urgency, Derived: true})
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
