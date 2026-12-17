// Package tickets (lots L19-L21) : ticketing ITIL. Incidents, demandes et
// changements partagent un modèle commun : priorité calculée (impact × urgence),
// files de techniciens, SLA sur calendriers ouvrés belges, fil public / interne,
// pièces jointes, actions Régie tracées, incidents issus de la supervision,
// catalogue de demandes avec approbation, changements avec CAB.
package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "tickets", Order: 40, Register: register, Start: start})
}

type feature struct {
	d   *deps.Deps
	svc *Service
}

// Service : API Go du ticketing pour les autres fonctionnalités (portail,
// politique de mise à jour), via d.Service("tickets").
type Service struct {
	f *feature

	hookMu      sync.RWMutex
	changeHooks []func(ctx context.Context, changeID, status string)
}

var shared *Service

func get(d *deps.Deps) *feature {
	if shared == nil {
		f := &feature{d: d}
		shared = &Service{f: f}
		f.svc = shared
	}
	return shared.f
}

// Statuts.
var (
	StatusesIR     = []string{"new", "pending_approval", "in_progress", "waiting_requester", "waiting_third", "resolved", "closed", "rejected"}
	StatusesChange = []string{"draft", "assessment", "approved", "rejected", "in_progress", "review", "closed", "cancelled"}
	pausedStatuses = []string{"pending_approval", "waiting_requester", "waiting_third"}
	doneStatuses   = []string{"resolved", "closed", "rejected", "cancelled"}
)

// IsOpen : le ticket demande encore une action.
func IsOpen(status string) bool { return !slices.Contains(doneStatuses, status) }

var statusLabels = map[string]string{
	"new": "Nouveau", "pending_approval": "En attente d'approbation", "in_progress": "En cours", "waiting_requester": "En attente du demandeur",
	"waiting_third": "En attente d'un tiers", "resolved": "Résolu", "closed": "Clos", "rejected": "Refusé", "draft": "Brouillon",
	"assessment": "En évaluation (CAB)", "approved": "Approuvé", "review": "Revue post-implémentation", "cancelled": "Annulé",
}

// StatusLabel : libellé français d'un statut.
func StatusLabel(s string) string {
	if l, ok := statusLabels[s]; ok {
		return l
	}
	return s
}

var typePrefix = map[string]string{"incident": "INC", "request": "DEM", "change": "CHG"}
var typeSeq = map[string]string{"incident": "ticket_inc_seq", "request": "ticket_dem_seq", "change": "ticket_chg_seq"}
var typeLabel = map[string]string{"incident": "Incident", "request": "Demande", "change": "Changement"}

// Settings : réglages du ticketing.
type Settings struct {
	AutoCloseDays int       `json:"auto_close_days"`
	Matrix        [3][3]int `json:"matrix"` // [impact-1][urgence-1] → priorité 1..4
	Categories    []string  `json:"categories"`
	WarnPct       int       `json:"warn_pct"`
	DefaultQueue  string    `json:"default_queue_id"`
}

func defaultSettings() Settings {
	return Settings{AutoCloseDays: 7, Matrix: [3][3]int{{1, 2, 3}, {2, 3, 4}, {3, 4, 4}}, WarnPct: 80,
		Categories: []string{"Matériel", "Logiciel", "Réseau", "Messagerie", "Impression", "Accès et comptes", "Sécurité", "Autre"}}
}

func (f *feature) settings(ctx context.Context) Settings {
	s := defaultSettings()
	_, _ = core.GetSetting(ctx, f.d.DB, "tickets", &s)
	if s.WarnPct <= 0 || s.WarnPct >= 100 {
		s.WarnPct = 80
	}
	s.Categories = core.NonNil(s.Categories)
	return s
}

func priorityFrom(m [3][3]int, impact, urgency int) int {
	if impact < 1 || impact > 3 || urgency < 1 || urgency > 3 {
		return 3
	}
	p := m[impact-1][urgency-1]
	if p < 1 || p > 4 {
		return 3
	}
	return p
}

func register(r chi.Router, d *deps.Deps) {
	f := get(d)
	d.Provide("tickets", f.svc)
	monitoring.OnAlert(f.onAlert)
	publishEvent = d.Publish
	d.Subscribe(f.onAlertNote)

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("tickets.read"))
		r.Get("/api/tickets", f.list)
		r.Get("/api/tickets/stats", f.stats)
		r.Get("/api/tickets/settings", f.getSettings)
		r.Get("/api/tickets/queues", f.listQueues)
		r.Get("/api/tickets/sla", f.getSLA)
		r.Get("/api/tickets/catalog", f.listCatalog)
		r.Get("/api/tickets/catalog/{id}", f.getCatalogItem)
		r.Get("/api/tickets/{id}", f.getTicket)
		r.Get("/api/tickets/{id}/attachments/{aid}", f.downloadAttachment)
		r.Get("/api/approvals/mine", f.myApprovals)
		r.Get("/api/changes/calendar", f.calendar)
		r.Get("/api/changes/templates", f.listTemplates)
		r.Get("/api/changes/freezes", f.listFreezes)
		r.Get("/api/changes/settings", f.getCABSettings)
		r.Get("/api/changes/{id}/conflicts", f.conflicts)
		r.Get("/api/ticket-users", f.users)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("tickets.write"))
		r.Post("/api/tickets", f.create)
		r.Put("/api/tickets/{id}", f.update)
		r.Post("/api/tickets/{id}/comments", f.comment)
		r.Post("/api/tickets/{id}/attachments", f.uploadAttachment)
		r.Post("/api/tickets/{id}/cis", f.addCIs)
		r.Delete("/api/tickets/{id}/cis/{ci}", f.removeCI)
		r.Post("/api/tickets/{id}/links", f.addLink)
		r.Delete("/api/tickets/{id}/links/{other}", f.removeLink)
		r.Post("/api/tickets/{id}/actions", f.addAction)
		r.Post("/api/tickets/{id}/tasks", f.addTask)
		r.Put("/api/tickets/{id}/tasks/{task}", f.updateTask)
		r.Post("/api/tickets/{id}/change", f.changeFromIncident)
		r.Post("/api/tickets/catalog/{id}/order", f.orderFromConsole)
		r.Post("/api/changes/from-template", f.fromTemplate)
		r.Post("/api/changes/{id}/submit", f.submitChange)
		r.Post("/api/changes/{id}/impact", f.refreshImpact)
		r.Post("/api/tickets/{id}/approvals/decision", f.decideRequest)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("changes.approve"))
		r.Post("/api/changes/{id}/decision", f.decideChange)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/tickets/settings", f.putSettings)
		r.Post("/api/tickets/queues", f.saveQueue)
		r.Put("/api/tickets/queues/{id}", f.saveQueue)
		r.Delete("/api/tickets/queues/{id}", f.deleteQueue)
		r.Put("/api/tickets/sla", f.putSLA)
		r.Post("/api/tickets/calendars", f.saveCalendar)
		r.Put("/api/tickets/calendars/{id}", f.saveCalendar)
		r.Delete("/api/tickets/calendars/{id}", f.deleteCalendar)
		r.Post("/api/tickets/catalog", f.saveCatalogItem)
		r.Put("/api/tickets/catalog/{id}", f.saveCatalogItem)
		r.Delete("/api/tickets/catalog/{id}", f.deleteCatalogItem)
		r.Post("/api/changes/templates", f.saveTemplate)
		r.Put("/api/changes/templates/{id}", f.saveTemplate)
		r.Delete("/api/changes/templates/{id}", f.deleteTemplate)
		r.Post("/api/changes/freezes", f.saveFreeze)
		r.Put("/api/changes/freezes/{id}", f.saveFreeze)
		r.Delete("/api/changes/freezes/{id}", f.deleteFreeze)
		r.Put("/api/changes/settings", f.putCABSettings)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := get(d)
	d.Every(ctx, "tickets.sla", 30*time.Second, time.Minute, f.watchSLA)
	d.Every(ctx, "tickets.autoclose", 3*time.Minute, time.Hour, f.autoClose)
}

