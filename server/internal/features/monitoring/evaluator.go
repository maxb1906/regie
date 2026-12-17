package monitoring

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
)

// pendingState mémorise depuis quand une condition (service, sécurité) est
// vraie, pour n'ouvrir l'alerte qu'après duration_minutes (anti-rebond).
type pendingState struct {
	mu    sync.Mutex
	since map[string]time.Time
}

var pending = &pendingState{since: map[string]time.Time{}}

// SecurityChecks : clés acceptées par les règles de type "security".
var SecurityChecks = map[string]string{
	"firewall_off":       "Pare-feu désactivé",
	"antivirus_off":      "Antivirus absent ou désactivé",
	"antivirus_outdated": "Antivirus non à jour",
	"disk_unencrypted":   "Disque non chiffré",
	"autoupdate_off":     "Mises à jour automatiques désactivées",
	"pending_reboot":     "Redémarrage en attente",
}

func securityViolated(key string, s proto.SecurityState) bool {
	switch key {
	case "firewall_off":
		return s.FirewallEnabled != nil && !*s.FirewallEnabled
	case "antivirus_off":
		for _, av := range s.Antivirus {
			if av.Enabled {
				return false
			}
		}
		return true
	case "antivirus_outdated":
		for _, av := range s.Antivirus {
			if av.Enabled && av.UpToDate {
				return false
			}
		}
		return len(s.Antivirus) > 0
	case "disk_unencrypted":
		return s.DiskEncryption == "off"
	case "autoupdate_off":
		return s.AutoUpdate != nil && !*s.AutoUpdate
	case "pending_reboot":
		return s.PendingReboot
	}
	return false
}

// evaluate parcourt les règles actives et ouvre / résout les alertes.
func (f *feature) evaluate(ctx context.Context) {
	// Les règles désactivées ne doivent plus laisser d'alerte ouverte.
	_, _ = f.d.DB.Exec(ctx, `UPDATE alerts SET state='resolved', resolved_at=now() WHERE state='open'
		AND rule_id IN (SELECT id FROM alert_rules WHERE NOT enabled)`)
	rules, err := f.loadRules(ctx, true)
	if err != nil {
		f.d.Log.Warn("évaluation des alertes", "err", err)
		return
	}
	for _, ru := range rules {
		if err := f.evaluateRule(ctx, ru); err != nil {
			f.d.Log.Warn("règle d'alerte", "rule", ru.Name, "err", err)
		}
	}
}

func (f *feature) evaluateRule(ctx context.Context, ru Rule) error {
	ids, err := core.ResolveTargets(ctx, f.d.DB, ru.Targets)
	if err != nil {
		return err
	}
	violating := map[string]string{} // machine -> message
	if len(ids) > 0 {
		switch ru.Kind {
		case "metric":
			err = f.evalMetric(ctx, ru, ids, violating)
		case "offline":
			err = f.evalOffline(ctx, ru, ids, violating)
		case "service":
			err = f.evalService(ctx, ru, ids, violating)
		case "security":
			err = f.evalSecurity(ctx, ru, ids, violating)
		case "event":
			err = f.evalEvent(ctx, ru, ids, violating)
		}
		if err != nil {
			return err
		}
	}

	// Alertes ouvertes existantes pour la règle.
	open := map[string]string{}
	masked := map[string]bool{}
	rows, err := f.d.DB.Query(ctx, `SELECT a.id::text, a.machine_id::text, a.masked FROM alerts a WHERE a.rule_id=$1 AND a.state='open'`, ru.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, m string
		var mk bool
		if rows.Scan(&id, &m, &mk) == nil {
			open[m] = id
			masked[m] = mk
		}
	}
	rows.Close()

	hostnames := f.hostnames(ctx, violating, open)
	for m, msg := range violating {
		s := suppress(ctx, m)
		if id, ok := open[m]; ok {
			// 1.5 : alerte masquée par un parent en panne, parent revenu → alerte normale.
			if masked[m] && s.MaskedBy == "" && !s.Maintenance {
				tag, err := f.d.DB.Exec(ctx, `UPDATE alerts SET masked=false, masked_reason='' WHERE id=$1 AND masked`, id)
				if err == nil && tag.RowsAffected() > 0 {
					f.notify(ctx, ru, m, hostnames[m], msg, "open")
					fireAlert(ctx, AlertEvent{AlertID: id, Rule: ru, MachineID: m, Hostname: hostnames[m], Message: msg, State: "open"})
				}
			}
			continue
		}
		if s.Maintenance {
			continue // 1.5 : machine en maintenance, aucune alerte
		}
		var id string
		err := f.d.DB.QueryRow(ctx, `INSERT INTO alerts(rule_id, machine_id, severity, message, masked, masked_reason) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (rule_id, machine_id) WHERE state='open' DO NOTHING RETURNING id::text`, ru.ID, m, ru.Severity, msg, s.MaskedBy != "", s.MaskedBy).Scan(&id)
		if err != nil {
			continue // conflit : déjà ouverte
		}
		if s.MaskedBy != "" {
			continue // masquée : ni notification, ni incident, ni remédiation
		}
		f.notify(ctx, ru, m, hostnames[m], msg, "open")
		fireAlert(ctx, AlertEvent{AlertID: id, Rule: ru, MachineID: m, Hostname: hostnames[m], Message: msg, State: "open"})
	}
	for m, id := range open {
		if _, still := violating[m]; still {
			continue
		}
		tag, err := f.d.DB.Exec(ctx, `UPDATE alerts SET state='resolved', resolved_at=now() WHERE id=$1 AND state='open'`, id)
		if err == nil && tag.RowsAffected() > 0 && !masked[m] {
			f.notify(ctx, ru, m, hostnames[m], "Retour à la normale : "+ru.Name, "resolved")
			fireAlert(ctx, AlertEvent{AlertID: id, Rule: ru, MachineID: m, Hostname: hostnames[m], Message: "Retour à la normale : " + ru.Name, State: "resolved"})
		}
	}
	return nil
}

