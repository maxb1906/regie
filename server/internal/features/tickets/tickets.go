// Package tickets (lots L19-L21, 1.6) : ticketing ITIL. Tous les types partagent
// un modèle commun : priorité calculée (impact × urgence), files, SLA sur
// calendriers ouvrés, fil public / interne, pièces jointes, actions Régie
// tracées, incidents issus de la supervision, catalogue de demandes. Types,
// statuts, transitions, approbations et règles viennent de ticketconfig.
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
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "tickets", Order: 40, Register: register, Start: start})
}

type feature struct {
	d    *deps.Deps
	svc  *Service
	conf *tc.Service
}

// Service : API Go du ticketing pour les autres fonctionnalités (portail,
// politique de mise à jour), via d.Service("tickets").
type Service struct {
	f *feature

	hookMu      sync.RWMutex
	changeHooks []func(ctx context.Context, changeID, purpose string)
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

// Settings : vue d'ensemble des réglages, au format de la 1.5 (lecture seule).
type Settings struct {
	AutoCloseDays int       `json:"auto_close_days"`
	Matrix        [3][3]int `json:"matrix"` // [impact-1][urgence-1] → rang de priorité
	Categories    []string  `json:"categories"`
	WarnPct       int       `json:"warn_pct"`
	DefaultQueue  string    `json:"default_queue_id"`
}

func (f *feature) settings(ctx context.Context) Settings {
	c := f.cfg()
	s := Settings{AutoCloseDays: c.Lists.Delays.AutoCloseDays, WarnPct: c.SLA.WarnPct, Categories: []string{}, DefaultQueue: ptr(f.queueID(ctx, c.Queues.Default))}
	for i := range s.Matrix {
		for u := range s.Matrix[i] {
			s.Matrix[i][u] = c.Rank(c.PriorityFor("", i+1, u+1))
		}
	}
	for _, x := range c.Categories.Categories {
		if !x.Archived {
			s.Categories = append(s.Categories, x.Label)
		}
	}
	return s
}

func register(r chi.Router, d *deps.Deps) {
	f := get(d)
	f.conf = tc.Of(d)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := f.backfillSLA(ctx); err != nil {
		panic(fmt.Errorf("reprise des compteurs SLA : %w", err))
	}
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
		r.Get("/api/ticket-rule-runs", f.runJournal)
		r.Post("/api/tickets/{id}/approvals/decision", f.decide)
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
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("changes.approve"))
		r.Post("/api/changes/{id}/decision", f.decide)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Post("/api/changes/templates", f.saveTemplate)
		r.Put("/api/changes/templates/{id}", f.saveTemplate)
		r.Delete("/api/changes/templates/{id}", f.deleteTemplate)
		r.Post("/api/changes/freezes", f.saveFreeze)
		r.Put("/api/changes/freezes/{id}", f.saveFreeze)
		r.Delete("/api/changes/freezes/{id}", f.deleteFreeze)
	})
	r.With(rbac.RequireAny("settings.admin")).Put("/api/changes/settings", f.putCABSettings)
	f.registerCatalogAdmin(r)
}