// ---------- Modèle ----------

// Ticket : incident, demande ou changement.
type Ticket struct {
	ID                 string          `json:"id"`
	Type               string          `json:"type"`
	Ref                string          `json:"ref"`
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	Status             string          `json:"status"`
	Impact             int             `json:"impact"`
	Urgency            int             `json:"urgency"`
	Priority           int             `json:"priority"`
	Category           string          `json:"category"`
	RequesterContactID *string         `json:"requester_contact_id"`
	RequesterName      string          `json:"requester_name"`
	RequesterEmail     *string         `json:"requester_email"`
	CreatedByName      string          `json:"created_by_name"`
	QueueID            *string         `json:"queue_id"`
	QueueName          *string         `json:"queue_name"`
	AssigneeID         *string         `json:"assignee_id"`
	AssigneeName       *string         `json:"assignee_name"`
	ParentID           *string         `json:"parent_id"`
	ParentRef          *string         `json:"parent_ref"`
	Source             string          `json:"source"`
	RespondDue         *time.Time      `json:"respond_due"`
	ResolveDue         *time.Time      `json:"resolve_due"`
	RespondedAt        *time.Time      `json:"responded_at"`
	ResolvedAt         *time.Time      `json:"resolved_at"`
	ClosedAt           *time.Time      `json:"closed_at"`
	PausedAt           *time.Time      `json:"paused_at"`
	PausedMinutes      int             `json:"paused_minutes"`
	RespondBreached    bool            `json:"respond_breached"`
	ResolveBreached    bool            `json:"resolve_breached"`
	Resolution         string          `json:"resolution"`
	CatalogItemID      *string         `json:"catalog_item_id"`
	CatalogItemName    *string         `json:"catalog_item_name"`
	FormData           map[string]any  `json:"form_data"`
	ApprovalState      string          `json:"approval_state"`
	ChangeType         string          `json:"change_type"`
	Justification      string          `json:"justification"`
	ImplPlan           string          `json:"impl_plan"`
	BackoutPlan        string          `json:"backout_plan"`
	TestPlan           string          `json:"test_plan"`
	Risk               string          `json:"risk"`
	PlannedStart       *time.Time      `json:"planned_start"`
	PlannedEnd         *time.Time      `json:"planned_end"`
	ImpactAnalysis     json.RawMessage `json:"impact_analysis"`
	Review             string          `json:"review"`
	ReviewResult       string          `json:"review_result"`
	FreezeOverride     bool            `json:"freeze_override"`
	AlertRuleID        *string         `json:"alert_rule_id"`
	AlertMachineID     *string         `json:"alert_machine_id"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	SLA                string          `json:"sla"`
	CICount            int             `json:"ci_count"`
}

const tCols = `t.id::text, t.type, t.ref, t.title, t.description, t.status, t.impact, t.urgency, t.priority, t.category,
	t.requester_contact_id::text, coalesce(ct.name, t.requester_name), ct.email, t.created_by_name, t.queue_id::text, q.name, t.assignee_id::text,
	coalesce(nullif(u.display_name,''), u.username), t.parent_id::text, pt.ref, t.source, t.respond_due, t.resolve_due, t.responded_at, t.resolved_at,
	t.closed_at, t.paused_at, t.paused_minutes, t.sla_respond_breached, t.sla_resolve_breached, t.resolution, t.catalog_item_id::text, ci.name,
	t.form_data, t.approval_state, t.change_type, t.justification, t.impl_plan, t.backout_plan, t.test_plan, t.risk, t.planned_start, t.planned_end,
	t.impact_analysis, t.review, t.review_result, t.freeze_override, t.alert_rule_id::text, t.alert_machine_id::text, t.created_at, t.updated_at,
	(SELECT count(*) FROM ticket_cis WHERE ticket_id=t.id)`

const tFrom = ` FROM tickets t LEFT JOIN contacts ct ON ct.id=t.requester_contact_id LEFT JOIN ticket_queues q ON q.id=t.queue_id
	LEFT JOIN users u ON u.id=t.assignee_id LEFT JOIN tickets pt ON pt.id=t.parent_id LEFT JOIN catalog_items ci ON ci.id=t.catalog_item_id`

func scanTicket(row pgx.Row, warnPct int) (Ticket, error) {
	var t Ticket
	var form, impact []byte
	err := row.Scan(&t.ID, &t.Type, &t.Ref, &t.Title, &t.Description, &t.Status, &t.Impact, &t.Urgency, &t.Priority, &t.Category,
		&t.RequesterContactID, &t.RequesterName, &t.RequesterEmail, &t.CreatedByName, &t.QueueID, &t.QueueName, &t.AssigneeID,
		&t.AssigneeName, &t.ParentID, &t.ParentRef, &t.Source, &t.RespondDue, &t.ResolveDue, &t.RespondedAt, &t.ResolvedAt,
		&t.ClosedAt, &t.PausedAt, &t.PausedMinutes, &t.RespondBreached, &t.ResolveBreached, &t.Resolution, &t.CatalogItemID, &t.CatalogItemName,
		&form, &t.ApprovalState, &t.ChangeType, &t.Justification, &t.ImplPlan, &t.BackoutPlan, &t.TestPlan, &t.Risk, &t.PlannedStart, &t.PlannedEnd,
		&impact, &t.Review, &t.ReviewResult, &t.FreezeOverride, &t.AlertRuleID, &t.AlertMachineID, &t.CreatedAt, &t.UpdatedAt, &t.CICount)
	if err != nil {
		return t, err
	}
	_ = json.Unmarshal(form, &t.FormData)
	t.FormData = core.NonNilMap(t.FormData)
	if len(impact) > 0 {
		t.ImpactAnalysis = impact
	}
	t.SLA = slaState(&t, warnPct)
	return t, nil
}

// scopeSQL : un technicien limité à des groupes ne voit pas les tickets portant
// sur une machine hors de son périmètre (sauf s'il en est l'assigné).
func scopeSQL(p *rbac.Principal, args *[]any) string {
	if p.Unrestricted() {
		return "TRUE"
	}
	s := p.Scope("m.group_id", args)
	*args = append(*args, p.UserID)
	return fmt.Sprintf(`(t.assignee_id::text = $%d OR NOT EXISTS (SELECT 1 FROM ticket_cis tc JOIN cis c ON c.id=tc.ci_id
		JOIN machines m ON m.id=c.machine_id WHERE tc.ticket_id=t.id AND NOT coalesce(%s, false)))`, len(*args), s)
}

func (f *feature) load(ctx context.Context, p *rbac.Principal, id string) (Ticket, error) {
	args := []any{id}
	scope := "TRUE"
	if p != nil {
		scope = scopeSQL(p, &args)
	}
	t, err := scanTicket(f.d.DB.QueryRow(ctx, `SELECT `+tCols+tFrom+` WHERE (t.id::text=$1 OR t.ref=upper($1)) AND `+scope, args...), f.settings(ctx).WarnPct)
	if core.IsNoRows(err) {
		return t, core.ErrNotFound("Ticket introuvable")
	}
	return t, err
}

// ---------- Liste ----------

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	q := r.URL.Query()
	args := []any{}
	conds := []string{scopeSQL(p, &args)}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args))))
	}
	if v := q.Get("type"); v != "" {
		add("t.type = ANY(string_to_array($?, ','))", v)
	}
	switch v := q.Get("status"); v {
	case "", "open":
		conds = append(conds, "t.status NOT IN ('resolved','closed','rejected','cancelled')")
	case "all":
	case "done":
		conds = append(conds, "t.status IN ('resolved','closed','rejected','cancelled')")
	default:
		add("t.status = ANY(string_to_array($?, ','))", v)
	}
	switch v := q.Get("assignee"); v {
	case "":
	case "me":
		add("t.assignee_id::text = $?", p.UserID)
	case "none":
		conds = append(conds, "t.assignee_id IS NULL")
	default:
		add("t.assignee_id::text = $?", v)
	}
	if v := q.Get("queue_id"); v != "" {
		add("t.queue_id::text = $?", v)
	}
	if v := q.Get("priority"); v != "" {
		add("t.priority = $?", v)
	}
	if v := q.Get("requester_id"); v != "" {
		add("t.requester_contact_id::text = $?", v)
	}
	if v := q.Get("ci_id"); v != "" {
		add("EXISTS (SELECT 1 FROM ticket_cis x WHERE x.ticket_id=t.id AND x.ci_id::text=$?)", v)
	}
	if v := q.Get("machine_id"); v != "" {
		if err := rbac.CheckMachine(ctx, f.d.DB, p, v); err != nil {
			core.Fail(w, r, err)
			return
		}
		add("EXISTS (SELECT 1 FROM ticket_cis x JOIN cis c ON c.id=x.ci_id WHERE x.ticket_id=t.id AND c.machine_id::text=$?)", v)
	}
	if q.Get("sla") == "breached" {
		conds = append(conds, "(t.sla_respond_breached OR t.sla_resolve_breached)")
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		add("(t.ref ILIKE $? OR t.title ILIKE $? OR t.description ILIKE $? OR ct.name ILIKE $? OR t.requester_name ILIKE $?)", core.LikePattern(v))
	}
	where := strings.Join(conds, " AND ")
	page := core.ParsePage(r)
	var total int
	if err := f.d.DB.QueryRow(ctx, `SELECT count(*)`+tFrom+` WHERE `+where, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	order := map[string]string{"priority": "t.priority", "created_at": "t.created_at", "updated_at": "t.updated_at", "ref": "t.ref",
		"due": "t.resolve_due", "status": "t.status", "title": "lower(t.title)", "planned_start": "t.planned_start"}[q.Get("sort")]
	if order == "" {
		order = "t.created_at"
	}
	dir := "DESC"
	if q.Get("dir") == "asc" {
		dir = "ASC"
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := f.d.DB.Query(ctx, `SELECT `+tCols+tFrom+` WHERE `+where+` ORDER BY `+order+` `+dir+` NULLS LAST, t.created_at DESC`+
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	warn := f.settings(ctx).WarnPct
	items := []Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows, warn)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		items = append(items, t)
	}
	core.OK(w, core.NewPaged(items, total, page))
}

func (f *feature) stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	args := []any{}
	scope := scopeSQL(p, &args)
	args = append(args, p.UserID)
	me := len(args)
	out := map[string]int{}
	var inc, req, chg, unassigned, mine, breached, waiting int
	_ = f.d.DB.QueryRow(ctx, fmt.Sprintf(`SELECT
		count(*) FILTER (WHERE t.type='incident'), count(*) FILTER (WHERE t.type='request'), count(*) FILTER (WHERE t.type='change'),
		count(*) FILTER (WHERE t.assignee_id IS NULL AND t.type<>'change'), count(*) FILTER (WHERE t.assignee_id::text=$%d),
		count(*) FILTER (WHERE t.sla_respond_breached OR t.sla_resolve_breached), count(*) FILTER (WHERE t.status IN ('waiting_requester','waiting_third'))
		`+tFrom+` WHERE t.status NOT IN ('resolved','closed','rejected','cancelled') AND `+scope, me), args...).Scan(&inc, &req, &chg, &unassigned, &mine, &breached, &waiting)
	var approvals int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_approvals a JOIN tickets t ON t.id=a.ticket_id WHERE a.approver_id::text=$1 AND a.decision='pending'
		AND t.status IN ('pending_approval','assessment')`, p.UserID).Scan(&approvals)
	var resolvedWeek int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE resolved_at > now() - interval '7 days'`).Scan(&resolvedWeek)
	out["incidents"], out["requests"], out["changes"], out["unassigned"], out["mine"] = inc, req, chg, unassigned, mine
	out["breached"], out["waiting"], out["my_approvals"], out["resolved_week"] = breached, waiting, approvals, resolvedWeek
	core.OK(w, out)
}

// ---------- Fiche ----------

func (f *feature) getTicket(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	t, err := f.load(ctx, p, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"ticket": t}
	out["cis"] = f.ticketCIs(ctx, t.ID)
	out["comments"] = f.comments(ctx, t.ID, true)
	out["attachments"] = f.attachments(ctx, t.ID, true)
	out["links"] = f.links(ctx, t.ID)
	out["actions"] = f.actions(ctx, t.ID)
	out["tasks"] = f.tasks(ctx, t.ID)
	out["approvals"] = f.approvals(ctx, t.ID)
	children := []map[string]any{}
	if rows, err := f.d.DB.Query(ctx, `SELECT id::text, ref, title, status FROM tickets WHERE parent_id=$1 ORDER BY created_at`, t.ID); err == nil {
		for rows.Next() {
			var id, ref, title, status string
			if rows.Scan(&id, &ref, &title, &status) == nil {
				children = append(children, map[string]any{"id": id, "ref": ref, "title": title, "status": status})
			}
		}
		rows.Close()
	}
	out["children"] = children
	if t.Type == "change" {
		out["conflicts"] = f.changeConflicts(ctx, t)
		out["freezes"] = f.freezesOverlapping(ctx, t.PlannedStart, t.PlannedEnd)
	}
	core.OK(w, out)
}

// TicketCI : CI lié à un ticket.
type TicketCI struct {
	ID        string  `json:"id"`
	Ref       string  `json:"ref"`
	Name      string  `json:"name"`
	ClassID   string  `json:"class_id"`
	Class     string  `json:"class_label"`
	MachineID *string `json:"machine_id"`
	Online    *bool   `json:"online"`
	OS        *string `json:"os"`
	Crit      string  `json:"criticality"`
}

func (f *feature) ticketCIs(ctx context.Context, ticketID string) []TicketCI {
	out := []TicketCI{}
	rows, err := f.d.DB.Query(ctx, `SELECT c.id::text, c.number, c.name, c.class_id, k.label, c.machine_id::text, m.online, m.os, c.criticality
		FROM ticket_cis tc JOIN cis c ON c.id=tc.ci_id JOIN cmdb_classes k ON k.id=c.class_id LEFT JOIN machines m ON m.id=c.machine_id
		WHERE tc.ticket_id=$1 ORDER BY c.name`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c TicketCI
		var n int64
		if rows.Scan(&c.ID, &n, &c.Name, &c.ClassID, &c.Class, &c.MachineID, &c.Online, &c.OS, &c.Crit) == nil {
			c.Ref = cmdb.Ref(n)
			out = append(out, c)
		}
	}
	return out
}

// Comment : entrée du fil.
type Comment struct {
	ID         int64           `json:"id"`
	TS         time.Time       `json:"ts"`
	AuthorName string          `json:"author_name"`
	FromUser   bool            `json:"from_user"` // technicien (sinon demandeur)
	Kind       string          `json:"kind"`
	Body       string          `json:"body"`
	Data       json.RawMessage `json:"data,omitempty"`
}

func (f *feature) comments(ctx context.Context, ticketID string, internal bool) []Comment {
	out := []Comment{}
	q := `SELECT id, ts, author_name, author_user_id IS NOT NULL, kind, body, data FROM ticket_comments WHERE ticket_id=$1`
	if !internal {
		q += ` AND kind IN ('public','system')`
	}
	rows, err := f.d.DB.Query(ctx, q+` ORDER BY ts, id`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var c Comment
		var data []byte
		if rows.Scan(&c.ID, &c.TS, &c.AuthorName, &c.FromUser, &c.Kind, &c.Body, &data) == nil {
			if len(data) > 0 && internal {
				c.Data = data
			}
			out = append(out, c)
		}
	}
	return out
}

func (f *feature) links(ctx context.Context, ticketID string) []map[string]any {
	out := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT o.id::text, o.ref, o.type, o.title, o.status, l.kind FROM ticket_links l
		JOIN tickets o ON o.id = CASE WHEN l.a=$1 THEN l.b ELSE l.a END WHERE l.a=$1 OR l.b=$1 ORDER BY o.created_at`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, ref, typ, title, status, kind string
		if rows.Scan(&id, &ref, &typ, &title, &status, &kind) == nil {
			out = append(out, map[string]any{"id": id, "ref": ref, "type": typ, "title": title, "status": status, "kind": kind})
		}
	}
	return out
}

