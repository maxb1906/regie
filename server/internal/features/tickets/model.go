package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Ticket : incident, demande, changement ou type défini dans la configuration.
type Ticket struct {
	ID                 string          `json:"id"`
	Type               string          `json:"type"`
	Ref                string          `json:"ref"`
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	Status             string          `json:"status"`
	Impact             int             `json:"impact"`
	Urgency            int             `json:"urgency"`
	Priority           int             `json:"priority"` // rang du niveau (1 = le plus haut)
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
	ChangeType         string          `json:"change_type"` // variante du type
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

	// 1.6 : données de la configuration.
	StatusCategory    string         `json:"status_category"`
	StatusPurpose     string         `json:"status_purpose"`
	StatusSince       time.Time      `json:"status_since"`
	WorkflowKey       string         `json:"workflow_key"`
	WorkflowVersionID *string        `json:"-"`
	PriorityKey       string         `json:"priority_key"`
	PriorityForced    bool           `json:"priority_forced"`
	PriorityReason    string         `json:"priority_reason"`
	SLAPolicy         string         `json:"sla_policy"`
	SLAReason         string         `json:"sla_reason"`
	QueueKey          *string        `json:"queue_key"`
	CategoryKey       string         `json:"category_key"`
	Tags              []string       `json:"tags"`
	ClosureCode       string         `json:"closure_code"`
	HoldReason        string         `json:"hold_reason"`
	RejectReason      string         `json:"reject_reason"`
	Custom            map[string]any `json:"custom"`

	// Libellés, calculés à la lecture.
	TypeLabel     string `json:"type_label"`
	VariantLabel  string `json:"variant_label"`
	Planned       bool   `json:"planned"`
	StatusLabel   string `json:"status_label"`
	StatusPublic  string `json:"status_public"`
	StatusColor   string `json:"status_color"`
	PriorityLabel string `json:"priority_label"`
	PriorityShort string `json:"priority_short"`
	PriorityColor string `json:"priority_color"`

	cis []string // CI d'un ticket pas encore enregistré
}

const tCols = `t.id::text, t.type, t.ref, t.title, t.description, t.status, t.impact, t.urgency, t.priority, t.category,
	t.requester_contact_id::text, coalesce(ct.name, t.requester_name), ct.email, t.created_by_name, t.queue_id::text, q.name, t.assignee_id::text,
	coalesce(nullif(u.display_name,''), u.username), t.parent_id::text, pt.ref, t.source, t.respond_due, t.resolve_due, t.responded_at, t.resolved_at,
	t.closed_at, t.paused_at, t.paused_minutes, t.sla_respond_breached, t.sla_resolve_breached, t.resolution, t.catalog_item_id::text, ci.name,
	t.form_data, t.approval_state, t.change_type, t.justification, t.impl_plan, t.backout_plan, t.test_plan, t.risk, t.planned_start, t.planned_end,
	t.impact_analysis, t.review, t.review_result, t.freeze_override, t.alert_rule_id::text, t.alert_machine_id::text, t.created_at, t.updated_at,
	(SELECT count(*) FROM ticket_cis WHERE ticket_id=t.id),
	t.status_category, t.status_purpose, t.status_since, t.workflow_key, t.workflow_version_id::text, t.priority_key, t.priority_forced, t.priority_reason,
	t.sla_policy, t.sla_reason, q.key, t.category_key, t.tags, t.closure_code, t.hold_reason, t.reject_reason, t.custom`

const tFrom = ` FROM tickets t LEFT JOIN contacts ct ON ct.id=t.requester_contact_id LEFT JOIN ticket_queues q ON q.id=t.queue_id
	LEFT JOIN users u ON u.id=t.assignee_id LEFT JOIN tickets pt ON pt.id=t.parent_id LEFT JOIN catalog_items ci ON ci.id=t.catalog_item_id`

func scanTicket(row pgx.Row) (Ticket, error) {
	var t Ticket
	var form, impact, custom []byte
	err := row.Scan(&t.ID, &t.Type, &t.Ref, &t.Title, &t.Description, &t.Status, &t.Impact, &t.Urgency, &t.Priority, &t.Category,
		&t.RequesterContactID, &t.RequesterName, &t.RequesterEmail, &t.CreatedByName, &t.QueueID, &t.QueueName, &t.AssigneeID,
		&t.AssigneeName, &t.ParentID, &t.ParentRef, &t.Source, &t.RespondDue, &t.ResolveDue, &t.RespondedAt, &t.ResolvedAt,
		&t.ClosedAt, &t.PausedAt, &t.PausedMinutes, &t.RespondBreached, &t.ResolveBreached, &t.Resolution, &t.CatalogItemID, &t.CatalogItemName,
		&form, &t.ApprovalState, &t.ChangeType, &t.Justification, &t.ImplPlan, &t.BackoutPlan, &t.TestPlan, &t.Risk, &t.PlannedStart, &t.PlannedEnd,
		&impact, &t.Review, &t.ReviewResult, &t.FreezeOverride, &t.AlertRuleID, &t.AlertMachineID, &t.CreatedAt, &t.UpdatedAt, &t.CICount,
		&t.StatusCategory, &t.StatusPurpose, &t.StatusSince, &t.WorkflowKey, &t.WorkflowVersionID, &t.PriorityKey, &t.PriorityForced, &t.PriorityReason,
		&t.SLAPolicy, &t.SLAReason, &t.QueueKey, &t.CategoryKey, &t.Tags, &t.ClosureCode, &t.HoldReason, &t.RejectReason, &custom)
	if err != nil {
		return t, err
	}
	_ = json.Unmarshal(form, &t.FormData)
	t.FormData = core.NonNilMap(t.FormData)
	_ = json.Unmarshal(custom, &t.Custom)
	t.Custom = core.NonNilMap(t.Custom)
	t.Tags = core.NonNil(t.Tags)
	if len(impact) > 0 {
		t.ImpactAnalysis = impact
	}
	return t, nil
}

// query lit une liste de tickets (condition et tri compris dans tail).
func (f *feature) query(ctx context.Context, tail string, args ...any) ([]Ticket, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT `+tCols+tFrom+tail, args...)
	if err != nil {
		return nil, err
	}
	out := []Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Après la lecture : un workflow ancien peut demander une autre requête.
	for i := range out {
		f.decorate(ctx, &out[i])
	}
	return out, nil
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
	t, err := scanTicket(f.d.DB.QueryRow(ctx, `SELECT `+tCols+tFrom+` WHERE (t.id::text=$1 OR t.ref=upper($1)) AND `+scope, args...))
	if core.IsNoRows(err) {
		return t, core.ErrNotFound("Ticket introuvable")
	}
	if err == nil {
		f.decorate(ctx, &t)
	}
	return t, err
}

// ciIDs : CI liés au ticket.
func (f *feature) ciIDs(ctx context.Context, t *Ticket) ([]string, error) {
	if t.cis != nil || t.ID == "" {
		return core.NonNil(t.cis), nil
	}
	rows, err := f.d.DB.Query(ctx, `SELECT ci_id::text FROM ticket_cis WHERE ticket_id::text=$1`, t.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