func start(ctx context.Context, d *deps.Deps) {
	f := get(d)
	d.Every(ctx, "tickets.sla", 30*time.Second, time.Minute, f.watchSLA)
	d.Every(ctx, "tickets.approvals", 45*time.Second, time.Minute, f.watchApprovals)
	d.Every(ctx, "tickets.delays", 2*time.Minute, 5*time.Minute, f.watchDelays)
	d.Every(ctx, "tickets.autoclose", 3*time.Minute, time.Hour, f.autoClose)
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
		conds = append(conds, openSQL)
	case "all":
	case "done":
		conds = append(conds, "NOT ("+openSQL+")")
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
	if v := q.Get("status_category"); v != "" {
		add("t.status_category = ANY(string_to_array($?, ','))", v)
	}
	if v := q.Get("variant"); v != "" {
		add("t.change_type = ANY(string_to_array($?, ','))", v)
	}
	if v := q.Get("category"); v != "" {
		add("(t.category_key = $? OR t.category = $?)", v)
	}
	if v := q.Get("tag"); v != "" {
		add("$? = ANY(t.tags)", v)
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
	items, err := f.query(ctx, ` WHERE `+where+` ORDER BY `+order+` `+dir+` NULLS LAST, t.created_at DESC`+
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, core.NewPaged(items, total, page))
}

func (f *feature) stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	args := []any{}
	scope := scopeSQL(p, &args)
	args = append(args, p.UserID, f.cfg().PlannedTypes())
	me := len(args) - 1
	rows, err := f.d.DB.Query(ctx, fmt.Sprintf(`SELECT t.type, count(*), count(*) FILTER (WHERE t.assignee_id IS NULL AND t.type<>ALL($%d::text[])),
		count(*) FILTER (WHERE t.assignee_id::text=$%d), count(*) FILTER (WHERE t.sla_respond_breached OR t.sla_resolve_breached),
		count(*) FILTER (WHERE t.status_category='waiting' AND t.approval_state<>'pending')
		`+tFrom+` WHERE `+openSQL+` AND `+scope+` GROUP BY t.type`, me+1, me), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	byType := map[string]int{}
	var typ string
	var n, unassigned, mine, breached, waiting int
	sum := map[string]int{}
	if _, err := pgx.ForEachRow(rows, []any{&typ, &n, &unassigned, &mine, &breached, &waiting}, func() error {
		byType[typ] = n
		sum["unassigned"] += unassigned
		sum["mine"] += mine
		sum["breached"] += breached
		sum["waiting"] += waiting
		return nil
	}); err != nil {
		core.Fail(w, r, err)
		return
	}
	var approvals, resolvedWeek int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_approvals a JOIN ticket_approval_requests q ON q.id=a.request_id AND q.state='pending' AND q.step=a.step
		WHERE a.approver_id::text=$1 AND a.decision='pending'`, p.UserID).Scan(&approvals)
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE resolved_at > now() - interval '7 days'`).Scan(&resolvedWeek)
	core.OK(w, map[string]any{"incidents": byType["incident"], "requests": byType["request"], "changes": byType["change"], "by_type": byType,
		"unassigned": sum["unassigned"], "mine": sum["mine"], "breached": sum["breached"], "waiting": sum["waiting"],
		"my_approvals": approvals, "resolved_week": resolvedWeek})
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
	if l, err := f.query(ctx, ` WHERE t.parent_id=$1 ORDER BY t.created_at`, t.ID); err == nil {
		for _, c := range l {
			children = append(children, brief(c))
		}
	}
	out["children"] = children
	out["transitions"] = f.choices(ctx, t, f.who(ctx, &t))
	out["sla_clocks"] = f.slaClocks(ctx, t.ID)
	out["custom_labels"] = f.customLabels(ctx, t)
	out["rule_runs"] = f.ruleRuns(ctx, t.ID)
	if t.Planned {
		out["conflicts"] = f.changeConflicts(ctx, t)
		out["freezes"] = f.freezesOverlapping(ctx, t.PlannedStart, t.PlannedEnd)
	}
	core.OK(w, out)
}