func (f *feature) actions(ctx context.Context, ticketID string) []map[string]any {
	out := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT a.id::text, a.kind, a.job_id::text, j.status, a.machine_id::text, m.hostname, a.label, a.created_by, a.created_at
		FROM ticket_actions a LEFT JOIN jobs j ON j.id=a.job_id LEFT JOIN machines m ON m.id=a.machine_id WHERE a.ticket_id=$1 ORDER BY a.created_at DESC`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, label, by string
		var job, jstatus, mid, host *string
		var ts time.Time
		if rows.Scan(&id, &kind, &job, &jstatus, &mid, &host, &label, &by, &ts) == nil {
			out = append(out, map[string]any{"id": id, "kind": kind, "job_id": job, "job_status": jstatus, "machine_id": mid, "hostname": host,
				"label": label, "created_by": by, "created_at": ts})
		}
	}
	return out
}

// ---------- Création ----------

// CreateInput : création d'un ticket (console, portail, alertes, politiques).
type CreateInput struct {
	Type               string         `json:"type"`
	Title              string         `json:"title"`
	Description        string         `json:"description"`
	Impact             int            `json:"impact"`
	Urgency            int            `json:"urgency"`
	Category           string         `json:"category"`
	RequesterContactID *string        `json:"requester_contact_id"`
	RequesterName      string         `json:"requester_name"`
	QueueID            *string        `json:"queue_id"`
	AssigneeID         *string        `json:"assignee_id"`
	ParentID           *string        `json:"parent_id"`
	CIIDs              []string       `json:"ci_ids"`
	MachineIDs         []string       `json:"machine_ids"`
	ChangeType         string         `json:"change_type"`
	Justification      string         `json:"justification"`
	ImplPlan           string         `json:"impl_plan"`
	BackoutPlan        string         `json:"backout_plan"`
	TestPlan           string         `json:"test_plan"`
	Risk               string         `json:"risk"`
	PlannedStart       *time.Time     `json:"planned_start"`
	PlannedEnd         *time.Time     `json:"planned_end"`
	FormData           map[string]any `json:"form_data"`

	// Renseignés par le serveur uniquement.
	Priority       int            `json:"-"`
	Source         string         `json:"-"`
	CatalogItemID  string         `json:"-"`
	TemplateID     string         `json:"-"`
	AlertRuleID    string         `json:"-"`
	AlertMachineID string         `json:"-"`
	Status         string         `json:"-"`
	ApprovalState  string         `json:"-"`
	AuthorContact  string         `json:"-"` // demandeur connecté au portail
	Tasks          []TaskTemplate `json:"-"`
}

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
	in.Source = "console"
	if in.Type == "change" && in.ChangeType == "standard" {
		core.Fail(w, r, core.ErrBadRequest("Un changement standard se crée à partir d'un modèle"))
		return
	}
	t, err := f.svc.Create(ctx, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, t)
}

// Create enregistre un ticket et déclenche SLA, notifications et audit.
func (s *Service) Create(ctx context.Context, in CreateInput) (Ticket, error) {
	f := s.f
	in.Title = strings.TrimSpace(in.Title)
	if _, ok := typePrefix[in.Type]; !ok {
		return Ticket{}, core.ErrBadRequest("Type de ticket inconnu")
	}
	if in.Title == "" {
		return Ticket{}, core.ErrBadRequest("Le titre est obligatoire")
	}
	if len(in.Title) > 300 {
		in.Title = in.Title[:300]
	}
	st := f.settings(ctx)
	if in.Impact < 1 || in.Impact > 3 {
		in.Impact = 2
	}
	if in.Urgency < 1 || in.Urgency > 3 {
		in.Urgency = 2
	}
	priority := in.Priority
	if priority < 1 || priority > 4 {
		priority = priorityFrom(st.Matrix, in.Impact, in.Urgency)
	}
	status := in.Status
	if status == "" {
		status = "new"
		if in.Type == "change" {
			status = "draft"
		}
	}
	if in.Type == "change" {
		if in.ChangeType == "" {
			in.ChangeType = "normal"
		}
		if !slices.Contains([]string{"standard", "normal", "emergency"}, in.ChangeType) {
			return Ticket{}, core.ErrBadRequest("Type de changement inconnu")
		}
		if in.Risk == "" {
			in.Risk = "medium"
		}
		if in.PlannedStart != nil && in.PlannedEnd != nil && !in.PlannedEnd.After(*in.PlannedStart) {
			return Ticket{}, core.ErrBadRequest("La fin prévue doit suivre le début")
		}
	} else {
		in.ChangeType = ""
	}
	if in.QueueID == nil || *in.QueueID == "" {
		if st.DefaultQueue != "" {
			in.QueueID = &st.DefaultQueue
		} else {
			var q string
			if f.d.DB.QueryRow(ctx, `SELECT id::text FROM ticket_queues ORDER BY created_at LIMIT 1`).Scan(&q) == nil {
				in.QueueID = &q
			}
		}
	}
	actor := core.ActorFrom(ctx)
	var userID any
	if actor.UserID != "" {
		userID = actor.UserID
	}
	createdBy := actor.Username
	if in.AuthorContact != "" {
		createdBy = in.RequesterName
	}
	form, _ := json.Marshal(core.NonNilMap(in.FormData))
	approval := in.ApprovalState
	if approval == "" {
		approval = "none"
	}
	nul := func(s *string) any {
		if s == nil || *s == "" {
			return nil
		}
		return *s
	}
	nulS := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	// Machines → CI (créés au besoin).
	ciIDs := append([]string{}, in.CIIDs...)
	if svc, ok := f.d.Service("cmdb").(*cmdb.Service); ok && len(in.MachineIDs) > 0 {
		ids, err := svc.CIsOfMachines(ctx, in.MachineIDs)
		if err != nil {
			return Ticket{}, err
		}
		ciIDs = append(ciIDs, ids...)
	}
	var id string
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval('`+typeSeq[in.Type]+`')`).Scan(&seq); err != nil {
			return err
		}
		ref := fmt.Sprintf("%s-%06d", typePrefix[in.Type], seq)
		if err := tx.QueryRow(ctx, `INSERT INTO tickets(type, ref, title, description, status, impact, urgency, priority, category,
			requester_contact_id, requester_name, created_by_user, created_by_name, queue_id, assignee_id, parent_id, source,
			alert_rule_id, alert_machine_id, catalog_item_id, form_data, approval_state, change_type, justification, impl_plan, backout_plan,
			test_plan, risk, planned_start, planned_end, template_id, paused_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29,$30,$31,
			  CASE WHEN $5 = ANY($32::text[]) THEN now() END) RETURNING id::text`,
			in.Type, ref, in.Title, strings.TrimSpace(in.Description), status, in.Impact, in.Urgency, priority, strings.TrimSpace(in.Category),
			nul(in.RequesterContactID), strings.TrimSpace(in.RequesterName), userID, createdBy, nul(in.QueueID), nul(in.AssigneeID), nul(in.ParentID), in.Source,
			nulS(in.AlertRuleID), nulS(in.AlertMachineID), nulS(in.CatalogItemID), form, approval, in.ChangeType, in.Justification, in.ImplPlan, in.BackoutPlan,
			in.TestPlan, in.Risk, in.PlannedStart, in.PlannedEnd, nulS(in.TemplateID), pausedStatuses).Scan(&id); err != nil {
			return err
		}
		for _, c := range ciIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_cis(ticket_id, ci_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, c); err != nil {
				return err
			}
		}
		for i, tt := range in.Tasks {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_tasks(ticket_id, title, queue_id, position) VALUES ($1,$2,$3,$4)`, id, tt.Title, nul(tt.QueueID), i); err != nil {
				return err
			}
		}
		if in.ParentID != nil && *in.ParentID != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_comments(ticket_id, kind, body) VALUES ($1,'system',$2)`, *in.ParentID,
				"Incident enfant rattaché : "+ref); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Ticket{}, err
	}
	// Échéances SLA.
	if in.Type != "change" {
		created := time.Now()
		if r1, r2, err := f.computeDues(ctx, in.Type, priority, created, 0); err == nil && r1 != nil {
			_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET respond_due=$2, resolve_due=$3 WHERE id=$1`, id, r1, r2)
		}
	}
	if in.AssigneeID != nil && *in.AssigneeID != "" && actor.UserID != "" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET responded_at=now() WHERE id=$1`, id)
	}
	t, err := f.load(ctx, nil, id)
	if err != nil {
		return t, err
	}
	if err := f.d.Audit.Record(ctx, "ticket.create", t.Ref+" "+t.Title, firstMachine(ctx, f, id), map[string]any{"type": t.Type, "priority": t.Priority, "source": t.Source}); err != nil {
		return t, err
	}
	go f.notifyCreated(context.WithoutCancel(ctx), t)
	f.d.Publish(ctx, "ticket.created", map[string]any{"ticket": t})
	return t, nil
}

