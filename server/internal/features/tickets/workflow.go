package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// 1.6 : le cycle de vie suit la configuration (features/ticketconfig). Un ticket
// reste sur la version de workflow qui l'a vu naître ; le reste de Régie ne
// raisonne que sur la catégorie d'état et le rôle technique du statut.

// openSQL : ticket demandant encore une action (alias « t »).
const openSQL = `t.status_category NOT IN ('resolved','closed')`

func (f *feature) cfg() *tc.Config { return f.conf.Current() }

func (f *feature) workflow(ctx context.Context, t *Ticket) *tc.Workflow {
	return f.conf.Workflow(ctx, ptr(t.WorkflowVersionID), t.WorkflowKey)
}

// Open : le ticket demande-t-il encore une action ?
func (t *Ticket) Open() bool { return tc.OpenCategory(t.StatusCategory) }

// decorate complète un ticket avec les libellés de la configuration.
func (f *feature) decorate(ctx context.Context, t *Ticket) {
	c := f.cfg()
	t.StatusLabel, t.StatusPublic = t.Status, t.Status
	if s := f.workflow(ctx, t).Status(t.Status); s != nil {
		t.StatusLabel, t.StatusPublic, t.StatusColor = s.Label, s.PublicLabel(), s.Color
	}
	t.TypeLabel = t.Type
	if typ := c.Type(t.Type); typ != nil {
		t.TypeLabel, t.Planned = typ.Label, typ.Planned
		if v := typ.Variant(t.ChangeType); v != nil && t.ChangeType != "" {
			t.VariantLabel = v.Label
		}
	}
	if l := c.Level(t.PriorityKey); l != nil {
		t.PriorityLabel, t.PriorityShort, t.PriorityColor = l.Label, l.Short, l.Color
	}
	t.SLA = slaState(t, c.SLA.WarnPct)
}

// ---------- Faits ----------

// facts : valeurs du ticket pour les conditions.
func (f *feature) facts(ctx context.Context, t Ticket) (tc.Facts, error) {
	c := f.cfg()
	ciIDs, err := f.ciIDs(ctx, &t)
	if err != nil {
		return nil, err
	}
	var assignee, email, name, dept, csite string
	var tasks, children int
	var cis, classes, crits, sites, services []string
	err = f.d.DB.QueryRow(ctx, `SELECT coalesce((SELECT username FROM users WHERE id::text=$1),''),
		coalesce(ct.email,''), coalesce(ct.name,''), coalesce(ct.department,''), coalesce((SELECT name FROM sites WHERE id=ct.site_id),''),
		(SELECT count(*) FROM ticket_tasks WHERE ticket_id::text=$3 AND status='open'),
		(SELECT count(*) FROM tickets t WHERE t.parent_id::text=$3 AND `+openSQL+`),
		coalesce((SELECT array_agg(name ORDER BY name) FROM cis WHERE id=ANY($4::text[]::uuid[])),'{}'),
		coalesce((SELECT array_agg(DISTINCT class_id) FROM cis WHERE id=ANY($4::text[]::uuid[])),'{}'),
		coalesce((SELECT array_agg(DISTINCT criticality) FROM cis WHERE id=ANY($4::text[]::uuid[])),'{}'),
		coalesce((SELECT array_agg(DISTINCT s.name) FROM cis x JOIN sites s ON s.id=x.site_id WHERE x.id=ANY($4::text[]::uuid[])),'{}'),
		coalesce((SELECT array_agg(DISTINCT s.name) FROM cis s WHERE s.class_id='service' AND (s.id=ANY($4::text[]::uuid[])
			OR EXISTS (SELECT 1 FROM ci_relations r WHERE r.source_id=s.id AND r.type='depends_on' AND r.target_id=ANY($4::text[]::uuid[])))),'{}')
		FROM (SELECT 1) one LEFT JOIN contacts ct ON ct.id::text=$2`,
		ptr(t.AssigneeID), ptr(t.RequesterContactID), t.ID, core.NonNil(ciIDs)).
		Scan(&assignee, &email, &name, &dept, &csite, &tasks, &children, &cis, &classes, &crits, &sites, &services)
	if err != nil {
		return nil, err
	}
	if len(sites) == 0 && csite != "" {
		sites = []string{csite}
	}
	out := tc.Facts{"type": t.Type, "variant": t.ChangeType, "status": t.Status, "status_category": t.StatusCategory, "priority": t.PriorityKey,
		"impact": t.Impact, "urgency": t.Urgency, "category": t.Category, "queue": ptr(t.QueueKey), "assignee": assignee, "requester": email,
		"requester_name": firstNonEmpty(name, t.RequesterName), "department": dept, "source": t.Source, "title": t.Title, "description": t.Description,
		"text": t.Title + "\n" + t.Description, "tags": t.Tags, "risk": t.Risk, "resolution": t.Resolution, "closure_code": t.ClosureCode,
		"hold_reason": t.HoldReason, "reject_reason": t.RejectReason, "approval_state": t.ApprovalState, "catalog_item": ptr(t.CatalogItemName),
		"ci": cis, "ci_class": classes, "ci_criticality": crits, "service": services, "site": sites, "open_tasks": tasks, "open_children": children,
		"freeze_override": t.FreezeOverride, "impl_plan": t.ImplPlan, "backout_plan": t.BackoutPlan, "test_plan": t.TestPlan,
		"justification": t.Justification, "review": t.Review, "review_result": t.ReviewResult}
	if path := c.CategoryPath(t.CategoryKey); len(path) > 0 {
		out["category"] = path
	}
	if t.PlannedStart != nil && t.PlannedEnd != nil {
		out["window"] = fmtWindow(t.PlannedStart, t.PlannedEnd)
		out["in_freeze"] = len(f.freezesOverlapping(ctx, t.PlannedStart, t.PlannedEnd)) > 0
	}
	for k, v := range t.Custom {
		out["cf."+k] = v
	}
	return out, nil
}

