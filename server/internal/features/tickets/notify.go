package tickets

import (
	"context"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/features/monitoring"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

// Notifications sortantes par e-mail (serveur SMTP des alertes, L13). Les textes
// viennent des modèles de la configuration (1.6).

func (f *feature) mail(ctx context.Context, from string, to []string, title, body, url string) {
	clean := []string{}
	for _, t := range to {
		if t = strings.TrimSpace(t); t != "" && !slices.ContainsFunc(clean, func(x string) bool { return strings.EqualFold(x, t) }) {
			clean = append(clean, t)
		}
	}
	if len(clean) == 0 {
		return
	}
	n, ok := f.d.Service("notifier").(*monitoring.Notifier)
	if !ok {
		return
	}
	if a, err := mail.ParseAddress(from); err == nil {
		from = a.Address
	} else {
		from = ""
	}
	err := n.Send(ctx, "email", monitoring.ChannelConfig{Recipients: clean, From: from}, monitoring.Notification{
		Title: title, Message: body, Severity: "info", State: "open", URL: url, Time: time.Now()})
	if err != nil {
		f.d.Log.Debug("notification de ticket non envoyée", "err", err)
	}
}

func (f *feature) consoleURL(id string) string {
	return strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/tickets/" + id
}

func (f *feature) portalURL(id string) string {
	return strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/portal/tickets/" + id
}

// emails : adresses des comptes actifs rendus par une requête.
func (f *feature) emails(ctx context.Context, where string, args ...any) []string {
	rows, err := f.d.DB.Query(ctx, `SELECT u.email FROM users u WHERE u.email<>'' AND NOT u.disabled AND `+where, args...)
	if err != nil {
		return nil
	}
	out, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	return out
}

func (f *feature) userEmails(ctx context.Context, ids ...string) []string {
	return f.emails(ctx, `u.id::text = ANY($1)`, ids)
}

func (f *feature) requesterEmail(ctx context.Context, t Ticket) string {
	if t.RequesterEmail == nil {
		return ""
	}
	var active bool
	_ = f.d.DB.QueryRow(ctx, `SELECT active FROM contacts WHERE id::text=$1`, ptr(t.RequesterContactID)).Scan(&active)
	if !active {
		return ""
	}
	return *t.RequesterEmail
}

// recipients résout les destinataires symboliques, demandeur à part : il ne voit
// ni le lien de la console, ni les autres adresses.
func (f *feature) recipients(ctx context.Context, t Ticket, to []string) (requester string, staff []string) {
	queueMail := func() string {
		if q := f.cfg().Queue(ptr(t.QueueKey)); q != nil {
			return q.Email
		}
		return ""
	}
	queue := func() []string {
		return append(f.emails(ctx, `u.id IN (SELECT user_id FROM ticket_queue_people WHERE queue_id::text=$1)`, ptr(t.QueueID)), queueMail())
	}
	for _, x := range to {
		switch x {
		case "requester":
			requester = f.requesterEmail(ctx, t)
		case "assignee":
			staff = append(staff, f.userEmails(ctx, ptr(t.AssigneeID))...)
		case "queue":
			staff = append(staff, queue()...)
		case "queue_email":
			staff = append(staff, queueMail())
		case "assignee_or_queue":
			if t.AssigneeID != nil {
				staff = append(staff, f.userEmails(ctx, *t.AssigneeID)...)
			} else {
				staff = append(staff, queue()...)
			}
		case "lead":
			if q := f.cfg().Queue(ptr(t.QueueKey)); q != nil && q.Lead != "" {
				staff = append(staff, f.emails(ctx, `u.username=$1`, q.Lead)...)
			}
		case "approvers":
			staff = append(staff, f.emails(ctx, `u.id IN (SELECT a.approver_id FROM ticket_approvals a JOIN ticket_approval_requests r ON r.id=a.request_id
				WHERE a.ticket_id::text=$1 AND r.state='pending' AND a.step=r.step AND a.decision='pending')`, t.ID)...)
		default:
			if a, err := mail.ParseAddress(x); err == nil {
				staff = append(staff, a.Address)
			}
		}
	}
	return requester, staff
}

// vars : variables des modèles.
func (f *feature) vars(t Ticket, message string) map[string]string {
	v := map[string]string{"ticket.ref": t.Ref, "ticket.title": t.Title, "ticket.description": t.Description, "ticket.type": t.TypeLabel,
		"ticket.type_min": strings.ToLower(t.TypeLabel), "ticket.status": t.StatusPublic, "ticket.priority": t.PriorityShort, "ticket.priority_label": t.PriorityLabel,
		"ticket.category": t.Category, "ticket.queue": ptr(t.QueueName), "ticket.assignee": ptr(t.AssigneeName), "ticket.requester": firstNonEmpty(t.RequesterName, t.CreatedByName),
		"ticket.creator": t.CreatedByName, "ticket.resolution": t.Resolution, "ticket.url": f.consoleURL(t.ID), "ticket.portal_url": f.portalURL(t.ID), "message": message}
	if t.Planned {
		v["ticket.window"] = fmt.Sprintf("Fenêtre : %s\nRisque : %s", fmtWindow(t.PlannedStart, t.PlannedEnd), map[string]string{"low": "faible", "medium": "moyen", "high": "élevé"}[t.Risk])
	}
	for k, x := range t.Custom {
		v["cf."+k] = strings.Join(tc.List(x), ", ")
	}
	return v
}

// notify envoie un modèle de message aux destinataires.
func (f *feature) notify(ctx context.Context, t Ticket, template string, to []string, message string) {
	tpl := f.cfg().Template(template)
	if tpl == nil || tpl.Off {
		return
	}
	v := f.vars(t, message)
	f.send(ctx, t, tc.Render(tpl.Subject, v), tc.Render(tpl.Body, v), to)
}

func (f *feature) send(ctx context.Context, t Ticket, subject, body string, to []string) {
	from := ""
	if q := f.cfg().Queue(ptr(t.QueueKey)); q != nil {
		from = q.FromEmail
	}
	requester, staff := f.recipients(ctx, t, to)
	if requester != "" {
		f.mail(ctx, from, []string{requester}, subject, body, f.portalURL(t.ID))
	}
	f.mail(ctx, from, staff, subject, body, f.consoleURL(t.ID))
}

func (f *feature) notifyCreated(ctx context.Context, t Ticket) {
	if !t.Planned && t.Source != "alert" {
		f.notify(ctx, t, "created_requester", []string{"requester"}, "")
	}
	f.notify(ctx, t, "created_queue", []string{"queue_email", "assignee"}, "")
}

func (f *feature) notifyApprovers(ctx context.Context, t Ticket, users []string) {
	tpl := f.cfg().Template("approval")
	if tpl == nil || tpl.Off || len(users) == 0 {
		return
	}
	v := f.vars(t, "")
	f.mail(ctx, "", f.userEmails(ctx, users...), tc.Render(tpl.Subject, v), tc.Render(tpl.Body, v), f.consoleURL(t.ID)+"?tab=approvals")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