// firstMachine : machine du premier CI lié (pour le journal d'audit).
func firstMachine(ctx context.Context, f *feature, ticketID string) string {
	var m string
	_ = f.d.DB.QueryRow(ctx, `SELECT c.machine_id::text FROM ticket_cis tc JOIN cis c ON c.id=tc.ci_id WHERE tc.ticket_id=$1 AND c.machine_id IS NOT NULL LIMIT 1`, ticketID).Scan(&m)
	return m
}

// ---------- Mise à jour ----------

// UpdateInput : champs modifiables (nil = inchangé).
type UpdateInput struct {
	Title          *string    `json:"title"`
	Description    *string    `json:"description"`
	Status         *string    `json:"status"`
	Impact         *int       `json:"impact"`
	Urgency        *int       `json:"urgency"`
	Category       *string    `json:"category"`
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
}

func (f *feature) update(w http.ResponseWriter, r *http.Request) {
	var in UpdateInput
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
	if in.AssigneeID != nil && *in.AssigneeID != "" && *in.AssigneeID != p.UserID && !p.Can("tickets.assign") {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : tickets.assign"))
		return
	}
	if err := f.svc.Update(ctx, t, in); err != nil {
		core.Fail(w, r, err)
		return
	}
	nt, err := f.load(ctx, p, t.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, nt)
}