func (f *feature) hostnames(ctx context.Context, sets ...map[string]string) map[string]string {
	ids := []string{}
	for _, s := range sets {
		for k := range s {
			ids = append(ids, k)
		}
	}
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, hostname FROM machines WHERE id::text = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, h string
		if rows.Scan(&id, &h) == nil {
			out[id] = h
		}
	}
	return out
}

func (f *feature) notify(ctx context.Context, ru Rule, machineID, hostname, msg, state string) {
	if len(ru.ChannelIDs) == 0 {
		return
	}
	title := fmt.Sprintf("[%s] %s — %s", strings.ToUpper(ru.Severity), ru.Name, hostname)
	if state == "resolved" {
		title = "[RÉSOLU] " + ru.Name + " — " + hostname
	}
	n := Notification{Title: title, Message: msg, Severity: ru.Severity, Machine: hostname, MachineID: machineID, State: state,
		URL: strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/machines/" + machineID, Time: time.Now()}
	go f.n.SendToChannels(context.WithoutCancel(ctx), ru.ChannelIDs, n)
}

var metricLabels = map[string]string{"cpu": "CPU", "mem": "Mémoire", "disk": "Disque", "temp": "Température"}

func (f *feature) evalMetric(ctx context.Context, ru Rule, ids []string, out map[string]string) error {
	col := map[string]string{"cpu": "cpu", "mem": "mem", "disk": "disk", "temp": "temp"}[ru.Metric]
	if col == "" {
		return nil
	}
	agg := "min"
	if ru.Operator == "<" {
		agg = "max"
	}
	// La condition doit être vraie sur toute la fenêtre : on exige des échantillons
	// couvrant au moins 80 % de la durée et un min (ou max) au-delà du seuil.
	q := fmt.Sprintf(`SELECT machine_id::text, %s(%s), max(%s) FROM metrics
		WHERE machine_id::text = ANY($1) AND ts > now() - make_interval(mins => $2) AND %s IS NOT NULL
		GROUP BY machine_id HAVING min(ts) <= now() - make_interval(secs => $2 * 48)`, agg, col, col, col)
	rows, err := f.d.DB.Query(ctx, q, ids, ru.DurationMinutes)
	if err != nil {
		return err
	}
	defer rows.Close()
	unit := "%"
	if ru.Metric == "temp" {
		unit = " °C"
	}
	for rows.Next() {
		var m string
		var v, peak float64
		if rows.Scan(&m, &v, &peak) != nil {
			continue
		}
		if (ru.Operator == ">" && v > ru.Threshold) || (ru.Operator == "<" && v < ru.Threshold) {
			out[m] = fmt.Sprintf("%s %s %.0f%s depuis %d min (pic %.0f%s)", metricLabels[ru.Metric], ru.Operator, ru.Threshold, unit, ru.DurationMinutes, peak, unit)
		}
	}
	return rows.Err()
}

func (f *feature) evalOffline(ctx context.Context, ru Rule, ids []string, out map[string]string) error {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, last_seen FROM machines WHERE id::text = ANY($1) AND NOT revoked AND NOT online
		AND coalesce(last_seen, enrolled_at) < now() - make_interval(mins => $2)`, ids, ru.DurationMinutes)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		var seen *time.Time
		if rows.Scan(&m, &seen) != nil {
			continue
		}
		msg := "Machine hors ligne"
		if seen != nil {
			msg += " depuis " + seen.Local().Format("02/01/2006 15:04")
		}
		out[m] = msg
	}
	return rows.Err()
}

// debounce applique l'anti-rebond aux conditions instantanées.
func debounce(ruleID string, now time.Time, d time.Duration, current map[string]string, out map[string]string) {
	pending.mu.Lock()
	defer pending.mu.Unlock()
	prefix := ruleID + "|"
	for k := range pending.since {
		if strings.HasPrefix(k, prefix) {
			if _, ok := current[strings.TrimPrefix(k, prefix)]; !ok {
				delete(pending.since, k)
			}
		}
	}
	for m, msg := range current {
		k := prefix + m
		t, ok := pending.since[k]
		if !ok {
			pending.since[k] = now
			t = now
		}
		if now.Sub(t) >= d {
			out[m] = msg
		}
	}
}

func (f *feature) statusRows(ctx context.Context, ids []string, col string, fn func(m string, raw []byte)) error {
	rows, err := f.d.DB.Query(ctx, `SELECT s.machine_id::text, s.`+col+` FROM machine_status s JOIN machines m ON m.id=s.machine_id
		WHERE s.machine_id::text = ANY($1) AND NOT m.revoked AND m.online`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		var raw []byte
		if rows.Scan(&m, &raw) == nil {
			fn(m, raw)
		}
	}
	return rows.Err()
}

func (f *feature) evalService(ctx context.Context, ru Rule, ids []string, out map[string]string) error {
	current := map[string]string{}
	err := f.statusRows(ctx, ids, "services", func(m string, raw []byte) {
		var list []proto.ServiceStatus
		_ = json.Unmarshal(raw, &list)
		for _, s := range list {
			if strings.EqualFold(s.Name, ru.Param) {
				switch {
				case !s.Exists:
					current[m] = "Service « " + ru.Param + " » introuvable"
				case !s.Running:
					current[m] = "Service « " + ru.Param + " » arrêté"
				}
			}
		}
	})
	if err != nil {
		return err
	}
	debounce(ru.ID, time.Now(), time.Duration(ru.DurationMinutes)*time.Minute, current, out)
	return nil
}

func (f *feature) evalSecurity(ctx context.Context, ru Rule, ids []string, out map[string]string) error {
	label, ok := SecurityChecks[ru.Param]
	if !ok {
		return fmt.Errorf("contrôle de sécurité inconnu %q", ru.Param)
	}
	current := map[string]string{}
	err := f.statusRows(ctx, ids, "security", func(m string, raw []byte) {
		var s proto.SecurityState
		if json.Unmarshal(raw, &s) == nil && securityViolated(ru.Param, s) {
			current[m] = label
		}
	})
	if err != nil {
		return err
	}
	debounce(ru.ID, time.Now(), time.Duration(ru.DurationMinutes)*time.Minute, current, out)
	return nil
}

// evalEvent : alerte tant qu'un événement correspondant est apparu dans la
// fenêtre. param = numéro d'événement ou texte recherché (source/message).
func (f *feature) evalEvent(ctx context.Context, ru Rule, ids []string, out map[string]string) error {
	args := []any{ids, ru.DurationMinutes}
	cond := ""
	if n, err := strconv.Atoi(strings.TrimSpace(ru.Param)); err == nil {
		args = append(args, n)
		cond = "event_id = $3"
	} else {
		args = append(args, core.LikePattern(ru.Param))
		cond = "(message ILIKE $3 OR source ILIKE $3)"
	}
	rows, err := f.d.DB.Query(ctx, `SELECT machine_id::text, count(*), (array_agg(message ORDER BY ts DESC))[1] FROM machine_events
		WHERE machine_id::text = ANY($1) AND ts > now() - make_interval(mins => $2) AND `+cond+` GROUP BY machine_id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var m, last string
		var n int
		if rows.Scan(&m, &n, &last) != nil {
			continue
		}
		if len(last) > 300 {
			last = last[:300] + "…"
		}
		out[m] = fmt.Sprintf("%d événement(s) « %s » : %s", n, ru.Param, last)
	}
	return rows.Err()
}