// who : qui agit sur le ticket. Sans utilisateur (supervision, règles, politique
// de mise à jour), Régie agit avec tous les droits sur le cycle de vie.
func (f *feature) who(ctx context.Context, t *Ticket) tc.Who {
	p := rbac.From(ctx)
	if p == nil {
		return tc.Who{Admin: true, Write: true}
	}
	w := tc.Who{Admin: p.IsAdmin(), Write: p.Can("tickets.write"), Role: p.Role, Assignee: ptr(t.AssigneeID) == p.UserID, Approver: p.Can("changes.approve")}
	_ = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_queue_people WHERE queue_id::text=$1 AND user_id::text=$2),
		$4 OR EXISTS (SELECT 1 FROM ticket_approvals WHERE ticket_id::text=$3 AND approver_id::text=$2)`,
		ptr(t.QueueID), p.UserID, t.ID, w.Approver).Scan(&w.QueueMember, &w.Approver)
	return w
}

// choices : transitions offertes à la personne connectée.
func (f *feature) choices(ctx context.Context, t Ticket, who tc.Who) []tc.Choice {
	w := f.workflow(ctx, &t)
	facts, err := f.facts(ctx, t)
	if w == nil || err != nil {
		return []tc.Choice{}
	}
	out := f.cfg().Choices(w, t.Status, facts, who)
	if t.ApprovalState == "pending" {
		// Une approbation de transition est en cours : ne pas en demander une autre.
		out = slices.DeleteFunc(out, func(c tc.Choice) bool { return c.Approval })
	}
	return out
}

// ---------- Modification ----------

// edit : modification en préparation. next est le ticket après modification.
type edit struct {
	old, next Ticket
	sets      []string
	args      []any
	notes     []string // fil (système)
	fields    []string // faits modifiés, pour les règles
	note      string   // commentaire interne joint
	events    []tc.ClockEvent
	assigned  bool
	ask       *approvalAsk
	trans     *tc.Transition // transition empruntée (actions)
}

func newEdit(t Ticket) *edit { return &edit{old: t, next: t, args: []any{t.ID}} }

func (e *edit) set(col string, v any) {
	e.args = append(e.args, v)
	e.sets = append(e.sets, fmt.Sprintf("%s=$%d", col, len(e.args)))
}

func (e *edit) moved() bool { return e.next.Status != e.old.Status }

func (e *edit) changed(field string) {
	if !slices.Contains(e.fields, field) {
		e.fields = append(e.fields, field)
	}
}

// move place le ticket dans un statut (sans contrôle : voir pick).
func (e *edit) move(w *tc.Workflow, to *tc.Status, agent bool) {
	from := w.Status(e.old.Status)
	now := time.Now()
	e.next.Status, e.next.StatusCategory, e.next.StatusPurpose, e.next.StatusSince = to.Key, to.Category, to.Purpose, now
	e.next.StatusLabel, e.next.StatusPublic, e.next.StatusColor = to.Label, to.PublicLabel(), to.Color
	e.set("status", to.Key)
	e.set("status_category", to.Category)
	e.set("status_purpose", to.Purpose)
	e.set("status_since", now)
	e.set("reminded_at", nil)
	e.changed("status")
	if e.old.StatusCategory != to.Category {
		e.changed("status_category")
	}
	e.notes = append(e.notes, "Statut : "+e.old.StatusPublic+" → "+to.PublicLabel())
	switch {
	case to.Category == tc.CatResolved:
		e.set("resolved_at", now)
		e.set("closed_at", nil)
	case to.Category == tc.CatClosed:
		e.set("closed_at", now)
		if e.old.ResolvedAt == nil && to.Purpose == "" {
			e.set("resolved_at", now)
		}
	case !e.old.Open():
		e.set("resolved_at", nil)
		e.set("closed_at", nil)
		e.notes = append(e.notes, "Ticket rouvert")
	}
	e.events = append(e.events, tc.ClockEvent{Kind: "status", From: from, Status: to, Agent: agent})
}

// pick choisit la transition demandée (par clé ou par statut d'arrivée) et
// vérifie droits, conditions et champs obligatoires.
func (f *feature) pick(ctx context.Context, e *edit, w *tc.Workflow, key, status string, who tc.Who) (*tc.Transition, error) {
	if w == nil {
		return nil, core.ErrConflict("Le workflow de ce ticket est introuvable")
	}
	facts, err := f.facts(ctx, e.next)
	if err != nil {
		return nil, err
	}
	var t *tc.Transition
	if key != "" {
		i := slices.IndexFunc(w.Transitions, func(x tc.Transition) bool { return x.Key == key })
		if i < 0 || w.Transitions[i].AutoOnly || !w.Transitions[i].Applies(w, e.old.Status) {
			return nil, core.ErrConflict("Cette action n'est plus possible depuis le statut « " + e.old.StatusLabel + " »")
		}
		t = &w.Transitions[i]
		if !t.Permits(who) {
			return nil, core.ErrForbidden("Vous n'avez pas le droit de déclencher « " + t.Label + " »")
		}
		if why := t.Unmet(facts); why != "" {
			return nil, core.ErrBadRequest(why)
		}
	} else {
		if w.Status(status) == nil {
			return nil, core.ErrBadRequest("Statut inconnu pour ce type de ticket : " + status)
		}
		if t, err = w.PathTo(e.old.Status, status, facts, who); err != nil {
			return nil, core.ErrBadRequest(capitalize(err.Error()))
		}
	}
	if missing := t.Missing(facts); len(missing) > 0 {
		labels := []string{}
		for _, k := range missing {
			labels = append(labels, f.cfg().FactLabel(k))
		}
		return nil, core.ErrBadRequest("À compléter avant « " + t.Label + " » : " + strings.Join(labels, ", "))
	}
	return t, nil
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// UpdateInput : champs modifiables (nil = inchangé).
type UpdateInput struct {
	Title          *string    `json:"title"`
	Description    *string    `json:"description"`
	Status         *string    `json:"status"`     // statut d'arrivée : Régie choisit la transition
	Transition     string     `json:"transition"` // ou clé de la transition (1.6)
	Impact         *int       `json:"impact"`
	Urgency        *int       `json:"urgency"`
	Category       *string    `json:"category"` // clé ou libellé
	QueueID        *string    `json:"queue_id"`
	AssigneeID     *string    `json:"assignee_id"`
	ParentID       *string    `json:"parent_id"`
	Resolution     *string    `json:"resolution"`
	RequesterID    *string    `json:"requester_contact_id"`
	Justification  *string    `json:"justification"`
	ImplPlan       *string    `json:"impl_plan"`
	BackoutPlan    *string    `json:"backout_plan"`
	TestPlan       *string    `json:"test_plan"`
	Risk           *string    `json:"risk"`
	PlannedStart   *time.Time `json:"planned_start"`
	PlannedEnd     *time.Time `json:"planned_end"`
	ClearWindow    bool       `json:"clear_window"`
	Review         *string    `json:"review"`
	ReviewResult   *string    `json:"review_result"`
	FreezeOverride *bool      `json:"freeze_override"`
	Note           string     `json:"note"` // commentaire interne joint au changement de statut

	// 1.6
	Priority       *string        `json:"priority"` // clé : priorité forcée, motif obligatoire
	PriorityReason string         `json:"priority_reason"`
	PriorityAuto   bool           `json:"priority_auto"` // retour à la matrice
	Tags           *[]string      `json:"tags"`
	ClosureCode    *string        `json:"closure_code"`
	HoldReason     *string        `json:"hold_reason"`
	RejectReason   *string        `json:"reject_reason"`
	Custom         map[string]any `json:"custom"`

	who *tc.Who // personne qui agit, si ce n'est pas celle du contexte (portail)
}

func listed(list []tc.Item, key, cur string) bool {
	return key == "" || key == cur || slices.ContainsFunc(list, func(i tc.Item) bool { return i.Key == key && !i.Archived })
}

// setPriority change la priorité d'un ticket en préparation.
func (f *feature) setPriority(e *edit, key string, forced bool, reason string) {
	c := f.cfg()
	l := c.Live(key)
	if l == nil {
		return
	}
	if l.Key != e.old.PriorityKey {
		e.set("priority_key", l.Key)
		e.set("priority", c.Rank(l.Key))
		e.next.PriorityKey, e.next.Priority, e.next.PriorityShort = l.Key, c.Rank(l.Key), l.Short
		note := fmt.Sprintf("Priorité %s → %s", firstNonEmpty(e.old.PriorityShort, e.old.PriorityKey), l.Short)
		if reason != "" {
			note += " (" + reason + ")"
		}
		e.notes = append(e.notes, note)
		e.changed("priority")
	}
	if forced != e.old.PriorityForced || reason != e.old.PriorityReason {
		e.set("priority_forced", forced)
		e.set("priority_reason", reason)
		e.next.PriorityForced, e.next.PriorityReason = forced, reason
	}
}

// resolveCategory rend la clé et le libellé d'une catégorie donnée par clé ou
// par libellé. Un libellé libre (API 1.5, supervision) reste accepté.
func (f *feature) resolveCategory(v string) (key, label string) {
	v = strings.TrimSpace(v)
	if c := f.cfg().Category(v); c != nil && v != "" {
		for hop := 0; c.Archived && c.ReplacedBy != "" && hop < 10; hop++ {
			if r := f.cfg().Category(c.ReplacedBy); r != nil {
				c = r
			}
		}
		return c.Key, c.Label
	}
	return "", v
}

// checkCategory refuse à la saisie une catégorie archivée ou réservée à d'autres types.
func (f *feature) checkCategory(key, typ string) error {
	c := f.cfg().Category(key)
	if key == "" || c == nil {
		return nil
	}
	if c.Archived || (len(c.Types) > 0 && !slices.Contains(c.Types, typ)) {
		return core.ErrBadRequest("La catégorie « " + c.Label + " » n'est pas proposée pour ce type de ticket")
	}
	return nil
}

// queueByID lit une file et sa configuration.
func (f *feature) queueByID(ctx context.Context, id string) (key, name string, err error) {
	var k *string
	err = f.d.DB.QueryRow(ctx, `SELECT key, name FROM ticket_queues WHERE id::text=$1`, id).Scan(&k, &name)
	if core.IsNoRows(err) {
		return "", "", core.ErrBadRequest("File inconnue")
	}
	return ptr(k), name, err
}

func (f *feature) queueID(ctx context.Context, key string) *string {
	var id string
	if f.d.DB.QueryRow(ctx, `SELECT id::text FROM ticket_queues WHERE key=$1`, key).Scan(&id) != nil {
		return nil
	}
	return &id
}

// setQueue change la file, contrôlée par la configuration.
func (f *feature) setQueue(ctx context.Context, e *edit, id string) error {
	if id == "" {
		e.set("queue_id", nil)
		e.next.QueueID, e.next.QueueKey = nil, nil
	} else {
		key, name, err := f.queueByID(ctx, id)
		if err != nil {
			return err
		}
		if q := f.cfg().Queue(key); q != nil && !q.Accepts(e.next.Type) {
			return core.ErrBadRequest("La file « " + name + " » ne prend pas ce type de ticket")
		}
		e.set("queue_id", id)
		e.next.QueueID, e.next.QueueKey, e.next.QueueName = &id, &key, &name
	}
	e.notes = append(e.notes, "File modifiée")
	e.changed("queue")
	return nil
}

// checkMember : l'assigné doit être membre de la file si la configuration l'exige.
func (f *feature) checkMember(ctx context.Context, userID, queueID string) error {
	if !f.cfg().Queues.CheckMembership || userID == "" || queueID == "" {
		return nil
	}
	var ok bool
	if err := f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_queue_people WHERE queue_id::text=$1 AND user_id::text=$2)`, queueID, userID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return core.ErrBadRequest("Cette personne n'est pas membre de la file du ticket")
	}
	return nil
}