func allowedStatus(t Ticket, to string) error {
	list := StatusesIR
	if t.Type == "change" {
		list = StatusesChange
	}
	if !slices.Contains(list, to) {
		return core.ErrBadRequest("Statut inconnu pour ce type de ticket : " + to)
	}
	if t.Type == "change" {
		// Les étapes d'approbation passent par la soumission au CAB.
		switch to {
		case "assessment":
			return core.ErrBadRequest("Utilisez « Soumettre au CAB »")
		case "approved", "rejected":
			if t.Status != "approved" && t.Status != "rejected" {
				return core.ErrBadRequest("La décision appartient au CAB")
			}
		case "in_progress":
			if t.Status != "approved" && t.Status != "review" {
				return core.ErrBadRequest("Le changement doit d'abord être approuvé")
			}
		case "review":
			if t.Status != "in_progress" {
				return core.ErrBadRequest("La revue suit la mise en œuvre")
			}
		case "closed":
			if t.ChangeType != "standard" && t.Status != "review" && t.Status != "rejected" {
				return core.ErrBadRequest("Un changement se clôt après sa revue post-implémentation")
			}
		}
		return nil
	}
	if to == "pending_approval" && t.Status != "pending_approval" {
		return core.ErrBadRequest("La mise en approbation est automatique (catalogue)")
	}
	if t.Status == "pending_approval" && to != "rejected" && to != "pending_approval" {
		return core.ErrBadRequest("La demande attend son approbation")
	}
	return nil
}