// brief : ticket cité dans une fiche.
func brief(t Ticket) map[string]any {
	return map[string]any{"id": t.ID, "ref": t.Ref, "type": t.Type, "type_label": t.TypeLabel, "title": t.Title, "status": t.Status,
		"status_label": t.StatusLabel, "status_color": t.StatusColor, "status_category": t.StatusCategory}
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
	rows, err := f.d.DB.Query(ctx, `SELECT c.id::text, c.number, c.name, c.class_id, `+cmdb.KindSQL("k", "c")+`, c.machine_id::text, m.online, m.os, c.criticality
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
	kinds := map[string]string{}
	rows, err := f.d.DB.Query(ctx, `SELECT CASE WHEN a=$1 THEN b ELSE a END::text, kind FROM ticket_links WHERE a=$1 OR b=$1`, ticketID)
	if err != nil {
		return out
	}
	ids := []string{}
	var id, kind string
	if _, err := pgx.ForEachRow(rows, []any{&id, &kind}, func() error { ids = append(ids, id); kinds[id] = kind; return nil }); err != nil || len(ids) == 0 {
		return out
	}
	l, err := f.query(ctx, ` WHERE t.id=ANY($1::text[]::uuid[]) ORDER BY t.created_at`, ids)
	if err != nil {
		return out
	}
	for _, t := range l {
		m := brief(t)
		m["kind"] = kinds[t.ID]
		out = append(out, m)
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

// firstMachine : machine du premier CI lié (pour le journal d'audit).
func firstMachine(ctx context.Context, f *feature, ticketID string) string {
	var m string
	_ = f.d.DB.QueryRow(ctx, `SELECT c.machine_id::text FROM ticket_cis tc JOIN cis c ON c.id=tc.ci_id WHERE tc.ticket_id=$1 AND c.machine_id IS NOT NULL LIMIT 1`, ticketID).Scan(&m)
	return m
}

// ---------- Mise à jour ----------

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
		Body       string `json:"body"`
		Internal   bool   `json:"internal"`
		Status     string `json:"status"`     // facultatif : changement de statut joint
		Transition string `json:"transition"` // ou transition (1.6)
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
	move := in.Transition != "" || (in.Status != "" && in.Status != t.Status)
	if move {
		// Refuser avant d'écrire le message, pour ne pas le poster deux fois.
		if _, err := f.pick(ctx, newEdit(t), f.workflow(ctx, &t), in.Transition, in.Status, f.who(ctx, &t)); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if err := addComment(ctx, f.d.DB, t.ID, kind, in.Body, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	if kind == "public" {
		f.tick(ctx, t, "first_reply")
	}
	if move {
		if err := f.svc.Update(ctx, t, UpdateInput{Transition: in.Transition, Status: &in.Status}); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(ctx, "ticket.comment", t.Ref, "", map[string]any{"internal": in.Internal})
	bg := context.WithoutCancel(ctx)
	if kind == "public" && !t.Planned {
		go f.notify(bg, t, "reply", []string{"requester"}, in.Body)
	}
	f.fire(bg, t.ID, tc.Event{Name: "commented", Kind: kind, By: "agent"})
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
		f.fire(context.WithoutCancel(ctx), t.ID, tc.Event{Name: "updated", Fields: []string{"ci"}})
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
	f.tick(ctx, t, "action")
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

func (f *feature) listQueues(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT q.id::text, coalesce(q.key,''), q.name, q.description, q.email,
		coalesce(array_agg(m.user_id::text) FILTER (WHERE m.user_id IS NOT NULL), '{}'),
		(SELECT count(*) FROM tickets t WHERE t.queue_id=q.id AND `+openSQL+`), q.archived
		FROM ticket_queues q LEFT JOIN ticket_queue_people m ON m.queue_id=q.id GROUP BY q.id ORDER BY q.archived, q.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, key, name, desc, email string
		var members []string
		var open int
		var archived bool
		if rows.Scan(&id, &key, &name, &desc, &email, &members, &open, &archived) == nil {
			out = append(out, map[string]any{"id": id, "key": key, "archived": archived, "name": name, "description": desc, "email": email, "member_ids": members, "open": open})
		}
	}
	core.OK(w, out)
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

// ---------- Crochets ----------

// OnChangeStatus : rappel à chaque changement de statut d'un ticket planifié (L25),
// avec le rôle technique du statut, ou à défaut sa catégorie.
func (s *Service) OnChangeStatus(fn func(ctx context.Context, changeID, purpose string)) {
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