// Update applique une modification (exposé : portail, politiques, règles).
func (s *Service) Update(ctx context.Context, t Ticket, in UpdateInput) error {
	f := s.f
	c := f.cfg()
	e := newEdit(t)
	n := &e.next
	agent := core.ActorFrom(ctx).UserID != ""
	e.note = strings.TrimSpace(in.Note)
	str := func(field, label string, p *string, cur *string) {
		if p != nil && *p != *cur {
			*cur = strings.TrimSpace(*p)
			e.set(field, *cur)
			e.changed(field)
			if label != "" {
				e.notes = append(e.notes, label+" modifié")
			}
		}
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) == "" {
		return core.ErrBadRequest("Le titre est obligatoire")
	}
	str("title", "Titre", in.Title, &n.Title)
	str("description", "", in.Description, &n.Description)
	str("resolution", "", in.Resolution, &n.Resolution)
	str("justification", "", in.Justification, &n.Justification)
	str("impl_plan", "", in.ImplPlan, &n.ImplPlan)
	str("backout_plan", "", in.BackoutPlan, &n.BackoutPlan)
	str("test_plan", "", in.TestPlan, &n.TestPlan)
	str("review", "", in.Review, &n.Review)

	// Listes de la configuration.
	for _, x := range []struct {
		field, what string
		in          *string
		cur         *string
		list        []tc.Item
	}{{"closure_code", "Code de clôture", in.ClosureCode, &n.ClosureCode, c.Lists.ClosureCodes},
		{"hold_reason", "Motif d'attente", in.HoldReason, &n.HoldReason, c.Lists.HoldReasons},
		{"reject_reason", "Motif de refus", in.RejectReason, &n.RejectReason, c.Lists.RejectReasons}} {
		if x.in == nil || *x.in == *x.cur {
			continue
		}
		if !listed(x.list, *x.in, *x.cur) {
			return core.ErrBadRequest(x.what + " inconnu")
		}
		str(x.field, "", x.in, x.cur)
		if *x.in != "" {
			e.notes = append(e.notes, x.what+" : "+tc.ItemLabel(x.list, *x.in))
		}
	}
	if in.Tags != nil {
		tags := []string{}
		for _, k := range *in.Tags {
			known := slices.ContainsFunc(c.Lists.Tags, func(x tc.Tag) bool { return x.Key == k && !x.Archived }) || slices.Contains(t.Tags, k)
			if !known {
				return core.ErrBadRequest("Étiquette inconnue : " + k)
			}
			if !slices.Contains(tags, k) {
				tags = append(tags, k)
			}
		}
		if !slices.Equal(tags, t.Tags) {
			e.set("tags", tags)
			n.Tags = tags
			e.changed("tags")
		}
	}
	if in.Risk != nil && *in.Risk != t.Risk {
		if !slices.Contains([]string{"low", "medium", "high"}, *in.Risk) {
			return core.ErrBadRequest("Risque inconnu")
		}
		str("risk", "", in.Risk, &n.Risk)
	}
	if in.ReviewResult != nil && *in.ReviewResult != t.ReviewResult {
		if !slices.Contains([]string{"", "success", "partial", "failed"}, *in.ReviewResult) {
			return core.ErrBadRequest("Résultat de revue inconnu")
		}
		str("review_result", "", in.ReviewResult, &n.ReviewResult)
	}
	if in.FreezeOverride != nil && *in.FreezeOverride != t.FreezeOverride {
		e.set("freeze_override", *in.FreezeOverride)
		n.FreezeOverride = *in.FreezeOverride
		e.changed("freeze_override")
	}
	if in.ClearWindow {
		e.set("planned_start", nil)
		e.set("planned_end", nil)
		n.PlannedStart, n.PlannedEnd = nil, nil
		e.changed("window")
	} else if in.PlannedStart != nil || in.PlannedEnd != nil {
		if in.PlannedStart != nil {
			n.PlannedStart = in.PlannedStart
		}
		if in.PlannedEnd != nil {
			n.PlannedEnd = in.PlannedEnd
		}
		if n.PlannedStart != nil && n.PlannedEnd != nil && !n.PlannedEnd.After(*n.PlannedStart) {
			return core.ErrBadRequest("La fin prévue doit suivre le début")
		}
		// La fenêtre a servi de base à une décision d'approbation.
		if t.ApprovalState == "pending" || (t.StatusPurpose == tc.PurposeApproved && f.hadApproval(ctx, t.ID)) {
			e.notes = append(e.notes, "Fenêtre modifiée après soumission")
		}
		e.set("planned_start", n.PlannedStart)
		e.set("planned_end", n.PlannedEnd)
		e.notes = append(e.notes, "Fenêtre prévue : "+fmtWindow(n.PlannedStart, n.PlannedEnd))
		e.changed("window")
	}

	// Catégorie, puis champs personnalisés qui en dépendent.
	if in.Category != nil {
		key, label := f.resolveCategory(*in.Category)
		if label != t.Category || key != t.CategoryKey {
			if err := f.checkCategory(key, t.Type); err != nil {
				return err
			}
			e.set("category", label)
			e.set("category_key", key)
			n.Category, n.CategoryKey = label, key
			e.notes = append(e.notes, "Catégorie modifiée")
			e.changed("category")
		}
	}
	if len(in.Custom) > 0 {
		facts, err := f.facts(ctx, *n)
		if err != nil {
			return err
		}
		vals, changed, err := c.CleanFields(t.Type, n.CategoryKey, t.Custom, in.Custom, false, agent, facts)
		if err != nil {
			return core.ErrBadRequest(err.Error())
		}
		if err := f.checkRefs(ctx, t.ID, vals, in.Custom, ""); err != nil {
			return err
		}
		if len(changed) > 0 {
			raw, _ := json.Marshal(vals)
			e.set("custom", raw)
			n.Custom = vals
			// Le fil est lu par le demandeur : le nom d'un champ masqué n'y figure pas.
			for _, k := range changed {
				e.changed("cf." + k)
			}
		}
	}

	// Priorité : matrice, sauf si elle a été forcée.
	if in.Impact != nil || in.Urgency != nil {
		if in.Impact != nil {
			n.Impact = *in.Impact
		}
		if in.Urgency != nil {
			n.Urgency = *in.Urgency
		}
		if (n.Impact != t.Impact && !tc.HasLevel(c.Priorities.Impacts, n.Impact)) || (n.Urgency != t.Urgency && !tc.HasLevel(c.Priorities.Urgencies, n.Urgency)) {
			return core.ErrBadRequest("Niveau d'impact ou d'urgence inconnu")
		}
		if n.Impact != t.Impact {
			e.set("impact", n.Impact)
			e.changed("impact")
		}
		if n.Urgency != t.Urgency {
			e.set("urgency", n.Urgency)
			e.changed("urgency")
		}
		if !t.PriorityForced && in.Priority == nil {
			f.setPriority(e, c.PriorityFor(t.Type, n.Impact, n.Urgency), false, "")
		}
	}
	switch {
	case in.PriorityAuto:
		f.setPriority(e, c.PriorityFor(t.Type, n.Impact, n.Urgency), false, "")
	case in.Priority != nil && (*in.Priority != t.PriorityKey || !t.PriorityForced):
		l := c.Level(*in.Priority)
		if l == nil || l.Archived {
			return core.ErrBadRequest("Priorité inconnue")
		}
		reason := strings.TrimSpace(in.PriorityReason)
		if reason == "" {
			return core.ErrBadRequest("Indiquez pourquoi vous forcez la priorité")
		}
		f.setPriority(e, l.Key, true, reason)
	}

	if in.QueueID != nil && *in.QueueID != ptr(t.QueueID) {
		if err := f.setQueue(ctx, e, *in.QueueID); err != nil {
			return err
		}
	} else if in.QueueID == nil && c.Routing.OnCategory && slices.Contains(e.fields, "category") {
		facts, err := f.facts(ctx, *n)
		if err != nil {
			return err
		}
		if r := c.Route(facts); r.Queue != "" && r.Queue != ptr(t.QueueKey) && r.Reason != "file par défaut" {
			if id := f.queueID(ctx, r.Queue); id != nil {
				if err := f.setQueue(ctx, e, *id); err != nil {
					return err
				}
			}
		}
	}
	if in.AssigneeID != nil && *in.AssigneeID != ptr(t.AssigneeID) {
		var name string
		if *in.AssigneeID != "" {
			if err := f.d.DB.QueryRow(ctx, `SELECT coalesce(nullif(display_name,''), username) FROM users WHERE id::text=$1 AND NOT disabled`, *in.AssigneeID).Scan(&name); err != nil {
				return core.ErrBadRequest("Compte inconnu ou désactivé")
			}
			if err := f.checkMember(ctx, *in.AssigneeID, ptr(n.QueueID)); err != nil {
				return err
			}
		}
		e.set("assignee_id", nullStr(*in.AssigneeID))
		n.AssigneeID, n.AssigneeName = in.AssigneeID, &name
		e.changed("assignee")
		if name == "" {
			n.AssigneeID, n.AssigneeName = nil, nil
			e.notes = append(e.notes, "Ticket désassigné")
		} else {
			e.notes = append(e.notes, "Assigné à "+name)
			e.assigned = true
			if agent {
				e.events = append(e.events, tc.ClockEvent{Kind: "assigned", Agent: true})
			}
		}
	}
	if in.ParentID != nil && *in.ParentID != ptr(t.ParentID) {
		if *in.ParentID == t.ID {
			return core.ErrBadRequest("Un ticket ne peut pas être son propre parent")
		}
		e.set("parent_id", nullStr(*in.ParentID))
		n.ParentID = in.ParentID
		e.notes = append(e.notes, "Incident parent modifié")
	}
	if in.RequesterID != nil && *in.RequesterID != ptr(t.RequesterContactID) {
		e.set("requester_contact_id", nullStr(*in.RequesterID))
		n.RequesterContactID = in.RequesterID
		e.notes = append(e.notes, "Demandeur modifié")
		e.changed("requester")
	}

	if in.Transition != "" || (in.Status != nil && *in.Status != t.Status) {
		w := f.workflow(ctx, &t)
		who := f.who(ctx, &t)
		if in.who != nil {
			who = *in.who
		}
		tr, err := f.pick(ctx, e, w, in.Transition, ptr(in.Status), who)
		if err != nil {
			return err
		}
		if err := f.take(ctx, e, w, tr, agent); err != nil {
			return err
		}
	}
	return s.save(ctx, e)
}

