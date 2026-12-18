package tickets

import (
	"context"
	"fmt"
	"time"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

// onAlert : alertes de supervision → incidents (option par règle).
// Un seul incident ouvert par couple règle × machine ; les répétitions
// s'ajoutent au fil ; le retour à la normale ajoute une note et résout
// l'incident si la règle le permet.
func (f *feature) onAlert(ctx context.Context, ev monitoring.AlertEvent) {
	if !ev.Rule.CreateIncident {
		return
	}
	ctx = core.WithActor(context.WithoutCancel(ctx), core.Actor{Username: "supervision"})
	var id string
	// Alerte de sonde (1.5) : alert_rule_id = sonde, machine facultative.
	err := f.d.DB.QueryRow(ctx, `SELECT t.id::text FROM tickets t WHERE t.alert_rule_id::text=$1 AND coalesce(alert_machine_id::text,'')=$2
		AND `+openSQL+` ORDER BY t.created_at DESC LIMIT 1`, ev.Rule.ID, ev.MachineID).Scan(&id)
	found := err == nil
	switch ev.State {
	case "open":
		if found {
			_ = addComment(ctx, f.d.DB, id, "system", "Nouvelle occurrence de l'alerte : "+ev.Message, "", map[string]any{"alert_id": ev.AlertID})
			return
		}
		title := fmt.Sprintf("[Supervision] %s — %s", ev.Rule.Name, ev.Hostname)
		if ev.ProbeID != "" {
			title = fmt.Sprintf("[Supervision] Sonde %s — %s", ev.Rule.Name, ev.Hostname)
		}
		in := CreateInput{Type: f.cfg().Types.Integrations.Alert, Title: title,
			Description: ev.Message, Priority: ev.Rule.IncidentPriority, Source: "alert", Category: "Supervision",
			AlertRuleID: ev.Rule.ID, AlertMachineID: ev.MachineID, MachineIDs: []string{ev.MachineID}}
		if in.Priority >= 1 && in.Priority <= 2 {
			in.Impact, in.Urgency = 1, in.Priority
		}
		if _, ok := f.d.Service("cmdb").(*cmdb.Service); !ok || ev.MachineID == "" {
			in.MachineIDs = nil
		}
		if _, err := f.svc.Create(ctx, in); err != nil && !core.IsUniqueViolation(err) {
			f.d.Log.Warn("incident de supervision non créé", "rule", ev.Rule.Name, "err", err)
		}
	case "resolved":
		if !found {
			return
		}
		_ = addComment(ctx, f.d.DB, id, "system", "Retour à la normale constaté par la supervision.", "", nil)
		if ev.Rule.IncidentAutoResolve {
			t, err := f.load(ctx, nil, id)
			if err != nil {
				return
			}
			res := "Résolu automatiquement : retour à la normale constaté par la supervision."
			if t.ApprovalState == "pending" {
				return
			}
			if err := f.svc.MoveTo(ctx, t, tc.CatResolved, UpdateInput{Resolution: &res}); err != nil {
				f.d.Log.Warn("incident de supervision non résolu", "ticket", t.Ref, "err", err)
			}
		}
	}
}

// onAlertNote (1.5) : note de supervision (remédiation…) ajoutée à l'incident
// ouvert pour la règle et la machine. L'incident peut être en cours de création :
// quelques nouvelles tentatives.
func (f *feature) onAlertNote(ctx context.Context, event string, payload any) {
	n, ok := payload.(monitoring.AlertNote)
	if event != "alert.note" || !ok {
		return
	}
	ctx = core.WithActor(ctx, core.Actor{Username: "supervision"})
	for attempt := 0; attempt < 4; attempt++ {
		var id string
		err := f.d.DB.QueryRow(ctx, `SELECT t.id::text FROM tickets t WHERE t.alert_rule_id::text=$1 AND coalesce(alert_machine_id::text,'')=$2
			AND `+openSQL+` ORDER BY t.created_at DESC LIMIT 1`, n.RuleID, n.MachineID).Scan(&id)
		if err == nil {
			_ = addComment(ctx, f.d.DB, id, "system", n.Body, "", n.Data)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}
