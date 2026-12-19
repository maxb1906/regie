package tickets

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// CreateInput : création d'un ticket (console, portail, alertes, politiques).
type CreateInput struct {
	Type               string         `json:"type"`
	Title              string         `json:"title"`
	Description        string         `json:"description"`
	Impact             int            `json:"impact"`
	Urgency            int            `json:"urgency"`
	Category           string         `json:"category"` // clé ou libellé
	RequesterContactID *string        `json:"requester_contact_id"`
	RequesterName      string         `json:"requester_name"`
	QueueID            *string        `json:"queue_id"`
	AssigneeID         *string        `json:"assignee_id"`
	ParentID           *string        `json:"parent_id"`
	CIIDs              []string       `json:"ci_ids"`
	MachineIDs         []string       `json:"machine_ids"`
	ChangeType         string         `json:"change_type"` // variante du type
	Justification      string         `json:"justification"`
	ImplPlan           string         `json:"impl_plan"`
	BackoutPlan        string         `json:"backout_plan"`
	TestPlan           string         `json:"test_plan"`
	Risk               string         `json:"risk"`
	PlannedStart       *time.Time     `json:"planned_start"`
	PlannedEnd         *time.Time     `json:"planned_end"`
	FormData           map[string]any `json:"form_data"`

	// 1.6
	Channel        string         `json:"source"` // téléphone, e-mail… (liste des sources)
	PriorityKey    string         `json:"priority"`
	PriorityReason string         `json:"priority_reason"`
	Tags           []string       `json:"tags"`
	Custom         map[string]any `json:"custom"`

	// Renseignés par le serveur uniquement.
	Priority       int            `json:"-"` // rang
	Source         string         `json:"-"`
	CatalogItemID  string         `json:"-"`
	TemplateID     string         `json:"-"`
	AlertRuleID    string         `json:"-"`
	AlertMachineID string         `json:"-"`
	Status         string         `json:"-"`
	ApprovalState  string         `json:"-"`
	AuthorContact  string         `json:"-"` // demandeur connecté au portail
	Workflow       string         `json:"-"` // workflow imposé (élément du catalogue)
	Derived        bool           `json:"-"` // composé par Régie (catalogue, modèle, ticket lié) : pas de champ obligatoire
	Tasks          []TaskTemplate `json:"-"`
}

// reservedSources : posées par Régie, jamais choisies à la saisie.
var reservedSources = []string{"portal", "alert", "catalog", "updatepolicy", "rule", "api"}

func (f *feature) create(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	if in.AssigneeID != nil && *in.AssigneeID != "" && *in.AssigneeID != p.UserID && !p.Can("tickets.assign") {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : tickets.assign"))
		return
	}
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
	c := f.cfg()
	in.Source = "console"
	if in.Channel != "" {
		if slices.Contains(reservedSources, in.Channel) || !listed(c.Lists.Sources, in.Channel, "") {
			core.Fail(w, r, core.ErrBadRequest("Source inconnue"))
			return
		}
		in.Source = in.Channel
	}
	if t := c.Type(in.Type); t != nil {
		if v := t.Variant(in.ChangeType); v != nil && v.TemplateOnly && in.ChangeType != "" {
			core.Fail(w, r, core.ErrBadRequest("La variante « "+v.Label+" » se crée à partir d'un modèle"))
			return
		}
	}
	t, err := f.svc.Create(ctx, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, t)
}