// take emprunte une transition : approbation préalable, ou changement de statut.
func (f *feature) take(ctx context.Context, e *edit, w *tc.Workflow, tr *tc.Transition, agent bool) error {
	e.trans = tr
	if tr.Approval != nil {
		ap := *tr.Approval
		if ap.ApprovedTo == "" {
			ap.ApprovedTo = tr.To
		}
		return f.prepareApproval(ctx, e, ap, "transition:"+tr.Key, tr.Label)
	}
	to := w.Status(tr.To)
	e.move(w, to, agent)
	if to.Approval != nil {
		return f.prepareApproval(ctx, e, *to.Approval, "status", to.Label)
	}
	return nil
}

// force place le ticket dans un statut sans passer par une transition (décision
// d'approbation, clôture automatique).
func (f *feature) force(ctx context.Context, t Ticket, status, note string) error {
	if status == "" || status == t.Status {
		return nil
	}
	w := f.workflow(ctx, &t)
	if w == nil || w.Status(status) == nil {
		return core.ErrConflict("Statut d'arrivée introuvable : " + status)
	}
	e := newEdit(t)
	if note != "" {
		e.notes = append(e.notes, note)
	}
	to := w.Status(status)
	e.move(w, to, core.ActorFrom(ctx).UserID != "")
	if to.Approval != nil {
		if err := f.prepareApproval(ctx, e, *to.Approval, "status", to.Label); err != nil {
			return err
		}
	}
	return f.svc.save(ctx, e)
}

