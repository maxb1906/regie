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
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// 1.6 : approbations par étapes. Une demande d'approbation fige ses étapes ;
// elle naît d'un statut en approbation, d'une transition ou d'une règle.

// approvalAsk : demande prête à être enregistrée.
type approvalAsk struct {
	spec      tc.Approval
	origin    string // status | transition:<clé> | rule
	label     string
	kind      string // request | cab (API 1.5)
	approvers []string
}

// approvalRow : demande en cours.
type approvalRow struct {
	id, origin, label      string
	spec                   tc.Approval
	step                   int
	approvedTo, rejectedTo string
}

// approversOf : comptes actifs désignés par une étape.
func (f *feature) approversOf(ctx context.Context, t Ticket, s tc.ApprovalStep) ([]string, error) {
	out := []string{}
	add := func(q string, args ...any) error {
		rows, err := f.d.DB.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		for _, id := range ids {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return err
	}
	const byPerm = `SELECT u.id::text FROM users u JOIN roles r ON r.name=u.role WHERE NOT u.disabled AND ($1 = ANY(r.permissions) OR '*' = ANY(r.permissions)) ORDER BY 1`
	for _, a := range s.Approvers {
		var err error
		switch a.Kind {
		case "user":
			err = add(`SELECT id::text FROM users WHERE username=$1 AND NOT disabled`, a.Value)
		case "role":
			err = add(`SELECT id::text FROM users WHERE role=$1 AND NOT disabled ORDER BY 1`, a.Value)
		case "permission":
			err = add(byPerm, a.Value)
		case "ldap_group":
			err = add(`SELECT id::text FROM users WHERE $1 = ANY(ldap_groups) AND NOT disabled ORDER BY 1`, core.NormDN(a.Value))
		case "queue":
			err = add(`SELECT u.id::text FROM ticket_queue_people p JOIN ticket_queues q ON q.id=p.queue_id JOIN users u ON u.id=p.user_id
				WHERE q.key=$1 AND NOT u.disabled ORDER BY 1`, firstNonEmpty(a.Value, ptr(t.QueueKey)))
		case "ci_owner":
			var cis []string
			if cis, err = f.ciIDs(ctx, &t); err != nil {
				return nil, err
			}
			err = add(`SELECT DISTINCT u.id::text FROM cis c JOIN contacts ct ON ct.id=c.owner_contact_id
				JOIN users u ON NOT u.disabled AND ((ct.email<>'' AND lower(u.email)=lower(ct.email)) OR (ct.username<>'' AND lower(u.username)=lower(ct.username)))
				WHERE c.id=ANY($1::text[]::uuid[])`, cis)
		case "catalog":
			named := len(out)
			if err = add(`SELECT u.id::text FROM catalog_items i JOIN users u ON u.id=ANY(i.approver_ids) WHERE i.id::text=$1 AND NOT u.disabled`, ptr(t.CatalogItemID)); err == nil && len(out) == named {
				err = add(byPerm, "tickets.assign")
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func approvalKind(t *Ticket) string {
	if t.Planned {
		return "cab"
	}
	return "request"
}

// prepareApproval résout les approbateurs de la première étape et joint la
// demande à la modification en cours.
func (f *feature) prepareApproval(ctx context.Context, e *edit, spec tc.Approval, origin, label string) error {
	if len(spec.Steps) == 0 {
		return core.ErrConflict("Approbation sans étape : corrigez le workflow")
	}
	if !e.moved() && e.old.ApprovalState == "pending" {
		return core.ErrConflict("Une approbation est déjà en cours sur ce ticket")
	}
	spec, err := f.itemSteps(ctx, &e.next, spec)
	if err != nil {
		return err
	}
	users, err := f.approversOf(ctx, e.next, spec.Steps[0])
	if err != nil {
		return err
	}
	if len(users) == 0 {
		return core.ErrUnavailable("Aucun approbateur pour l'étape « " + spec.Steps[0].Label + " »")
	}
	if e.next.Planned && e.old.ID != "" {
		// L'analyse d'impact accompagne la décision.
		if _, err := f.storeImpact(ctx, e.old.ID); err != nil {
			return err
		}
	}
	e.ask = &approvalAsk{spec: spec, origin: origin, label: label, kind: approvalKind(&e.next), approvers: users}
	return nil
}

// itemSteps remplace l'étape « approbateurs de l'élément du catalogue » par les
// étapes propres à l'élément, s'il en a.
func (f *feature) itemSteps(ctx context.Context, t *Ticket, spec tc.Approval) (tc.Approval, error) {
	isCatalog := func(s tc.ApprovalStep) bool {
		return slices.ContainsFunc(s.Approvers, func(a tc.Approver) bool { return a.Kind == "catalog" })
	}
	if t.CatalogItemID == nil || !slices.ContainsFunc(spec.Steps, isCatalog) {
		return spec, nil
	}
	it, err := f.svc.CatalogItem(ctx, *t.CatalogItemID)
	if err != nil || it.Approval == nil || len(it.Approval.Steps) == 0 {
		return spec, err
	}
	steps := []tc.ApprovalStep{}
	for _, s := range spec.Steps {
		if isCatalog(s) {
			steps = append(steps, it.Approval.Steps...)
		} else {
			steps = append(steps, s)
		}
	}
	spec.Steps = steps
	return spec, nil
}

func dueAt(s tc.ApprovalStep) *time.Time {
	if s.TimeoutHours <= 0 {
		return nil
	}
	t := time.Now().Add(time.Duration(s.TimeoutHours) * time.Hour)
	return &t
}

func stepNote(s tc.ApprovalStep, n int) string {
	need := 1
	switch s.Rule {
	case "all":
		need = n
	case "quorum":
		need = min(max(s.Quorum, 1), n)
	}
	return fmt.Sprintf("Approbation demandée : %s (%d approbateur(s), %d accord(s) nécessaire(s))", s.Label, n, need)
}

// openApproval enregistre la demande et sa première étape.
func (f *feature) openApproval(ctx context.Context, tx pgx.Tx, ticketID string, a *approvalAsk) error {
	spec, _ := json.Marshal(a.spec)
	var id string
	first := a.spec.Steps[0]
	if err := tx.QueryRow(ctx, `INSERT INTO ticket_approval_requests(ticket_id, origin, label, spec, approved_to, rejected_to, due_at, requested_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text`, ticketID, a.origin, a.label, spec, a.spec.ApprovedTo, a.spec.RejectedTo, dueAt(first),
		core.ActorFrom(ctx).Username).Scan(&id); err != nil {
		if core.IsUniqueViolation(err) {
			return core.ErrConflict("Une approbation est déjà en cours sur ce ticket")
		}
		return err
	}
	if err := insertStep(ctx, tx, ticketID, id, a.kind, 0, a.approvers); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tickets SET approval_state='pending' WHERE id=$1`, ticketID); err != nil {
		return err
	}
	return addComment(ctx, tx, ticketID, "system", stepNote(first, len(a.approvers)), "", nil)
}

func insertStep(ctx context.Context, tx pgx.Tx, ticketID, reqID, kind string, step int, users []string) error {
	_, err := tx.Exec(ctx, `INSERT INTO ticket_approvals(ticket_id, approver_id, kind, request_id, step) SELECT $1::text::uuid, u::uuid, $3, $4::text::uuid, $5 FROM unnest($2::text[]) u`,
		ticketID, users, kind, reqID, step)
	return err
}

// cancelApprovals clôt la demande ouverte d'un ticket qui change de statut.
func cancelApprovals(ctx context.Context, tx pgx.Tx, ticketID string) error {
	tag, err := tx.Exec(ctx, `UPDATE ticket_approval_requests SET state='cancelled', decided_at=now() WHERE ticket_id=$1 AND state='pending'`, ticketID)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ticket_approvals SET decision='skipped' WHERE ticket_id=$1 AND decision='pending'`, ticketID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE tickets SET approval_state='none' WHERE id=$1`, ticketID)
	return err
}

// askApproval : approbation demandée par une règle, sans changement de statut.
func (f *feature) askApproval(ctx context.Context, t Ticket, spec tc.Approval, label string) error {
	e := newEdit(t)
	if err := f.prepareApproval(ctx, e, spec, "rule", label); err != nil {
		return err
	}
	return f.svc.save(ctx, e)
}

func (f *feature) hadApproval(ctx context.Context, ticketID string) bool {
	var ok bool
	_ = f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_approval_requests WHERE ticket_id::text=$1)`, ticketID).Scan(&ok)
	return ok
}

func lockPending(ctx context.Context, tx pgx.Tx, ticketID string) (*approvalRow, error) {
	var r approvalRow
	var spec []byte
	err := tx.QueryRow(ctx, `SELECT id::text, origin, label, spec, step, approved_to, rejected_to FROM ticket_approval_requests
		WHERE ticket_id=$1 AND state='pending' FOR UPDATE`, ticketID).Scan(&r.id, &r.origin, &r.label, &spec, &r.step, &r.approvedTo, &r.rejectedTo)
	if core.IsNoRows(err) {
		return nil, core.ErrConflict("Ce ticket n'attend pas d'approbation")
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(spec, &r.spec); err != nil || r.step >= len(r.spec.Steps) {
		return nil, core.ErrConflict("Approbation illisible : replacez le ticket dans un autre statut")
	}
	return &r, nil
}

// vote enregistre la décision d'un approbateur et rend l'issue finale (« » tant
// que la demande reste ouverte).
func (f *feature) vote(ctx context.Context, t Ticket, userID, username, decision, comment string) (string, error) {
	if decision != "approved" && decision != "rejected" {
		return "", core.ErrBadRequest("Décision invalide")
	}
	comment = strings.TrimSpace(comment)
	if decision == "rejected" && comment == "" && t.Planned {
		return "", core.ErrBadRequest("Motivez le refus")
	}
	var r *approvalRow
	var outcome string
	var next []string
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var err error
		if r, err = lockPending(ctx, tx, t.ID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE ticket_approvals SET decision=$4, comment=$5, decided_at=now() WHERE request_id=$1 AND step=$2 AND approver_id::text=$3 AND decision='pending'`,
			r.id, r.step, userID, decision, comment)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return core.ErrForbidden("Vous n'êtes pas approbateur de cette étape ou avez déjà voté")
		}
		note := map[string]string{"approved": "Accord", "rejected": "Refus"}[decision] + " de " + username
		if comment != "" {
			note += " : " + comment
		}
		if err := addComment(ctx, tx, t.ID, "system", note, "", nil); err != nil {
			return err
		}
		var yes, no, pending int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE decision='approved'), count(*) FILTER (WHERE decision='rejected'),
			count(*) FILTER (WHERE decision='pending') FROM ticket_approvals WHERE request_id=$1 AND step=$2`, r.id, r.step).Scan(&yes, &no, &pending); err != nil {
			return err
		}
		res := r.spec.Steps[r.step].Outcome(yes, no, pending)
		if res == "" {
			return nil
		}
		outcome, next, err = f.closeStep(ctx, tx, t, r, res, fmt.Sprintf("%d accord(s), %d refus", yes, no))
		return err
	})
	if err != nil {
		return "", err
	}
	if err := f.d.Audit.Record(ctx, "ticket.approval", t.Ref, firstMachine(ctx, f, t.ID), map[string]any{"decision": decision, "comment": comment, "outcome": outcome}); err != nil {
		return "", err
	}
	return outcome, f.concluded(ctx, t.ID, r, outcome, next)
}

// closeStep clôt l'étape courante : étape suivante ou issue finale.
func (f *feature) closeStep(ctx context.Context, tx pgx.Tx, t Ticket, r *approvalRow, res, detail string) (string, []string, error) {
	if _, err := tx.Exec(ctx, `UPDATE ticket_approvals SET decision='skipped' WHERE request_id=$1 AND step=$2 AND decision='pending'`, r.id, r.step); err != nil {
		return "", nil, err
	}
	label := r.spec.Steps[r.step].Label
	word := map[string]string{"approved": "approuvé", "rejected": "refusé"}[res]
	if err := addComment(ctx, tx, t.ID, "system", fmt.Sprintf("%s : %s (%s)", label, word, detail), "", nil); err != nil {
		return "", nil, err
	}
	if res == "approved" && r.step+1 < len(r.spec.Steps) {
		step := r.spec.Steps[r.step+1]
		users, err := f.approversOf(ctx, t, step)
		if err != nil {
			return "", nil, err
		}
		if len(users) == 0 {
			// Personne pour l'étape suivante : les administrateurs tranchent.
			if users, err = f.approversOf(ctx, t, tc.ApprovalStep{Approvers: []tc.Approver{{Kind: "permission", Value: "*"}}}); err != nil {
				return "", nil, err
			}
		}
		if err := insertStep(ctx, tx, t.ID, r.id, approvalKind(&t), r.step+1, users); err != nil {
			return "", nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE ticket_approval_requests SET step=step+1, due_at=$2 WHERE id=$1`, r.id, dueAt(step)); err != nil {
			return "", nil, err
		}
		return "", users, addComment(ctx, tx, t.ID, "system", stepNote(step, len(users)), "", nil)
	}
	if _, err := tx.Exec(ctx, `UPDATE ticket_approval_requests SET state=$2, decided_at=now(), due_at=NULL WHERE id=$1`, r.id, res); err != nil {
		return "", nil, err
	}
	_, err := tx.Exec(ctx, `UPDATE tickets SET approval_state=$2, updated_at=now() WHERE id=$1`, t.ID, res)
	return res, nil, err
}

// concluded tire les conséquences d'une issue : statut, actions, notifications.
func (f *feature) concluded(ctx context.Context, ticketID string, r *approvalRow, outcome string, next []string) error {
	bg := context.WithoutCancel(ctx)
	t, err := f.load(ctx, nil, ticketID)
	if err != nil {
		return err
	}
	if outcome == "" {
		if len(next) > 0 {
			go f.notifyApprovers(bg, t, next)
		}
		return nil
	}
	to, event := r.approvedTo, "approval_approved"
	msg := t.TypeLabel + " approuvé(e) : " + r.label
	if outcome == "rejected" {
		to, event = r.rejectedTo, "approval_rejected"
		msg = t.TypeLabel + " refusé(e) : " + r.label
	}
	go f.notify(bg, t, "approval_done", []string{"assignee"}, msg)
	if to != "" {
		if err := f.force(ctx, t, to, ""); err != nil {
			return err
		}
	}
	if t, err = f.load(ctx, nil, ticketID); err != nil {
		return err
	}
	if key, ok := strings.CutPrefix(r.origin, "transition:"); ok && outcome == "approved" {
		if w := f.workflow(ctx, &t); w.Transition(key) != nil {
			f.runTransitionActions(bg, t, w.Transition(key))
		}
	}
	if outcome == "approved" && r.origin == "status" && t.CatalogItemID != nil {
		f.runCatalogAction(ctx, t)
	}
	if to == "" {
		f.auto(bg, t.ID, event, "")
	}
	f.fire(bg, t.ID, tc.Event{Name: event})
	return nil
}

// watchApprovals traite les étapes expirées : relance, accord ou refus d'office.
func (f *feature) watchApprovals(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT ticket_id::text FROM ticket_approval_requests WHERE state='pending' AND due_at <= now() LIMIT 100`)
	if err != nil {
		return
	}
	ids, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	for _, id := range ids {
		t, err := f.load(ctx, nil, id)
		if err != nil {
			continue
		}
		var r *approvalRow
		var outcome string
		var next []string
		err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
			var err error
			outcome, next = "", nil
			if r, err = lockPending(ctx, tx, id); err != nil {
				return err
			}
			step := r.spec.Steps[r.step]
			if step.OnTimeout == "approve" || step.OnTimeout == "reject" {
				res := map[string]string{"approve": "approved", "reject": "rejected"}[step.OnTimeout]
				outcome, next, err = f.closeStep(ctx, tx, t, r, res, fmt.Sprintf("sans réponse après %d h", step.TimeoutHours))
				return err
			}
			rows, err := tx.Query(ctx, `SELECT approver_id::text FROM ticket_approvals WHERE request_id=$1 AND step=$2 AND decision='pending'`, r.id, r.step)
			if err != nil {
				return err
			}
			if next, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE ticket_approval_requests SET due_at=$2 WHERE id=$1`, r.id, dueAt(step)); err != nil {
				return err
			}
			return addComment(ctx, tx, id, "system", "Approbateurs relancés : "+step.Label, "", nil)
		})
		if err == nil {
			err = f.concluded(ctx, id, r, outcome, next)
		}
		if err != nil {
			f.d.Log.Warn("approbation expirée", "ticket", t.Ref, "err", err)
		}
	}
}

// ---------- API ----------

// Approval : décision d'un approbateur.
type Approval struct {
	ID         string     `json:"id"`
	ApproverID string     `json:"approver_id"`
	Approver   string     `json:"approver"`
	Kind       string     `json:"kind"`
	Decision   string     `json:"decision"`
	Comment    string     `json:"comment"`
	DecidedAt  *time.Time `json:"decided_at"`
	Step       int        `json:"step"`
	StepLabel  string     `json:"step_label"`
	RequestID  *string    `json:"request_id"`
	Current    bool       `json:"current"` // étape attendue maintenant
}

func (f *feature) approvals(ctx context.Context, ticketID string) []Approval {
	out := []Approval{}
	rows, err := f.d.DB.Query(ctx, `SELECT a.id::text, a.approver_id::text, coalesce(nullif(u.display_name,''), u.username), a.kind, a.decision, a.comment, a.decided_at,
			a.step, coalesce(r.spec->'steps'->a.step->>'label',''), a.request_id::text, coalesce(r.state='pending' AND r.step=a.step, false)
		FROM ticket_approvals a JOIN users u ON u.id=a.approver_id LEFT JOIN ticket_approval_requests r ON r.id=a.request_id
		WHERE a.ticket_id=$1 ORDER BY coalesce(r.created_at, a.created_at), a.step, u.username`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a Approval
		if rows.Scan(&a.ID, &a.ApproverID, &a.Approver, &a.Kind, &a.Decision, &a.Comment, &a.DecidedAt, &a.Step, &a.StepLabel, &a.RequestID, &a.Current) == nil {
			out = append(out, a)
		}
	}
	return out
}

func (f *feature) myApprovals(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	rows, err := f.d.DB.Query(r.Context(), `SELECT t.id::text, t.ref, t.type, t.title, t.change_type, t.planned_start, a.kind, a.created_at,
		coalesce(ct.name, nullif(t.requester_name,''), t.created_by_name), coalesce(q.spec->'steps'->a.step->>'label',''), q.due_at
		FROM ticket_approvals a JOIN ticket_approval_requests q ON q.id=a.request_id AND q.state='pending' AND q.step=a.step
		JOIN tickets t ON t.id=a.ticket_id LEFT JOIN contacts ct ON ct.id=t.requester_contact_id
		WHERE a.approver_id::text=$1 AND a.decision='pending' ORDER BY a.created_at`, p.UserID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ref, typ, title, ctype, kind, who, step string
		var ps, due *time.Time
		var ts time.Time
		if rows.Scan(&id, &ref, &typ, &title, &ctype, &ps, &kind, &ts, &who, &step, &due) == nil {
			out = append(out, map[string]any{"id": id, "ref": ref, "type": typ, "title": title, "change_type": ctype, "planned_start": ps,
				"kind": kind, "since": ts, "requester": who, "step_label": step, "due_at": due})
		}
	}
	core.OK(w, out)
}

// decide : vote d'un approbateur. Être désigné suffit ; aucun droit d'écriture
// sur les tickets n'est demandé.
func (f *feature) decide(w http.ResponseWriter, r *http.Request) {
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
	outcome, err := f.vote(ctx, t, p.UserID, p.Username, in.Decision, in.Comment)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	nt, err := f.load(ctx, nil, t.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true, "ticket": nt, "outcome": outcome})
}