// Update applique une modification (exposé : portail, politiques).
func (s *Service) Update(ctx context.Context, t Ticket, in UpdateInput) error {
	f := s.f
	st := f.settings(ctx)
	sets := []string{}
	args := []any{t.ID}
	set := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	var notes []string
	str := func(field, label string, p *string, cur string) {
		if p != nil && *p != cur {
			set(field, strings.TrimSpace(*p))
			if label != "" {
				notes = append(notes, label+" modifié")
			}
		}
	}
	str("title", "Titre", in.Title, t.Title)
	str("description", "", in.Description, t.Description)
	str("category", "Catégorie", in.Category, t.Category)
	str("resolution", "", in.Resolution, t.Resolution)
	str("justification", "", in.Justification, t.Justification)
	str("impl_plan", "", in.ImplPlan, t.ImplPlan)
	str("backout_plan", "", in.BackoutPlan, t.BackoutPlan)
	str("test_plan", "", in.TestPlan, t.TestPlan)
	str("review", "", in.Review, t.Review)
	if in.Risk != nil && *in.Risk != t.Risk {
		if !slices.Contains([]string{"low", "medium", "high"}, *in.Risk) {
			return core.ErrBadRequest("Risque inconnu")
		}
		set("risk", *in.Risk)
	}
	if in.ReviewResult != nil && *in.ReviewResult != t.ReviewResult {
		if !slices.Contains([]string{"", "success", "partial", "failed"}, *in.ReviewResult) {
			return core.ErrBadRequest("Résultat de revue inconnu")
		}
		set("review_result", *in.ReviewResult)
	}
	if in.FreezeOverride != nil {
		set("freeze_override", *in.FreezeOverride)
	}
	if in.ClearWindow {
		set("planned_start", nil)
		set("planned_end", nil)
	} else if in.PlannedStart != nil || in.PlannedEnd != nil {
		ps, pe := t.PlannedStart, t.PlannedEnd
		if in.PlannedStart != nil {
			ps = in.PlannedStart
		}
		if in.PlannedEnd != nil {
			pe = in.PlannedEnd
		}
		if ps != nil && pe != nil && !pe.After(*ps) {
			return core.ErrBadRequest("La fin prévue doit suivre le début")
		}
		if t.Type == "change" && (t.Status == "assessment" || t.Status == "approved") && t.ChangeType != "standard" {
			notes = append(notes, "Fenêtre modifiée après soumission")
		}
		set("planned_start", ps)
		set("planned_end", pe)
		notes = append(notes, "Fenêtre prévue : "+fmtWindow(ps, pe))
	}
	newPriority := t.Priority
	if in.Impact != nil || in.Urgency != nil {
		imp, urg := t.Impact, t.Urgency
		if in.Impact != nil {
			imp = *in.Impact
		}
		if in.Urgency != nil {
			urg = *in.Urgency
		}
		if imp < 1 || imp > 3 || urg < 1 || urg > 3 {
			return core.ErrBadRequest("Impact et urgence vont de 1 (élevé) à 3 (faible)")
		}
		set("impact", imp)
		set("urgency", urg)
		newPriority = priorityFrom(st.Matrix, imp, urg)
		if newPriority != t.Priority {
			set("priority", newPriority)
			notes = append(notes, fmt.Sprintf("Priorité P%d → P%d", t.Priority, newPriority))
		}
	}
	if in.QueueID != nil && ptr(in.QueueID) != ptr(t.QueueID) {
		set("queue_id", nullStr(*in.QueueID))
		notes = append(notes, "File modifiée")
	}
	assigned := false
	if in.AssigneeID != nil && *in.AssigneeID != ptr(t.AssigneeID) {
		set("assignee_id", nullStr(*in.AssigneeID))
		var name string
		_ = f.d.DB.QueryRow(ctx, `SELECT coalesce(nullif(display_name,''), username) FROM users WHERE id::text=$1`, *in.AssigneeID).Scan(&name)
		if name == "" {
			notes = append(notes, "Ticket désassigné")
		} else {
			notes = append(notes, "Assigné à "+name)
			assigned = true
		}
	}
	if in.ParentID != nil && *in.ParentID != ptr(t.ParentID) {
		if *in.ParentID == t.ID {
			return core.ErrBadRequest("Un ticket ne peut pas être son propre parent")
		}
		set("parent_id", nullStr(*in.ParentID))
		notes = append(notes, "Incident parent modifié")
	}
	if in.RequesterID != nil && *in.RequesterID != ptr(t.RequesterContactID) {
		set("requester_contact_id", nullStr(*in.RequesterID))
		notes = append(notes, "Demandeur modifié")
	}
	statusChanged := false
	newStatus := t.Status
	if in.Status != nil && *in.Status != t.Status {
		if err := allowedStatus(t, *in.Status); err != nil {
			return err
		}
		newStatus = *in.Status
		statusChanged = true
		if newStatus == "resolved" && t.Type != "change" {
			res := t.Resolution
			if in.Resolution != nil {
				res = *in.Resolution
			}
			if strings.TrimSpace(res) == "" {
				return core.ErrBadRequest("Indiquez la résolution")
			}
			var open int
			_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_tasks WHERE ticket_id=$1 AND status='open'`, t.ID).Scan(&open)
			if open > 0 {
				return core.ErrBadRequest(fmt.Sprintf("%d tâche(s) encore ouverte(s)", open))
			}
		}
		if newStatus == "closed" && t.Type == "change" && t.ChangeType != "standard" && t.Status == "review" {
			rr := t.ReviewResult
			if in.ReviewResult != nil {
				rr = *in.ReviewResult
			}
			rv := t.Review
			if in.Review != nil {
				rv = *in.Review
			}
			if rr == "" || strings.TrimSpace(rv) == "" {
				return core.ErrBadRequest("Renseignez la revue post-implémentation et son résultat avant de clore")
			}
		}
		set("status", newStatus)
		notes = append(notes, "Statut : "+StatusLabel(t.Status)+" → "+StatusLabel(newStatus))
		switch newStatus {
		case "resolved":
			set("resolved_at", time.Now())
		case "closed":
			set("closed_at", time.Now())
			if t.ResolvedAt == nil {
				set("resolved_at", time.Now())
			}
		case "in_progress", "new":
			if t.Status == "resolved" || t.Status == "closed" {
				set("resolved_at", nil)
				set("closed_at", nil)
				notes = append(notes, "Ticket rouvert")
			}
		}
	}
	// SLA : pause / reprise, prise en charge, recalcul des échéances.
	paused := t.PausedMinutes
	wasPaused := t.PausedAt != nil
	willPause := slices.Contains(pausedStatuses, newStatus)
	if t.Type != "change" {
		if wasPaused && !willPause {
			paused += f.pausedBusinessMinutes(ctx, t.Type, t.Priority, *t.PausedAt)
			set("paused_at", nil)
			set("paused_minutes", paused)
		} else if !wasPaused && willPause {
			set("paused_at", time.Now())
		}
		if (newPriority != t.Priority || paused != t.PausedMinutes) && t.ResolveDue != nil {
			if r1, r2, err := f.computeDues(ctx, t.Type, newPriority, t.CreatedAt, paused); err == nil && r1 != nil {
				set("respond_due", r1)
				set("resolve_due", r2)
			}
		}
		if t.RespondedAt == nil && core.ActorFrom(ctx).UserID != "" && (assigned || newStatus == "in_progress") {
			set("responded_at", time.Now())
		}
	}
	if len(sets) == 0 && in.Note == "" {
		return nil
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if len(sets) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE tickets SET `+strings.Join(sets, ", ")+`, updated_at=now() WHERE id=$1`, args...); err != nil {
				return err
			}
		}
		if len(notes) > 0 {
			if err := addComment(ctx, tx, t.ID, "system", strings.Join(notes, " · "), "", nil); err != nil {
				return err
			}
		}
		if strings.TrimSpace(in.Note) != "" {
			return addComment(ctx, tx, t.ID, "internal", in.Note, "", nil)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := f.d.Audit.Record(ctx, "ticket.update", t.Ref, firstMachine(ctx, f, t.ID), map[string]any{"changes": notes}); err != nil {
		return err
	}
	if assigned {
		go f.notifyAssigned(context.WithoutCancel(ctx), t.ID)
	}
	if t2, err := f.load(ctx, nil, t.ID); err == nil && (len(notes) > 0 || statusChanged) {
		f.d.Publish(ctx, "ticket.updated", map[string]any{"ticket": t2, "changes": core.NonNil(notes)})
		if statusChanged {
			f.d.Publish(ctx, "ticket.status_changed", map[string]any{"ticket": t2, "from": t.Status, "to": newStatus})
		}
	}
	if statusChanged {
		if newStatus == "resolved" || newStatus == "rejected" {
			go f.notifyRequester(context.WithoutCancel(ctx), t.ID, "status")
		}
		if t.Type == "change" {
			s.fireChange(ctx, t.ID, newStatus)
		}
	}
	return nil
}

func fmtWindow(a, b *time.Time) string {
	f := func(t *time.Time) string {
		if t == nil {
			return "?"
		}
		return t.Local().Format("02/01/2006 15:04")
	}
	return f(a) + " → " + f(b)
}

func ptr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ---------- Fil ----------

type execer interface {
	Exec(context.Context, string, ...any) (pgconnTag, error)
}

func addComment(ctx context.Context, q execer, ticketID, kind, body, contactID string, data any) error {
	a := core.ActorFrom(ctx)
	var user, contact any
	if a.UserID != "" && contactID == "" {
		user = a.UserID
	}
	if contactID != "" {
		contact = contactID
	}
	var raw []byte
	if data != nil {
		raw, _ = json.Marshal(data)
	}
	name := a.Username
	if kind == "system" && user == nil && contact == nil {
		name = "Régie"
	}
	_, err := q.Exec(ctx, `INSERT INTO ticket_comments(ticket_id, author_user_id, author_contact_id, author_name, kind, body, data) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		ticketID, user, contact, name, kind, body, raw)
	if err == nil {
		_, err = q.Exec(ctx, `UPDATE tickets SET updated_at=now() WHERE id=$1`, ticketID)
	}
	if err == nil && (kind == "public" || kind == "internal") && publishEvent != nil {
		publishEvent(ctx, "ticket.commented", map[string]any{"ticket_id": ticketID, "kind": kind, "author": name, "body": body})
	}
	return err
}

// publishEvent : bus d'événements (1.5), installé à l'enregistrement.
var publishEvent func(ctx context.Context, event string, payload any)

// AddComment ajoute un message au fil (exposé).
func (s *Service) AddComment(ctx context.Context, ticketID, kind, body string, data any) error {
	return addComment(ctx, s.f.d.DB, ticketID, kind, body, "", data)
}

func (f *feature) comment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body     string `json:"body"`
		Internal bool   `json:"internal"`
		Status   string `json:"status"` // facultatif : changement de statut joint
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		core.Fail(w, r, core.ErrBadRequest("Message vide"))
		return
	}
	if len(in.Body) > 20000 {
		core.Fail(w, r, core.ErrBadRequest("Message trop long"))
		return
	}
	kind := "public"
	if in.Internal {
		kind = "internal"
	}
	if err := addComment(ctx, f.d.DB, t.ID, kind, in.Body, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	if kind == "public" && t.RespondedAt == nil && t.Type != "change" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET responded_at=now() WHERE id=$1 AND responded_at IS NULL`, t.ID)
	}
	if in.Status != "" && in.Status != t.Status {
		if err := f.svc.Update(ctx, t, UpdateInput{Status: &in.Status}); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(ctx, "ticket.comment", t.Ref, "", map[string]any{"internal": in.Internal})
	if kind == "public" {
		go f.notifyRequester(context.WithoutCancel(ctx), t.ID, "reply")
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- CI, liens, actions ----------

func (f *feature) addCIs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CIIDs      []string `json:"ci_ids"`
		MachineIDs []string `json:"machine_ids"`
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
	if err := rbac.CheckMachines(ctx, f.d.DB, p, in.MachineIDs); err != nil {
		core.Fail(w, r, err)
		return
	}
	ids := append([]string{}, in.CIIDs...)
	if svc, ok := f.d.Service("cmdb").(*cmdb.Service); ok && len(in.MachineIDs) > 0 {
		extra, err := svc.CIsOfMachines(ctx, in.MachineIDs)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		ids = append(ids, extra...)
	}
	names := []string{}
	for _, id := range ids {
		c, err := cmdb.LoadCI(ctx, f.d, p, id)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if tag, err := f.d.DB.Exec(ctx, `INSERT INTO ticket_cis(ticket_id, ci_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, t.ID, c.ID); err == nil && tag.RowsAffected() > 0 {
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		_ = addComment(ctx, f.d.DB, t.ID, "system", "CI ajouté(s) : "+strings.Join(names, ", "), "", nil)
	}
	core.OK(w, map[string]any{"added": len(names)})
}

func (f *feature) removeCI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var name string
	if err := f.d.DB.QueryRow(ctx, `DELETE FROM ticket_cis tc USING cis c WHERE c.id=tc.ci_id AND tc.ticket_id=$1 AND tc.ci_id::text=$2 RETURNING c.name`,
		t.ID, chi.URLParam(r, "ci")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", "CI retiré : "+name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// Link relie deux tickets (exposé).
func (s *Service) Link(ctx context.Context, a, b, kind string) error {
	if a == b {
		return core.ErrBadRequest("Un ticket ne peut pas être lié à lui-même")
	}
	if a > b {
		a, b = b, a
	}
	_, err := s.f.d.DB.Exec(ctx, `INSERT INTO ticket_links(a, b, kind) VALUES ($1,$2,$3) ON CONFLICT (a,b) DO UPDATE SET kind=EXCLUDED.kind`, a, b, kind)
	return err
}

func (f *feature) addLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Other string `json:"other"` // id ou référence
		Kind  string `json:"kind"`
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
	o, err := f.load(ctx, p, strings.TrimSpace(in.Other))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Kind == "" {
		in.Kind = "related"
	}
	if !slices.Contains([]string{"related", "fix", "failure"}, in.Kind) {
		core.Fail(w, r, core.ErrBadRequest("Type de lien inconnu"))
		return
	}
	if err := f.svc.Link(ctx, t.ID, o.ID, in.Kind); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", "Lié à "+o.Ref, "", nil)
	_ = addComment(ctx, f.d.DB, o.ID, "system", "Lié à "+t.Ref, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) removeLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	o := chi.URLParam(r, "other")
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM ticket_links WHERE (a=$1 AND b::text=$2) OR (b=$1 AND a::text=$2)`, t.ID, o); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

var actionLabels = map[string]string{"script": "Script", "deploy": "Déploiement", "config": "Configuration", "remote": "Prise de main",
	"patch": "Mises à jour", "terminal": "Terminal", "other": "Action"}

// addAction rattache au ticket une action Régie lancée depuis la fiche (job ou prise de main).
func (f *feature) addAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind      string `json:"kind"`
		JobID     string `json:"job_id"`
		MachineID string `json:"machine_id"`
		Label     string `json:"label"`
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
	if _, ok := actionLabels[in.Kind]; !ok {
		core.Fail(w, r, core.ErrBadRequest("Type d'action inconnu"))
		return
	}
	if in.JobID == "" && in.MachineID == "" {
		core.Fail(w, r, core.ErrBadRequest("Job ou machine obligatoire"))
		return
	}
	var job, machine any
	if in.JobID != "" {
		// Le job doit exister et avoir été lancé par l'utilisateur (ou viser son périmètre).
		var createdBy *string
		if err := f.d.DB.QueryRow(ctx, `SELECT created_by::text FROM jobs WHERE id::text=$1`, in.JobID).Scan(&createdBy); err != nil {
			core.Fail(w, r, core.ErrNotFound("Job introuvable"))
			return
		}
		if !p.Unrestricted() && (createdBy == nil || *createdBy != p.UserID) {
			core.Fail(w, r, core.ErrForbidden("Ce job n'a pas été lancé par vous"))
			return
		}
		job = in.JobID
	}
	if in.MachineID != "" {
		if err := rbac.CheckMachine(ctx, f.d.DB, p, in.MachineID); err != nil {
			core.Fail(w, r, err)
			return
		}
		machine = in.MachineID
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = actionLabels[in.Kind]
	}
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO ticket_actions(ticket_id, kind, job_id, machine_id, label, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
		t.ID, in.Kind, job, machine, label, core.ActorFrom(ctx).Username); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addComment(ctx, f.d.DB, t.ID, "action", actionLabels[in.Kind]+" : "+label, "", map[string]any{"job_id": in.JobID, "machine_id": in.MachineID})
	if t.RespondedAt == nil && t.Type != "change" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET responded_at=now() WHERE id=$1 AND responded_at IS NULL`, t.ID)
	}
	if err := f.d.Audit.Record(ctx, "ticket.action", t.Ref+" "+label, in.MachineID, map[string]any{"kind": in.Kind, "job_id": in.JobID}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// RecordAction : action automatique (catalogue, politique) tracée dans le ticket.
func (s *Service) RecordAction(ctx context.Context, ticketID, kind, jobID, machineID, label string) {
	nul := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	_, _ = s.f.d.DB.Exec(ctx, `INSERT INTO ticket_actions(ticket_id, kind, job_id, machine_id, label, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
		ticketID, kind, nul(jobID), nul(machineID), label, core.ActorFrom(ctx).Username)
	_ = addComment(ctx, s.f.d.DB, ticketID, "action", actionLabels[kind]+" : "+label, "", map[string]any{"job_id": jobID})
}

// ---------- Réglages, files, utilisateurs ----------

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, row := range in.Matrix {
		for _, p := range row {
			if p < 1 || p > 4 {
				core.Fail(w, r, core.ErrBadRequest("Les priorités de la matrice vont de 1 à 4"))
				return
			}
		}
	}
	if in.AutoCloseDays < 0 || in.AutoCloseDays > 90 {
		core.Fail(w, r, core.ErrBadRequest("Clôture automatique entre 0 et 90 jours"))
		return
	}
	cats := []string{}
	for _, c := range in.Categories {
		if c = strings.TrimSpace(c); c != "" && !slices.Contains(cats, c) {
			cats = append(cats, c)
		}
	}
	in.Categories = cats
	if err := core.SetSetting(r.Context(), f.d.DB, "tickets", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "ticket.settings", "", "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, in)
}

func (f *feature) listQueues(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT q.id::text, q.name, q.description, q.email,
		coalesce(array_agg(m.user_id::text) FILTER (WHERE m.user_id IS NOT NULL), '{}'),
		(SELECT count(*) FROM tickets t WHERE t.queue_id=q.id AND t.status NOT IN ('resolved','closed','rejected','cancelled'))
		FROM ticket_queues q LEFT JOIN ticket_queue_members m ON m.queue_id=q.id GROUP BY q.id ORDER BY q.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, desc, email string
		var members []string
		var open int
		if rows.Scan(&id, &name, &desc, &email, &members, &open) == nil {
			out = append(out, map[string]any{"id": id, "name": name, "description": desc, "email": email, "member_ids": members, "open": open})
		}
	}
	core.OK(w, out)
}

func (f *feature) saveQueue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Email       string   `json:"email"`
		MemberIDs   []string `json:"member_ids"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO ticket_queues(name, description, email) VALUES ($1,$2,$3) RETURNING id::text`,
				strings.TrimSpace(in.Name), in.Description, strings.TrimSpace(in.Email)).Scan(&id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE ticket_queues SET name=$2, description=$3, email=$4 WHERE id::text=$1`, id, strings.TrimSpace(in.Name), in.Description, strings.TrimSpace(in.Email)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ticket_queue_members WHERE queue_id::text=$1`, id); err != nil {
			return err
		}
		for _, u := range in.MemberIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_queue_members(queue_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, u); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "ticket.queue_save", in.Name, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteQueue(w http.ResponseWriter, r *http.Request) {
	var n int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*) FROM ticket_queues`).Scan(&n)
	if n <= 1 {
		core.Fail(w, r, core.ErrConflict("Il faut au moins une file"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM ticket_queues WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "ticket.queue_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// users : comptes techniciens (assignation, approbateurs).
func (f *feature) users(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT u.id::text, u.username, u.display_name, u.role, ro.permissions FROM users u JOIN roles ro ON ro.name=u.role
		WHERE NOT u.disabled ORDER BY lower(coalesce(nullif(u.display_name,''), u.username))`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, username, display, role string
		var perms []string
		if rows.Scan(&id, &username, &display, &role, &perms) == nil {
			all := slices.Contains(perms, "*")
			out = append(out, map[string]any{"id": id, "username": username, "display_name": display, "role": role,
				"can_assign": all || slices.Contains(perms, "tickets.write"), "can_approve": all || slices.Contains(perms, "changes.approve")})
		}
	}
	core.OK(w, out)
}

