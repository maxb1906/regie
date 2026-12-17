package tickets

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/maxb1906/regie/server/internal/features/monitoring"
)

// Notifications sortantes par e-mail (serveur SMTP des alertes, L13).

func (f *feature) mail(ctx context.Context, to []string, title, body, url string) {
	clean := []string{}
	for _, t := range to {
		if t = strings.TrimSpace(t); t != "" && !containsFold(clean, t) {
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
	err := n.Send(ctx, "email", monitoring.ChannelConfig{Recipients: clean}, monitoring.Notification{
		Title: title, Message: body, Severity: "info", State: "open", URL: url, Time: time.Now()})
	if err != nil {
		f.d.Log.Debug("notification de ticket non envoyée", "err", err)
	}
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func (f *feature) consoleURL(id string) string {
	return strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/tickets/" + id
}

func (f *feature) portalURL(id string) string {
	return strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/portal/tickets/" + id
}

func (f *feature) userEmails(ctx context.Context, ids ...string) []string {
	out := []string{}
	rows, err := f.d.DB.Query(ctx, `SELECT email FROM users WHERE id::text = ANY($1) AND email <> '' AND NOT disabled`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if rows.Scan(&e) == nil {
			out = append(out, e)
		}
	}
	return out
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

func (f *feature) notifyCreated(ctx context.Context, t Ticket) {
	if t.Type != "change" {
		if e := f.requesterEmail(ctx, t); e != "" && t.Source != "alert" {
			f.mail(ctx, []string{e}, fmt.Sprintf("[%s] Votre %s est enregistré(e) : %s", t.Ref, strings.ToLower(typeLabel[t.Type]), t.Title),
				fmt.Sprintf("Bonjour,\n\nNous avons bien reçu votre %s « %s ». Référence : %s.\nVous pouvez suivre son avancement et y répondre depuis le portail.",
					strings.ToLower(typeLabel[t.Type]), t.Title, t.Ref), f.portalURL(t.ID))
		}
	}
	// File : adresse de la file et techniciens membres.
	if t.QueueID != nil {
		var qmail string
		_ = f.d.DB.QueryRow(ctx, `SELECT email FROM ticket_queues WHERE id::text=$1`, *t.QueueID).Scan(&qmail)
		to := []string{qmail}
		if t.AssigneeID != nil {
			to = append(to, f.userEmails(ctx, *t.AssigneeID)...)
		}
		f.mail(ctx, to, fmt.Sprintf("[%s] Nouveau ticket P%d : %s", t.Ref, t.Priority, t.Title),
			fmt.Sprintf("%s créé par %s.\nDemandeur : %s\nPriorité : P%d\n\n%s", typeLabel[t.Type], t.CreatedByName, t.RequesterName, t.Priority, t.Description),
			f.consoleURL(t.ID))
	}
}

func (f *feature) notifyAssigned(ctx context.Context, id string) {
	t, err := f.load(ctx, nil, id)
	if err != nil || t.AssigneeID == nil {
		return
	}
	f.mail(ctx, f.userEmails(ctx, *t.AssigneeID), fmt.Sprintf("[%s] Ticket assigné : %s", t.Ref, t.Title),
		fmt.Sprintf("Le ticket %s (P%d) vous est assigné.\nDemandeur : %s\n\n%s", t.Ref, t.Priority, t.RequesterName, t.Description), f.consoleURL(t.ID))
}

// notifyRequester : réponse publique, résolution ou refus.
func (f *feature) notifyRequester(ctx context.Context, id, reason string) {
	t, err := f.load(ctx, nil, id)
	if err != nil || t.Type == "change" {
		return
	}
	e := f.requesterEmail(ctx, t)
	if e == "" {
		return
	}
	var subject, body string
	switch {
	case reason == "reply":
		var last string
		_ = f.d.DB.QueryRow(ctx, `SELECT body FROM ticket_comments WHERE ticket_id=$1 AND kind='public' AND author_user_id IS NOT NULL ORDER BY ts DESC LIMIT 1`, t.ID).Scan(&last)
		subject = fmt.Sprintf("[%s] Nouvelle réponse : %s", t.Ref, t.Title)
		body = "Bonjour,\n\nUn technicien a répondu à votre ticket :\n\n" + last
	case t.Status == "resolved":
		subject = fmt.Sprintf("[%s] Ticket résolu : %s", t.Ref, t.Title)
		body = "Bonjour,\n\nVotre ticket est résolu.\n\nRésolution : " + t.Resolution +
			"\n\nSi le problème persiste, répondez depuis le portail : le ticket sera rouvert."
	case t.Status == "rejected":
		subject = fmt.Sprintf("[%s] Demande refusée : %s", t.Ref, t.Title)
		body = "Bonjour,\n\nVotre demande n'a pas été approuvée."
	default:
		return
	}
	f.mail(ctx, []string{e}, subject, body, f.portalURL(t.ID))
}

func (f *feature) notifySLA(ctx context.Context, id, msg string) {
	t, err := f.load(ctx, nil, id)
	if err != nil {
		return
	}
	to := []string{}
	if t.AssigneeID != nil {
		to = f.userEmails(ctx, *t.AssigneeID)
	} else if t.QueueID != nil {
		var ids []string
		if rows, err := f.d.DB.Query(ctx, `SELECT user_id::text FROM ticket_queue_members WHERE queue_id::text=$1`, *t.QueueID); err == nil {
			for rows.Next() {
				var u string
				if rows.Scan(&u) == nil {
					ids = append(ids, u)
				}
			}
			rows.Close()
		}
		to = f.userEmails(ctx, ids...)
		var qmail string
		_ = f.d.DB.QueryRow(ctx, `SELECT email FROM ticket_queues WHERE id::text=$1`, *t.QueueID).Scan(&qmail)
		to = append(to, qmail)
	}
	f.mail(ctx, to, fmt.Sprintf("[%s] SLA : %s", t.Ref, msg), fmt.Sprintf("%s — %s (P%d)", msg, t.Title, t.Priority), f.consoleURL(t.ID))
}

func (f *feature) notifyApprovers(ctx context.Context, id string, userIDs []string, what string) {
	t, err := f.load(ctx, nil, id)
	if err != nil {
		return
	}
	body := fmt.Sprintf("%s attend votre décision : %s\nDemandeur : %s\n\n%s", t.Ref, t.Title, firstNonEmpty(t.RequesterName, t.CreatedByName), t.Description)
	if t.Type == "change" {
		body += fmt.Sprintf("\n\nFenêtre : %s\nRisque : %s", fmtWindow(t.PlannedStart, t.PlannedEnd), t.Risk)
	}
	f.mail(ctx, f.userEmails(ctx, userIDs...), fmt.Sprintf("[%s] %s à approuver : %s", t.Ref, what, t.Title), body, f.consoleURL(t.ID)+"?tab=approvals")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}
