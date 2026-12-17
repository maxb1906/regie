package monitoring

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/jobs"
)

// Remédiation automatique (1.5) : à l'ouverture d'une alerte de règle, le script
// choisi est lancé sur la machine, au plus N fois par 24 h (N = 1 à 5). Chaque
// étape est notée dans l'incident lié (événement « alert.note »).

// RemediationActor : acteur des jobs de remédiation (audit).
const RemediationActor = "Régie (remédiation)"

// AlertNote : note à ajouter à l'incident ouvert pour (règle, machine).
type AlertNote struct {
	RuleID    string
	MachineID string
	Body      string
	Data      map[string]any
}

// RemediationAllowed : une exécution est-elle encore permise sur 24 h ?
func RemediationAllowed(runs24h, maxRuns int) bool {
	maxRuns = min(max(maxRuns, 1), 5)
	return runs24h < maxRuns
}

// scriptRunner : fourni par la fonctionnalité scripts.
type scriptRunner interface {
	RunLibraryScript(ctx context.Context, scriptID, machineID, source string) (jobID, name string, err error)
}

func (f *feature) note(ctx context.Context, ruleID, machineID, body string, data map[string]any) {
	f.d.Publish(ctx, "alert.note", AlertNote{RuleID: ruleID, MachineID: machineID, Body: body, Data: data})
}

// onAlertRemediate : rappel OnAlert.
func (f *feature) onAlertRemediate(ctx context.Context, ev AlertEvent) {
	if ev.State != "open" || ev.ProbeID != "" || ev.MachineID == "" || ev.Rule.RemediationScriptID == nil || *ev.Rule.RemediationScriptID == "" {
		return
	}
	// Au moins 2 s : l'incident est créé par un autre rappel du même événement.
	delay := time.Duration(max(ev.Rule.RemediationDelaySeconds, 2)) * time.Second
	ctx = context.WithoutCancel(ctx)
	go func() {
		time.Sleep(delay)
		if err := f.remediate(ctx, ev); err != nil {
			f.d.Log.Warn("remédiation automatique", "rule", ev.Rule.Name, "machine", ev.MachineID, "err", err)
		}
	}()
}

func (f *feature) remediate(ctx context.Context, ev AlertEvent) error {
	ru := ev.Rule
	var open bool
	if err := f.d.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM alerts WHERE id=$1 AND state='open' AND NOT masked)`, ev.AlertID).Scan(&open); err != nil || !open {
		return err // alerte résolue pendant le délai : rien à faire
	}
	ctx = core.WithActor(ctx, core.Actor{Username: RemediationActor})
	var runID string
	var allowed bool
	var runs int
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "remediation:"+ru.ID+":"+ev.MachineID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM remediation_runs WHERE rule_id=$1 AND machine_id=$2 AND NOT skipped
			AND ran_at > now() - interval '24 hours'`, ru.ID, ev.MachineID).Scan(&runs); err != nil {
			return err
		}
		allowed = RemediationAllowed(runs, ru.RemediationMaxRuns)
		return tx.QueryRow(ctx, `INSERT INTO remediation_runs(rule_id, machine_id, alert_id, skipped) VALUES ($1,$2,$3,$4) RETURNING id::text`,
			ru.ID, ev.MachineID, ev.AlertID, !allowed).Scan(&runID)
	})
	if err != nil {
		return err
	}
	if !allowed {
		f.note(ctx, ru.ID, ev.MachineID, fmt.Sprintf("Remédiation automatique non relancée : plafond de %d exécution(s) sur 24 h atteint pour cette machine.",
			min(max(ru.RemediationMaxRuns, 1), 5)), map[string]any{"remediation_run": runID})
		return nil
	}
	runner, ok := f.d.Service("scripts").(scriptRunner)
	if !ok {
		return fmt.Errorf("fonctionnalité scripts indisponible")
	}
	jobID, name, err := runner.RunLibraryScript(ctx, *ru.RemediationScriptID, ev.MachineID, "remediation:"+runID)
	if err != nil {
		_, _ = f.d.DB.Exec(ctx, `UPDATE remediation_runs SET output=$2, finished_at=now() WHERE id=$1`, runID, "Lancement impossible : "+err.Error())
		f.note(ctx, ru.ID, ev.MachineID, "Remédiation automatique : lancement impossible ("+err.Error()+").", nil)
		return err
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE remediation_runs SET job_id=$2 WHERE id=$1`, runID, jobID)
	_ = f.d.Audit.Record(ctx, "alert.remediation", ru.Name, ev.MachineID, map[string]any{"script": name, "job_id": jobID, "alert_id": ev.AlertID, "run": runs + 1})
	f.note(ctx, ru.ID, ev.MachineID, fmt.Sprintf("Remédiation automatique lancée : script « %s » (exécution %d sur %d autorisées en 24 h).",
		name, runs+1, min(max(ru.RemediationMaxRuns, 1), 5)), map[string]any{"job_id": jobID})
	return nil
}

// Excerpt : fin de la sortie d'un script, limitée à n caractères.
func Excerpt(out string, n int) string {
	out = strings.TrimSpace(out)
	r := []rune(out)
	if len(r) <= n {
		return out
	}
	return "…" + string(r[len(r)-n:])
}

// onRemediationResult : résultat d'un job de remédiation → note dans l'incident.
func (f *feature) onRemediationResult(ctx context.Context, res jobs.Result) {
	runID, ok := strings.CutPrefix(res.Source, "remediation:")
	if !ok {
		return
	}
	out := Excerpt(res.Output, 1500)
	if res.Error != "" {
		out = strings.TrimSpace(res.Error + "\n" + out)
	}
	var ruleID, machineID string
	err := f.d.DB.QueryRow(ctx, `UPDATE remediation_runs SET exit_code=$2, output=$3, finished_at=now() WHERE id=$1
		RETURNING rule_id::text, machine_id::text`, runID, res.ExitCode, out).Scan(&ruleID, &machineID)
	if err != nil {
		return
	}
	verdict := "terminée"
	if res.Status != proto.StatusSuccess && res.Status != "" {
		verdict = "en échec (" + res.Status + ")"
	}
	body := fmt.Sprintf("Remédiation automatique %s : code retour %d.", verdict, res.ExitCode)
	if out != "" {
		body += "\n\n```\n" + out + "\n```"
	}
	f.note(ctx, ruleID, machineID, body, map[string]any{"job_id": res.JobID, "exit_code": res.ExitCode})
}