// ---------- Tâches de fond ----------

func (f *feature) autoClose(ctx context.Context) {
	st := f.settings(ctx)
	if st.AutoCloseDays <= 0 {
		return
	}
	rows, err := f.d.DB.Query(ctx, `UPDATE tickets SET status='closed', closed_at=now(), updated_at=now()
		WHERE status='resolved' AND type<>'change' AND resolved_at < now() - make_interval(days => $1) RETURNING id::text`, st.AutoCloseDays)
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
		_ = addComment(ctx, f.d.DB, id, "system", fmt.Sprintf("Clôture automatique %d jour(s) après la résolution", st.AutoCloseDays), "", nil)
	}
}

// watchSLA marque les dépassements et prévient avant échéance.
func (f *feature) watchSLA(ctx context.Context) {
	st := f.settings(ctx)
	type hit struct{ id, kind string }
	var hits []hit
	rows, err := f.d.DB.Query(ctx, `
		UPDATE tickets SET sla_respond_breached=true WHERE NOT sla_respond_breached AND responded_at IS NULL AND paused_at IS NULL
		  AND respond_due < now() AND status NOT IN ('resolved','closed','rejected','cancelled') RETURNING id::text, 'respond'`)
	if err == nil {
		for rows.Next() {
			var h hit
			if rows.Scan(&h.id, &h.kind) == nil {
				hits = append(hits, h)
			}
		}
		rows.Close()
	}
	rows, err = f.d.DB.Query(ctx, `
		UPDATE tickets SET sla_resolve_breached=true WHERE NOT sla_resolve_breached AND paused_at IS NULL
		  AND resolve_due < now() AND status NOT IN ('resolved','closed','rejected','cancelled') RETURNING id::text, 'resolve'`)
	if err == nil {
		for rows.Next() {
			var h hit
			if rows.Scan(&h.id, &h.kind) == nil {
				hits = append(hits, h)
			}
		}
		rows.Close()
	}
	rows, err = f.d.DB.Query(ctx, `
		UPDATE tickets SET sla_warned=true WHERE NOT sla_warned AND NOT sla_resolve_breached AND paused_at IS NULL AND resolve_due IS NOT NULL
		  AND status NOT IN ('resolved','closed','rejected','cancelled')
		  AND now() >= created_at + (resolve_due - created_at) * ($1::float / 100) RETURNING id::text, 'warn'`, st.WarnPct)
	if err == nil {
		for rows.Next() {
			var h hit
			if rows.Scan(&h.id, &h.kind) == nil {
				hits = append(hits, h)
			}
		}
		rows.Close()
	}
	for _, h := range hits {
		msg := map[string]string{"respond": "Délai de prise en charge dépassé", "resolve": "Délai de résolution dépassé",
			"warn": fmt.Sprintf("%d %% du délai de résolution écoulé", st.WarnPct)}[h.kind]
		_ = addComment(ctx, f.d.DB, h.id, "system", "SLA : "+msg, "", nil)
		go f.notifySLA(context.WithoutCancel(ctx), h.id, msg)
	}
}

