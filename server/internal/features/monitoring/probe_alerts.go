package monitoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/maxb1906/regie/server/internal/deps"
)

// Alertes de sonde (1.5) : même table, mêmes canaux et mêmes incidents que les
// alertes de règle ; la sonde tient lieu de règle (Rule.ID = identifiant de la sonde).

// ProbeAlert : description d'une alerte de sonde.
type ProbeAlert struct {
	ProbeID          string
	Name             string
	Target           string
	MachineID        string // facultatif
	Severity         string
	Message          string
	ChannelIDs       []string
	CreateIncident   bool
	IncidentPriority int
	MaskedBy         string // parent en panne
}

func (p ProbeAlert) rule() Rule {
	return Rule{ID: p.ProbeID, Name: p.Name, Kind: "probe", Severity: p.Severity, ChannelIDs: p.ChannelIDs,
		CreateIncident: p.CreateIncident, IncidentPriority: p.IncidentPriority, IncidentAutoResolve: true, Enabled: true}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func sendProbe(ctx context.Context, d *deps.Deps, p ProbeAlert, msg, state string) {
	n, ok := d.Service("notifier").(*Notifier)
	if !ok || len(p.ChannelIDs) == 0 {
		return
	}
	title := fmt.Sprintf("[%s] Sonde %s — %s", strings.ToUpper(p.Severity), p.Name, p.Target)
	if state == "resolved" {
		title = "[RÉSOLU] Sonde " + p.Name + " — " + p.Target
	}
	nt := Notification{Title: title, Message: msg, Severity: p.Severity, Machine: p.Target, MachineID: p.MachineID, State: state,
		URL: strings.TrimRight(d.Cfg.PublicURL, "/") + "/probes/" + p.ProbeID, Time: time.Now()}
	go n.SendToChannels(context.WithoutCancel(ctx), p.ChannelIDs, nt)
}

// OpenProbeAlert ouvre l'alerte d'une sonde (sans effet si elle l'est déjà ;
// démasquée si le parent est revenu).
func OpenProbeAlert(ctx context.Context, d *deps.Deps, p ProbeAlert) error {
	var id string
	var wasMasked bool
	err := d.DB.QueryRow(ctx, `SELECT id::text, masked FROM alerts WHERE probe_id=$1 AND state='open'`, p.ProbeID).Scan(&id, &wasMasked)
	if err == nil {
		if wasMasked && p.MaskedBy == "" {
			if _, err := d.DB.Exec(ctx, `UPDATE alerts SET masked=false, masked_reason='', message=$2 WHERE id=$1`, id, p.Message); err != nil {
				return err
			}
			sendProbe(ctx, d, p, p.Message, "open")
			fireAlert(ctx, AlertEvent{AlertID: id, Rule: p.rule(), MachineID: p.MachineID, Hostname: p.Target, Message: p.Message, State: "open", ProbeID: p.ProbeID})
		}
		return nil
	}
	err = d.DB.QueryRow(ctx, `INSERT INTO alerts(probe_id, machine_id, severity, message, masked, masked_reason) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (probe_id) WHERE state='open' AND probe_id IS NOT NULL DO NOTHING RETURNING id::text`,
		p.ProbeID, nullable(p.MachineID), p.Severity, p.Message, p.MaskedBy != "", p.MaskedBy).Scan(&id)
	if err != nil {
		return nil // déjà ouverte (concurrence)
	}
	if p.MaskedBy != "" {
		return nil
	}
	sendProbe(ctx, d, p, p.Message, "open")
	fireAlert(ctx, AlertEvent{AlertID: id, Rule: p.rule(), MachineID: p.MachineID, Hostname: p.Target, Message: p.Message, State: "open", ProbeID: p.ProbeID})
	return nil
}

// ResolveProbeAlert résout l'alerte ouverte d'une sonde.
func ResolveProbeAlert(ctx context.Context, d *deps.Deps, p ProbeAlert) error {
	var id string
	var wasMasked bool
	err := d.DB.QueryRow(ctx, `UPDATE alerts SET state='resolved', resolved_at=now() WHERE probe_id=$1 AND state='open' RETURNING id::text, masked`, p.ProbeID).Scan(&id, &wasMasked)
	if err != nil || wasMasked {
		return nil
	}
	msg := "Retour à la normale : sonde " + p.Name
	sendProbe(ctx, d, p, msg, "resolved")
	fireAlert(ctx, AlertEvent{AlertID: id, Rule: p.rule(), MachineID: p.MachineID, Hostname: p.Target, Message: msg, State: "resolved", ProbeID: p.ProbeID})
	return nil
}