// MoveTo amène le ticket au statut portant ce rôle technique, ou à défaut au
// premier statut de cette catégorie (politique de mise à jour).
func (s *Service) MoveTo(ctx context.Context, t Ticket, purposeOrCategory string, in UpdateInput) error {
	w := s.f.workflow(ctx, &t)
	if w == nil {
		return core.ErrConflict("Le workflow de ce ticket est introuvable")
	}
	to := w.ByPurpose(purposeOrCategory)
	for i := range w.Statuses {
		if to == nil && w.Statuses[i].Category == purposeOrCategory && w.Statuses[i].Purpose == "" {
			to = &w.Statuses[i]
		}
	}
	if to == nil {
		return core.ErrConflict("Aucun statut « " + purposeOrCategory + " » dans le workflow « " + w.Label + " »")
	}
	in.Status = &to.Key
	// Régie conduit elle-même cette étape : pas de droit personnel en jeu.
	in.who = &tc.Who{Admin: true, Write: true}
	return s.Update(ctx, t, in)
}

// save enregistre une modification, puis notifie, publie et déclenche actions et règles.
func (s *Service) save(ctx context.Context, e *edit) error {
	f := s.f
	if len(e.sets) == 0 && e.note == "" && e.ask == nil {
		return nil
	}
	id := e.old.ID
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var cur string
		if err := tx.QueryRow(ctx, `SELECT status FROM tickets WHERE id=$1 FOR UPDATE`, id).Scan(&cur); err != nil {
			return err
		}
		if cur != e.old.Status && (e.moved() || e.ask != nil) {
			return core.ErrConflict("Le ticket a changé de statut entre-temps : rechargez la page")
		}
		if len(e.sets) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE tickets SET `+strings.Join(e.sets, ", ")+`, updated_at=now() WHERE id=$1`, e.args...); err != nil {
				return err
			}
		}
		if err := f.advanceClocks(ctx, tx, e); err != nil {
			return err
		}
		if e.moved() {
			// Une approbation encore ouverte n'a plus d'objet.
			if err := cancelApprovals(ctx, tx, id); err != nil {
				return err
			}
		}
		if len(e.notes) > 0 {
			if err := addComment(ctx, tx, id, "system", strings.Join(e.notes, " · "), "", nil); err != nil {
				return err
			}
		}
		if e.ask != nil {
			if err := f.openApproval(ctx, tx, id, e.ask); err != nil {
				return err
			}
		}
		if e.note != "" {
			return addComment(ctx, tx, id, "internal", e.note, "", nil)
		}
		return nil
	})
	if err != nil {
		return err
	}
	audit := e.notes
	if len(audit) == 0 {
		audit = e.fields
	}
	if err := f.d.Audit.Record(ctx, "ticket.update", e.old.Ref, firstMachine(ctx, f, id), map[string]any{"changes": core.NonNil(audit)}); err != nil {
		return err
	}
	bg := context.WithoutCancel(ctx)
	t, err := f.load(ctx, nil, id)
	if err != nil {
		return err
	}
	if e.assigned {
		go f.notify(bg, t, "assigned", []string{"assignee"}, "")
	}
	if len(e.notes) > 0 || len(e.fields) > 0 {
		f.d.Publish(ctx, "ticket.updated", map[string]any{"ticket": t, "changes": core.NonNil(audit)})
	}
	if e.ask != nil {
		go f.notifyApprovers(bg, t, e.ask.approvers)
	}
	if e.moved() {
		f.d.Publish(ctx, "ticket.status_changed", map[string]any{"ticket": t, "from": e.old.Status, "to": t.Status})
		switch {
		case t.Planned:
		case t.StatusPurpose == tc.PurposeRejected:
			go f.notify(bg, t, "rejected", []string{"requester"}, "")
		case t.StatusCategory == tc.CatResolved && e.old.StatusCategory != tc.CatResolved:
			go f.notify(bg, t, "resolved", []string{"requester"}, "")
		}
		if t.Planned {
			s.fireChange(ctx, id, firstNonEmpty(t.StatusPurpose, t.StatusCategory))
		}
	}
	f.after(bg, e, t)
	return nil
}

// after : actions de la transition, règles et répercussions sur le ticket parent.
func (f *feature) after(ctx context.Context, e *edit, t Ticket) {
	if e.moved() && e.trans != nil && len(e.trans.Actions) > 0 {
		f.runTransitionActions(ctx, t, e.trans)
	}
	if len(e.fields) > 0 {
		ev := tc.Event{Name: "updated", Fields: e.fields}
		if e.moved() {
			ev.Name = "status_changed"
		}
		f.fire(ctx, t.ID, ev)
	}
	if e.moved() && e.old.Open() && !t.Open() && t.ParentID != nil {
		f.fire(ctx, *t.ParentID, tc.Event{Name: "child_closed"})
		var open int
		if f.d.DB.QueryRow(ctx, `SELECT count(*) FROM tickets t WHERE t.parent_id::text=$1 AND `+openSQL, *t.ParentID).Scan(&open) == nil && open == 0 {
			f.auto(ctx, *t.ParentID, "children_closed", "")
		}
	}
}

// auto déclenche la transition automatique attachée à un événement, s'il y en a une.
func (f *feature) auto(ctx context.Context, id, event, note string) bool {
	t, err := f.load(ctx, nil, id)
	if err != nil {
		return false
	}
	w := f.workflow(ctx, &t)
	facts, err := f.facts(ctx, t)
	if err != nil {
		return false
	}
	tr := w.AutoFor(t.Status, event, facts)
	if tr == nil {
		return false
	}
	e := newEdit(t)
	e.note = note
	if err := f.take(ctx, e, w, tr, false); err == nil {
		err = f.svc.save(ctx, e)
	}
	if err != nil {
		f.d.Log.Warn("transition automatique refusée", "ticket", t.Ref, "transition", tr.Key, "err", err)
		return false
	}
	return true
}