// Create enregistre un ticket et déclenche SLA, notifications, règles et audit.
func (s *Service) Create(ctx context.Context, in CreateInput) (Ticket, error) {
	f := s.f
	c := f.cfg()
	typ := c.Type(in.Type)
	if typ == nil || !typ.Active || typ.Archived {
		return Ticket{}, core.ErrBadRequest("Type de ticket inconnu")
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return Ticket{}, core.ErrBadRequest("Le titre est obligatoire")
	}
	if r := []rune(in.Title); len(r) > 300 {
		in.Title = string(r[:300])
	}
	if len(typ.Variants) == 0 {
		in.ChangeType = ""
	} else {
		if in.ChangeType == "" {
			in.ChangeType = typ.DefaultVariant
		}
		if typ.Variant(in.ChangeType) == nil {
			return Ticket{}, core.ErrBadRequest("Variante inconnue pour « " + typ.Label + " »")
		}
	}
	if typ.Planned {
		if in.Risk == "" {
			in.Risk = "medium"
		}
		if !slices.Contains([]string{"low", "medium", "high"}, in.Risk) {
			return Ticket{}, core.ErrBadRequest("Risque inconnu")
		}
		if in.PlannedStart != nil && in.PlannedEnd != nil && !in.PlannedEnd.After(*in.PlannedStart) {
			return Ticket{}, core.ErrBadRequest("La fin prévue doit suivre le début")
		}
	}

	// Workflow : version publiée à cet instant ; le ticket y restera.
	wfKey := typ.WorkflowKey(in.ChangeType)
	if in.Workflow != "" && c.Workflows[in.Workflow] != nil {
		wfKey = in.Workflow
	}
	w := c.Workflows[wfKey]
	st := w.Initial()
	if in.Status != "" {
		st = w.Status(in.Status)
	}
	if st == nil {
		return Ticket{}, core.ErrConflict("Le workflow de « " + typ.Label + " » est incomplet")
	}
	version := c.Meta[tc.DocKey(tc.DomWorkflow, wfKey)].ID

	if !tc.HasLevel(c.Priorities.Impacts, in.Impact) {
		in.Impact = c.Priorities.DefaultImpact
	}
	if !tc.HasLevel(c.Priorities.Urgencies, in.Urgency) {
		in.Urgency = c.Priorities.DefaultUrgency
	}
	actor := core.ActorFrom(ctx)
	portal := in.AuthorContact != ""
	now := time.Now()
	t := Ticket{Type: typ.Key, TypeLabel: typ.Label, Planned: typ.Planned, Title: in.Title, Description: strings.TrimSpace(in.Description), Status: st.Key,
		StatusCategory: st.Category, StatusPurpose: st.Purpose, WorkflowKey: wfKey, WorkflowVersionID: &version, Impact: in.Impact, Urgency: in.Urgency,
		RequesterContactID: in.RequesterContactID, RequesterName: strings.TrimSpace(in.RequesterName), AssigneeID: in.AssigneeID, Source: in.Source,
		ChangeType: in.ChangeType, Justification: in.Justification, ImplPlan: in.ImplPlan, BackoutPlan: in.BackoutPlan, TestPlan: in.TestPlan, Risk: in.Risk,
		PlannedStart: in.PlannedStart, PlannedEnd: in.PlannedEnd, ApprovalState: firstNonEmpty(in.ApprovalState, "none"), CreatedAt: now, Tags: []string{}}
	if in.CatalogItemID != "" {
		t.CatalogItemID = &in.CatalogItemID
		var name string
		_ = f.d.DB.QueryRow(ctx, `SELECT name FROM catalog_items WHERE id::text=$1`, in.CatalogItemID).Scan(&name)
		t.CatalogItemName = &name
	}
	t.CategoryKey, t.Category = f.resolveCategory(in.Category)

	// Machines → CI (créés au besoin).
	t.cis = append([]string{}, in.CIIDs...)
	if svc, ok := f.d.Service("cmdb").(*cmdb.Service); ok && len(in.MachineIDs) > 0 {
		ids, err := svc.CIsOfMachines(ctx, in.MachineIDs)
		if err != nil {
			return Ticket{}, err
		}
		t.cis = append(t.cis, ids...)
	}
	for _, k := range in.Tags {
		if !slices.ContainsFunc(c.Lists.Tags, func(x tc.Tag) bool { return x.Key == k && !x.Archived }) {
			return Ticket{}, core.ErrBadRequest("Étiquette inconnue : " + k)
		}
		if !slices.Contains(t.Tags, k) {
			t.Tags = append(t.Tags, k)
		}
	}

	// Priorité : imposée, sinon matrice, catégorie puis règle de routage.
	t.PriorityKey = c.PriorityFor(typ.Key, t.Impact, t.Urgency)
	fixed := false
	if l := c.LevelAt(in.Priority); in.Priority > 0 && l != nil {
		t.PriorityKey, fixed = l.Key, true
	}
	if in.PriorityKey != "" {
		l := c.Level(in.PriorityKey)
		if l == nil || l.Archived {
			return Ticket{}, core.ErrBadRequest("Priorité inconnue")
		}
		if t.PriorityReason = strings.TrimSpace(in.PriorityReason); t.PriorityReason == "" {
			return Ticket{}, core.ErrBadRequest("Indiquez pourquoi vous forcez la priorité")
		}
		t.PriorityKey, t.PriorityForced, fixed = l.Key, true, true
	}
	if cat := c.Category(t.CategoryKey); !fixed && t.CategoryKey != "" && cat != nil {
		if l := c.Live(cat.Priority); l != nil {
			t.PriorityKey, t.PriorityForced, t.PriorityReason = l.Key, true, "catégorie « "+cat.Label+" »"
		}
	}

	facts, err := f.facts(ctx, t)
	if err != nil {
		return Ticket{}, err
	}
	// Les champs obligatoires valent pour une saisie humaine, pas pour un ticket
	// ouvert par Régie elle-même.
	typed := !in.Derived && (portal || (actor.UserID != "" && !slices.Contains(reservedSources, in.Source)))
	if typed {
		if err := f.checkCategory(t.CategoryKey, t.Type); err != nil {
			return Ticket{}, err
		}
	}
	vals, _, err := c.CleanFields(typ.Key, t.CategoryKey, nil, in.Custom, portal, typed, facts)
	if err != nil {
		return Ticket{}, core.ErrBadRequest(err.Error())
	}
	if err := f.checkRefs(ctx, "", vals, in.Custom, in.AuthorContact); err != nil {
		return Ticket{}, err
	}
	t.Custom = c.Defaults(typ.Key, t.CategoryKey, vals)
	for k, v := range t.Custom {
		facts["cf."+k] = v
	}

	// File : choisie, sinon routage.
	route := ""
	if q := ptr(in.QueueID); q != "" {
		key, name, err := f.queueByID(ctx, q)
		if err != nil {
			return Ticket{}, err
		}
		if conf := c.Queue(key); conf != nil && !conf.Accepts(typ.Key) {
			return Ticket{}, core.ErrBadRequest("La file « " + name + " » ne prend pas ce type de ticket")
		}
		t.QueueID, t.QueueKey, route = &q, &key, "choisie à la création"
	} else {
		r := c.Route(facts)
		if id := f.queueID(ctx, r.Queue); id != nil {
			t.QueueID, t.QueueKey, route = id, &r.Queue, r.Reason
		}
		if l := c.Live(r.Priority); l != nil && !fixed {
			t.PriorityKey, t.PriorityForced, t.PriorityReason = l.Key, true, r.Reason
		}
		for _, k := range r.Tags {
			if !slices.Contains(t.Tags, k) {
				t.Tags = append(t.Tags, k)
			}
		}
	}
	if err := f.checkMember(ctx, ptr(in.AssigneeID), ptr(t.QueueID)); err != nil {
		return Ticket{}, err
	}

	var ask *approvalAsk
	if st.Approval != nil {
		e := newEdit(t)
		if err := f.prepareApproval(ctx, e, *st.Approval, "status", st.Label); err != nil {
			return Ticket{}, err
		}
		ask = e.ask
	}
	createdBy := actor.Username
	if portal {
		createdBy = in.RequesterName
	}
	form, _ := json.Marshal(core.NonNilMap(in.FormData))
	custom, _ := json.Marshal(t.Custom)
	err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		ref, err := nextRef(ctx, tx, typ, now)
		if err != nil {
			return err
		}
		t.Ref = ref
		if err := tx.QueryRow(ctx, `INSERT INTO tickets(type, ref, title, description, status, impact, urgency, priority, category,
			requester_contact_id, requester_name, created_by_user, created_by_name, queue_id, assignee_id, parent_id, source,
			alert_rule_id, alert_machine_id, catalog_item_id, form_data, approval_state, change_type, justification, impl_plan, backout_plan,
			test_plan, risk, planned_start, planned_end, template_id, status_category, status_purpose, status_since, workflow_key, workflow_version_id,
			priority_key, priority_forced, priority_reason, category_key, tags, custom)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
			  $32,$33,now(),$34,$35,$36,$37,$38,$39,$40,$41) RETURNING id::text, created_at`,
			t.Type, t.Ref, t.Title, t.Description, t.Status, t.Impact, t.Urgency, c.Rank(t.PriorityKey), t.Category,
			nullStr(ptr(t.RequesterContactID)), t.RequesterName, nullStr(actor.UserID), createdBy, nullStr(ptr(t.QueueID)), nullStr(ptr(t.AssigneeID)), nullStr(ptr(in.ParentID)), t.Source,
			nullStr(in.AlertRuleID), nullStr(in.AlertMachineID), nullStr(in.CatalogItemID), form, t.ApprovalState, t.ChangeType, t.Justification, t.ImplPlan, t.BackoutPlan,
			t.TestPlan, t.Risk, t.PlannedStart, t.PlannedEnd, nullStr(in.TemplateID), t.StatusCategory, t.StatusPurpose, t.WorkflowKey, nullStr(version),
			t.PriorityKey, t.PriorityForced, t.PriorityReason, t.CategoryKey, t.Tags, custom).Scan(&t.ID, &t.CreatedAt); err != nil {
			return err
		}
		for _, id := range t.cis {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_cis(ticket_id, ci_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, t.ID, id); err != nil {
				return err
			}
		}
		for i, tt := range in.Tasks {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_tasks(ticket_id, title, queue_id, position) VALUES ($1,$2,$3,$4)`, t.ID, tt.Title, nullStr(ptr(tt.QueueID)), i); err != nil {
				return err
			}
		}
		if p := ptr(in.ParentID); p != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_comments(ticket_id, kind, body) VALUES ($1,'system',$2)`, p, typ.Label+" enfant rattaché : "+t.Ref); err != nil {
				return err
			}
		}
		if err := f.startClocks(ctx, tx, t, st, ptr(t.AssigneeID) != "" && actor.UserID != ""); err != nil {
			return err
		}
		if ask != nil {
			return f.openApproval(ctx, tx, t.ID, ask)
		}
		return nil
	})
	if err != nil {
		return Ticket{}, err
	}
	id := t.ID
	if t, err = f.load(ctx, nil, id); err != nil {
		return t, err
	}
	if err := f.d.Audit.Record(ctx, "ticket.create", t.Ref+" "+t.Title, firstMachine(ctx, f, id),
		map[string]any{"type": t.Type, "priority": t.Priority, "source": t.Source, "queue": ptr(t.QueueKey), "routing": route}); err != nil {
		return t, err
	}
	bg := context.WithoutCancel(ctx)
	go f.notifyCreated(bg, t)
	if ask != nil {
		go f.notifyApprovers(bg, t, ask.approvers)
	}
	f.d.Publish(ctx, "ticket.created", map[string]any{"ticket": t})
	f.fire(bg, id, tc.Event{Name: "created"})
	return f.load(ctx, nil, id)
}

