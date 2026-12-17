package tickets

import (
	"context"
	"fmt"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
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
	var id, status string
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, status FROM tickets WHERE alert_rule_id::text=$1 AND alert_machine_id::text=$2
		AND status NOT IN ('resolved','closed') ORDER BY created_at DESC LIMIT 1`, ev.Rule.ID, ev.MachineID).Scan(&id, &status)
	found := err == nil
	switch ev.State {
	case "open":
		if found {
			_ = addComment(ctx, f.d.DB, id, "system", "Nouvelle occurrence de l'alerte : "+ev.Message, "", map[string]any{"alert_id": ev.AlertID})
			return
		}
		in := CreateInput{Type: "incident", Title: fmt.Sprintf("[Supervision] %s — %s", ev.Rule.Name, ev.Hostname),
			Description: ev.Message, Priority: ev.Rule.IncidentPriority, Source: "alert", Category: "Supervision",
			AlertRuleID: ev.Rule.ID, AlertMachineID: ev.MachineID, MachineIDs: []string{ev.MachineID}}
		if in.Priority >= 1 && in.Priority <= 2 {
			in.Impact, in.Urgency = 1, in.Priority
		}
		if _, ok := f.d.Service("cmdb").(*cmdb.Service); !ok {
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
			st, res := "resolved", "Résolu automatiquement : retour à la normale constaté par la supervision."
			if t.Status == "pending_approval" {
				return
			}
			_ = f.svc.Update(ctx, t, UpdateInput{Status: &st, Resolution: &res})
		}
	}
}