// ---------- Crochets ----------

// OnChangeStatus : rappel à chaque changement de statut d'un changement (L25).
func (s *Service) OnChangeStatus(fn func(ctx context.Context, changeID, status string)) {
	s.hookMu.Lock()
	defer s.hookMu.Unlock()
	s.changeHooks = append(s.changeHooks, fn)
}

func (s *Service) fireChange(ctx context.Context, id, status string) {
	s.hookMu.RLock()
	list := append([]func(context.Context, string, string){}, s.changeHooks...)
	s.hookMu.RUnlock()
	for _, fn := range list {
		go func(fn func(context.Context, string, string)) {
			defer func() { _ = recover() }()
			fn(context.WithoutCancel(ctx), id, status)
		}(fn)
	}
}

// Get lit un ticket sans contrôle de périmètre (usage interne).
func (s *Service) Get(ctx context.Context, id string) (Ticket, error) { return s.f.load(ctx, nil, id) }

// Comments : fil d'un ticket (portail : sans les notes internes).
func (s *Service) Comments(ctx context.Context, id string, internal bool) []Comment {
	return s.f.comments(ctx, id, internal)
}

// Attachments : pièces jointes (portail : sans les pièces internes).
func (s *Service) Attachments(ctx context.Context, id string, internal bool) []Attachment {
	return s.f.attachments(ctx, id, internal)
}

// CIs : CI liés.
func (s *Service) CIs(ctx context.Context, id string) []TicketCI { return s.f.ticketCIs(ctx, id) }

// Settings : réglages courants.
func (s *Service) Settings(ctx context.Context) Settings { return s.f.settings(ctx) }