// nextRef réserve le numéro suivant du type. La ligne du compteur reste
// verrouillée jusqu'à la fin de la transaction : ni trou, ni doublon.
func nextRef(ctx context.Context, tx pgx.Tx, typ *tc.TicketType, now time.Time) (string, error) {
	for range 1000 {
		var n int64
		if err := tx.QueryRow(ctx, `INSERT INTO ticket_counters(scope, value) VALUES ($1,1) ON CONFLICT (scope) DO UPDATE SET value=ticket_counters.value+1 RETURNING value`,
			tc.CounterScope(typ, now)).Scan(&n); err != nil {
			return "", err
		}
		ref := tc.FormatRef(typ, n, now)
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tickets WHERE ref=$1)`, ref).Scan(&used); err != nil || !used {
			return ref, err
		}
	}
	return "", core.ErrConflict("Numérotation de « " + typ.Label + " » : aucun numéro libre, changez le format ou le préfixe")
}

// checkRefs vérifie les valeurs saisies qui désignent un compte, un contact, un
// CI ou une pièce jointe. Au portail, seul ce qui appartient au demandeur est permis.
func (f *feature) checkRefs(ctx context.Context, ticketID string, vals, input map[string]any, contactID string) error {
	for k := range input {
		fl, id := f.cfg().Field(k), tc.Str(vals[k])
		if fl == nil || id == "" {
			continue
		}
		var ok bool
		var err error
		switch fl.Type {
		case "user":
			err = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id::text=$1 AND NOT disabled)`, id).Scan(&ok)
			ok = ok && contactID == ""
		case "contact":
			err = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contacts WHERE id::text=$1 AND active)`, id).Scan(&ok)
			ok = ok && (contactID == "" || id == contactID)
		case "ci":
			err = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cis WHERE id::text=$1 AND ($2='' OR class_id=$2) AND ($3='' OR owner_contact_id::text=$3))`, id, fl.CIClass, contactID).Scan(&ok)
			if p := rbac.From(ctx); ok && err == nil && p != nil {
				_, lerr := cmdb.LoadCI(ctx, f.d, p, id)
				ok = lerr == nil
			}
		case "file":
			err = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_attachments WHERE id::text=$1 AND ticket_id::text=$2)`, id, ticketID).Scan(&ok)
		default:
			continue
		}
		if err != nil {
			return err
		}
		if !ok {
			return core.ErrBadRequest("Valeur inconnue pour « " + fl.Label + " »")
		}
	}
	return nil
}

// customLabels : noms des comptes, contacts, CI et fichiers désignés par des champs personnalisés.
func (f *feature) customLabels(ctx context.Context, t Ticket) map[string]string {
	out := map[string]string{}
	queries := map[string]string{"user": `SELECT coalesce(nullif(display_name,''), username) FROM users`, "contact": `SELECT name FROM contacts`,
		"ci": `SELECT name FROM cis`, "file": `SELECT file_name FROM ticket_attachments`}
	for k, v := range t.Custom {
		fl := f.cfg().Field(k)
		if fl == nil || queries[fl.Type] == "" {
			continue
		}
		var name string
		if f.d.DB.QueryRow(ctx, queries[fl.Type]+` WHERE id::text=$1`, tc.Str(v)).Scan(&name) == nil {
			out[k] = name
		}
	}
	return out
}
