// Package monitoring (lot L13) : métriques (CPU, RAM, disque, température),
// services surveillés, journaux d'événements filtrés, état de sécurité,
// règles d'alerte avec anti-rebond, notifications (e-mail, webhook, Teams,
// ntfy, Home Assistant) et tableau de bord.
package monitoring

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "monitoring", Order: 5, Register: register, Start: start})
}

type feature struct {
	d *deps.Deps
	n *Notifier
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d, n: newNotifier(d)}
	d.Provide("notifier", f.n)
	OnAlert(f.onAlertRemediate)
	d.Jobs.OnResult(proto.ModuleExec, f.onRemediationResult)
	d.Hub.HandleReport(proto.ReportMetrics, f.onMetrics)
	d.Hub.HandleReport(proto.ReportServices, f.onServices)
	d.Hub.HandleReport(proto.ReportEvents, f.onEvents)
	d.Hub.HandleReport(proto.ReportSecurity, f.onSecurity)
	d.Hub.HandleReport(proto.ReportInventory, f.onInventory)
	d.Hub.OnConnect(func(ctx context.Context, machineID string, _ proto.Hello) { f.pushWatch(ctx, machineID) })

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("monitoring.read"))
		r.Get("/api/dashboard", f.dashboard)
		r.Get("/api/machines/{id}/metrics", f.machineMetrics)
		r.Get("/api/machines/{id}/events", f.machineEvents)
		r.Get("/api/machines/{id}/status", f.machineStatus)
		r.Get("/api/monitoring/watch", f.listWatch)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("alerts.read"))
		r.Get("/api/alerts", f.listAlerts)
		r.Get("/api/alerts/rules", f.listRules)
		r.Get("/api/alerts/channels", f.listChannels)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("alerts.write"))
		r.Post("/api/alerts/{id}/ack", f.ackAlert)
		r.Post("/api/alerts/rules", f.saveRule)
		r.Put("/api/alerts/rules/{id}", f.saveRule)
		r.Delete("/api/alerts/rules/{id}", f.deleteRule)
		r.Post("/api/monitoring/watch", f.saveWatch)
		r.Put("/api/monitoring/watch/{id}", f.saveWatch)
		r.Delete("/api/monitoring/watch/{id}", f.deleteWatch)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Post("/api/alerts/channels", f.saveChannel)
		r.Put("/api/alerts/channels/{id}", f.saveChannel)
		r.Delete("/api/alerts/channels/{id}", f.deleteChannel)
		r.Post("/api/alerts/channels/{id}/test", f.testChannel)
		r.Get("/api/settings/smtp", f.getSMTP)
		r.Put("/api/settings/smtp", f.putSMTP)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d, n: newNotifier(d)}
	if n, ok := d.Service("notifier").(*Notifier); ok {
		f.n = n
	}
	d.Every(ctx, "alerts.evaluate", 30*time.Second, time.Minute, f.evaluate)
	d.Every(ctx, "monitoring.retention", 10*time.Minute, 6*time.Hour, func(ctx context.Context) {
		_, _ = d.DB.Exec(ctx, `DELETE FROM metrics WHERE ts < now() - make_interval(days => $1)`, d.Cfg.MetricsRetentionDays)
		_, _ = d.DB.Exec(ctx, `DELETE FROM machine_events WHERE ts < now() - make_interval(days => $1)`, d.Cfg.EventsRetentionDays)
		_, _ = d.DB.Exec(ctx, `DELETE FROM alerts WHERE state='resolved' AND resolved_at < now() - interval '90 days'`)
	})
}

// ---------- Rapports des agents ----------

func (f *feature) onMetrics(ctx context.Context, machineID string, data json.RawMessage) {
	var m proto.Metrics
	if json.Unmarshal(data, &m) != nil {
		return
	}
	var temp any
	if m.TempMaxC > 0 {
		temp = m.TempMaxC
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO metrics(machine_id, ts, cpu, cpu_max, mem, disk, temp) VALUES ($1, date_trunc('second', now()), $2,$3,$4,$5,$6)
		ON CONFLICT DO NOTHING`, machineID, m.CPUAvg, m.CPUMax, m.MemPct, m.DiskMaxPct, temp)
	_, _ = f.d.DB.Exec(ctx, `UPDATE machines SET cpu_pct=$2, mem_pct=$3, last_seen=now() WHERE id=$1`, machineID, m.CPUAvg, m.MemPct)
}

func (f *feature) onServices(ctx context.Context, machineID string, data json.RawMessage) {
	var s proto.ServicesReport
	if json.Unmarshal(data, &s) != nil {
		return
	}
	b, _ := json.Marshal(core.NonNil(s.Services))
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO machine_status(machine_id, services) VALUES ($1,$2)
		ON CONFLICT (machine_id) DO UPDATE SET services=EXCLUDED.services, updated_at=now()`, machineID, b)
}

func (f *feature) onSecurity(ctx context.Context, machineID string, data json.RawMessage) {
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO machine_status(machine_id, security) VALUES ($1,$2)
		ON CONFLICT (machine_id) DO UPDATE SET security=EXCLUDED.security, updated_at=now()`, machineID, []byte(data))
}

func (f *feature) onInventory(ctx context.Context, machineID string, data json.RawMessage) {
	var inv struct {
		Security    json.RawMessage `json:"security"`
		LocalAdmins []string        `json:"local_admins"`
	}
	if json.Unmarshal(data, &inv) != nil || len(inv.Security) == 0 {
		return
	}
	var sec map[string]any
	_ = json.Unmarshal(inv.Security, &sec)
	if sec == nil {
		sec = map[string]any{}
	}
	sec["local_admins"] = core.NonNil(inv.LocalAdmins)
	b, _ := json.Marshal(sec)
	f.onSecurity(ctx, machineID, b)
}

func (f *feature) onEvents(ctx context.Context, machineID string, data json.RawMessage) {
	var rep proto.EventsReport
	if json.Unmarshal(data, &rep) != nil {
		return
	}
	for _, e := range rep.Events {
		msg := e.Message
		if len(msg) > 4000 {
			msg = msg[:4000]
		}
		_, _ = f.d.DB.Exec(ctx, `INSERT INTO machine_events(machine_id, ts, source, level, event_id, log, message)
			SELECT $1, to_timestamp($2), $3, $4, $5, $6, $7
			WHERE NOT EXISTS (SELECT 1 FROM machine_events WHERE machine_id=$1 AND ts=to_timestamp($2) AND source=$3 AND coalesce(event_id,0)=$5)`,
			machineID, e.Time, e.Source, e.Level, e.EventID, e.Log, msg)
	}
}

// ---------- Surveillance des services ----------

type watchConfig struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Targets    core.Targets `json:"targets"`
	Services   []string     `json:"services"`
	EventLevel string       `json:"event_level"`
}

func (f *feature) loadWatch(ctx context.Context) ([]watchConfig, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, name, targets, services, event_level FROM watch_configs ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []watchConfig{}
	for rows.Next() {
		var w watchConfig
		var t []byte
		if err := rows.Scan(&w.ID, &w.Name, &t, &w.Services, &w.EventLevel); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(t, &w.Targets)
		out = append(out, w)
	}
	return out, rows.Err()
}

// pushWatch envoie à l'agent la liste fusionnée des services surveillés.
func (f *feature) pushWatch(ctx context.Context, machineID string) {
	list, err := f.loadWatch(ctx)
	if err != nil {
		return
	}
	cfg := proto.WatchConfig{Services: []string{}, EventLevel: "error", MaxEvents: 200}
	for _, w := range list {
		if ok, _ := core.MachineMatches(ctx, f.d.DB, w.Targets, machineID); !ok {
			continue
		}
		for _, s := range w.Services {
			if !slices.Contains(cfg.Services, s) {
				cfg.Services = append(cfg.Services, s)
			}
		}
		if w.EventLevel == "warning" {
			cfg.EventLevel = "warning"
		}
	}
	raw, _ := json.Marshal(cfg)
	_ = f.d.Hub.SendTyped(machineID, proto.TypeJobRequest, proto.JobRequest{JobID: "rpc:watch-" + proto.NewID(), Module: proto.ModuleMonitor, Action: proto.MonitorSetWatch, Payload: raw, TimeoutSeconds: 60})
}

func (f *feature) listWatch(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadWatch(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) saveWatch(w http.ResponseWriter, r *http.Request) {
	var in watchConfig
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	if in.EventLevel != "warning" {
		in.EventLevel = "error"
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	t, _ := json.Marshal(in.Targets)
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO watch_configs(name, targets, services, event_level) VALUES ($1,$2,$3,$4) RETURNING id::text`,
			in.Name, t, core.NonNil(in.Services), in.EventLevel).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE watch_configs SET name=$2, targets=$3, services=$4, event_level=$5 WHERE id=$1`, id, in.Name, t, core.NonNil(in.Services), in.EventLevel)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.watch_save", in.Name, "", in)
	go func() {
		ctx := context.Background()
		ids, _ := core.ResolveTargets(ctx, f.d.DB, in.Targets)
		for _, m := range ids {
			if f.d.Hub.Online(m) {
				f.pushWatch(ctx, m)
			}
		}
	}()
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteWatch(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM watch_configs WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "monitoring.watch_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Consultation ----------

func (f *feature) machineMetrics(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	if hours <= 0 || hours > 24*90 {
		hours = 24
	}
	// Agrégation en ~200 points maximum.
	bucket := max(60, hours*3600/200)
	rows, err := f.d.DB.Query(r.Context(), `SELECT to_timestamp(floor(extract(epoch FROM ts)/$3)*$3) AS b,
		round(avg(cpu)::numeric,1)::float8, round(max(cpu_max)::numeric,1)::float8, round(avg(mem)::numeric,1)::float8, round(max(disk)::numeric,1)::float8, round(max(temp)::numeric,1)::float8
		FROM metrics WHERE machine_id=$1 AND ts > now() - make_interval(hours => $2) GROUP BY b ORDER BY b`, id, hours, bucket)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type pt struct {
		T      time.Time `json:"t"`
		CPU    float64   `json:"cpu"`
		CPUMax float64   `json:"cpu_max"`
		Mem    float64   `json:"mem"`
		Disk   float64   `json:"disk"`
		Temp   *float64  `json:"temp"`
	}
	out := []pt{}
	for rows.Next() {
		var p pt
		if err := rows.Scan(&p.T, &p.CPU, &p.CPUMax, &p.Mem, &p.Disk, &p.Temp); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, p)
	}
	core.OK(w, out)
}

func (f *feature) machineEvents(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	args := []any{id}
	where := "machine_id=$1"
	if v := r.URL.Query().Get("q"); v != "" {
		args = append(args, core.LikePattern(v))
		where += fmt.Sprintf(" AND (message ILIKE $%d OR source ILIKE $%d)", len(args), len(args))
	}
	if v := r.URL.Query().Get("level"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND level=$%d", len(args))
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT ts, source, level, event_id, log, message FROM machine_events WHERE `+where+` ORDER BY ts DESC LIMIT 500`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type ev struct {
		TS      time.Time `json:"ts"`
		Source  string    `json:"source"`
		Level   string    `json:"level"`
		EventID *int32    `json:"event_id"`
		Log     string    `json:"log"`
		Message string    `json:"message"`
	}
	out := []ev{}
	for rows.Next() {
		var e ev
		if err := rows.Scan(&e.TS, &e.Source, &e.Level, &e.EventID, &e.Log, &e.Message); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, e)
	}
	core.OK(w, out)
}

func (f *feature) machineStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var services, security json.RawMessage
	var at *time.Time
	_ = f.d.DB.QueryRow(r.Context(), `SELECT services, security, updated_at FROM machine_status WHERE machine_id=$1`, id).Scan(&services, &security, &at)
	if services == nil {
		services = json.RawMessage("[]")
	}
	if security == nil {
		security = json.RawMessage("{}")
	}
	core.OK(w, map[string]any{"services": services, "security": security, "updated_at": at})
}

func (f *feature) dashboard(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	ctx := r.Context()
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	out := map[string]any{}
	var total, online int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE online) FROM machines m WHERE NOT revoked AND `+scope, args...).Scan(&total, &online)
	out["machines"] = map[string]int{"total": total, "online": online, "offline": total - online}

	byOS := map[string]int{}
	if rows, err := f.d.DB.Query(ctx, `SELECT coalesce(nullif(os,''),'inconnu'), count(*) FROM machines m WHERE NOT revoked AND `+scope+` GROUP BY 1`, args...); err == nil {
		for rows.Next() {
			var o string
			var n int
			if rows.Scan(&o, &n) == nil {
				byOS[o] = n
			}
		}
		rows.Close()
	}
	out["by_os"] = byOS

	alerts := map[string]int{"critical": 0, "warning": 0, "info": 0}
	if rows, err := f.d.DB.Query(ctx, `SELECT a.severity, count(*) FROM alerts a LEFT JOIN machines m ON m.id=a.machine_id WHERE a.state='open' AND (a.machine_id IS NULL OR `+scope+`) GROUP BY 1`, args...); err == nil {
		for rows.Next() {
			var s string
			var n int
			if rows.Scan(&s, &n) == nil {
				alerts[s] = n
			}
		}
		rows.Close()
	}
	out["alerts"] = alerts

	var jobsOK, jobsKO, jobsRunning int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE t.status='success'), count(*) FILTER (WHERE t.status IN ('failed','timeout')),
		count(*) FILTER (WHERE t.status IN ('pending','sent','running'))
		FROM job_targets t JOIN jobs j ON j.id=t.job_id JOIN machines m ON m.id=t.machine_id WHERE j.created_at > now() - interval '24 hours' AND `+scope, args...).Scan(&jobsOK, &jobsKO, &jobsRunning)
	out["jobs_24h"] = map[string]int{"success": jobsOK, "failed": jobsKO, "running": jobsRunning}

	var patchMachines, patchMissing, rebootPending int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(DISTINCT pm.machine_id), count(*) FROM patches_missing pm JOIN machines m ON m.id=pm.machine_id WHERE NOT m.revoked AND `+scope, args...).Scan(&patchMachines, &patchMissing)
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM patch_state ps JOIN machines m ON m.id=ps.machine_id WHERE ps.pending_reboot AND NOT m.revoked AND `+scope, args...).Scan(&rebootPending)
	out["patches"] = map[string]int{"machines_missing": patchMachines, "missing": patchMissing, "reboot_pending": rebootPending}

	var polOK, polKO int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE c.compliant), count(*) FILTER (WHERE NOT c.compliant) FROM policy_compliance c JOIN machines m ON m.id=c.machine_id WHERE `+scope, args...).Scan(&polOK, &polKO)
	out["policies"] = map[string]int{"compliant": polOK, "non_compliant": polKO}

	type top struct {
		ID       string  `json:"id"`
		Hostname string  `json:"hostname"`
		Value    float64 `json:"value"`
	}
	topQuery := func(q string) []top {
		res := []top{}
		rows, err := f.d.DB.Query(ctx, q, args...)
		if err != nil {
			return res
		}
		defer rows.Close()
		for rows.Next() {
			var t top
			if rows.Scan(&t.ID, &t.Hostname, &t.Value) == nil {
				res = append(res, t)
			}
		}
		return res
	}
	out["top_cpu"] = topQuery(`SELECT m.id::text, m.hostname, m.cpu_pct FROM machines m WHERE m.online AND m.cpu_pct IS NOT NULL AND NOT m.revoked AND ` + scope + ` ORDER BY m.cpu_pct DESC LIMIT 5`)
	out["disk_full"] = topQuery(`SELECT m.id::text, m.hostname, x.disk FROM machines m JOIN LATERAL (SELECT disk FROM metrics WHERE machine_id=m.id ORDER BY ts DESC LIMIT 1) x ON true
		WHERE NOT m.revoked AND x.disk >= 85 AND ` + scope + ` ORDER BY x.disk DESC LIMIT 10`)
	out["offline_long"] = topQuery(`SELECT m.id::text, m.hostname, extract(epoch FROM now() - m.last_seen)/86400 FROM machines m
		WHERE NOT m.online AND NOT m.revoked AND m.last_seen < now() - interval '7 days' AND ` + scope + ` ORDER BY m.last_seen LIMIT 10`)
	out["agents_online"] = f.d.Hub.OnlineCount()
	core.OK(w, out)
}

// ---------- Alertes ----------

type alertView struct {
	ID             string     `json:"id"`
	RuleID         *string    `json:"rule_id"`
	RuleName       *string    `json:"rule_name"`
	MachineID      *string    `json:"machine_id"`
	Hostname       *string    `json:"hostname"`
	Severity       string     `json:"severity"`
	Message        string     `json:"message"`
	State          string     `json:"state"`
	Acknowledged   bool       `json:"acknowledged"`
	AcknowledgedBy string     `json:"acknowledged_by"`
	OpenedAt       time.Time  `json:"opened_at"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	ProbeID        *string    `json:"probe_id"`
	ProbeName      *string    `json:"probe_name"`
	Masked         bool       `json:"masked"`
	MaskedReason   string     `json:"masked_reason"`
}

func (f *feature) listAlerts(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	where := "(a.machine_id IS NULL OR " + scope + ")"
	where += " AND (a.probe_id IS NULL OR pr.group_id IS NULL OR " + p.Scope("pr.group_id", &args) + ")"
	switch r.URL.Query().Get("state") {
	case "open":
		where += " AND a.state='open'"
	case "resolved":
		where += " AND a.state='resolved'"
	}
	if v := r.URL.Query().Get("machine_id"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND a.machine_id::text=$%d", len(args))
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT a.id::text, a.rule_id::text, ru.name, a.machine_id::text, m.hostname, a.severity, a.message, a.state, a.acknowledged,
		a.acknowledged_by, a.opened_at, a.resolved_at, a.probe_id::text, pr.name, a.masked, a.masked_reason
		FROM alerts a LEFT JOIN alert_rules ru ON ru.id=a.rule_id LEFT JOIN machines m ON m.id=a.machine_id LEFT JOIN probes pr ON pr.id=a.probe_id
		WHERE `+where+` ORDER BY a.state='open' DESC, a.opened_at DESC LIMIT 500`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []alertView{}
	for rows.Next() {
		var a alertView
		if err := rows.Scan(&a.ID, &a.RuleID, &a.RuleName, &a.MachineID, &a.Hostname, &a.Severity, &a.Message, &a.State, &a.Acknowledged, &a.AcknowledgedBy, &a.OpenedAt, &a.ResolvedAt, &a.ProbeID, &a.ProbeName, &a.Masked, &a.MaskedReason); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	core.OK(w, out)
}

func (f *feature) ackAlert(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	tag, err := f.d.DB.Exec(r.Context(), `UPDATE alerts SET acknowledged=true, acknowledged_by=$2 WHERE id=$1`, chi.URLParam(r, "id"), p.Username)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrNotFound("Alerte introuvable"))
		return
	}
	_ = f.d.Audit.Record(r.Context(), "alert.ack", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// Rule : règle d'alerte.
type Rule struct {
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Kind            string       `json:"kind"`
	Metric          string       `json:"metric"`
	Operator        string       `json:"operator"`
	Threshold       float64      `json:"threshold"`
	DurationMinutes int          `json:"duration_minutes"`
	Param           string       `json:"param"`
	Severity        string       `json:"severity"`
	Targets         core.Targets `json:"targets"`
	ChannelIDs      []string     `json:"channel_ids"`
	Enabled         bool         `json:"enabled"`
	// v1.1 : incident créé à l'ouverture de l'alerte (L19).
	CreateIncident      bool `json:"create_incident"`
	IncidentPriority    int  `json:"incident_priority"`
	IncidentAutoResolve bool `json:"incident_auto_resolve"`
	// 1.5 : remédiation automatique (script lancé à l'ouverture de l'alerte).
	RemediationScriptID     *string `json:"remediation_script_id"`
	RemediationMaxRuns      int     `json:"remediation_max_runs"`      // par machine sur 24 h (1 à 5)
	RemediationDelaySeconds int     `json:"remediation_delay_seconds"` // délai avant exécution
}

func (f *feature) loadRules(ctx context.Context, onlyEnabled bool) ([]Rule, error) {
	q := `SELECT id::text, name, kind, metric, operator, threshold, duration_minutes, param, severity, targets, channel_ids::text[], enabled,
		create_incident, incident_priority, incident_auto_resolve, remediation_script_id::text, remediation_max_runs, remediation_delay_seconds FROM alert_rules`
	if onlyEnabled {
		q += " WHERE enabled"
	}
	rows, err := f.d.DB.Query(ctx, q+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var ru Rule
		var t []byte
		var th float32
		if err := rows.Scan(&ru.ID, &ru.Name, &ru.Kind, &ru.Metric, &ru.Operator, &th, &ru.DurationMinutes, &ru.Param, &ru.Severity, &t, &ru.ChannelIDs, &ru.Enabled,
			&ru.CreateIncident, &ru.IncidentPriority, &ru.IncidentAutoResolve, &ru.RemediationScriptID, &ru.RemediationMaxRuns, &ru.RemediationDelaySeconds); err != nil {
			return nil, err
		}
		ru.Threshold = float64(th)
		_ = json.Unmarshal(t, &ru.Targets)
		ru.ChannelIDs = core.NonNil(ru.ChannelIDs)
		out = append(out, ru)
	}
	return out, rows.Err()
}

func (f *feature) listRules(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadRules(r.Context(), false)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) saveRule(w http.ResponseWriter, r *http.Request) {
	var in Rule
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	if !slices.Contains([]string{"metric", "offline", "service", "security", "event"}, in.Kind) {
		core.Fail(w, r, core.ErrBadRequest("Type de règle invalide"))
		return
	}
	if in.Kind == "metric" && !slices.Contains([]string{"cpu", "mem", "disk", "temp"}, in.Metric) {
		core.Fail(w, r, core.ErrBadRequest("Métrique invalide"))
		return
	}
	if !slices.Contains([]string{">", "<"}, in.Operator) {
		in.Operator = ">"
	}
	if !slices.Contains([]string{"info", "warning", "critical"}, in.Severity) {
		in.Severity = "warning"
	}
	if in.DurationMinutes <= 0 {
		in.DurationMinutes = 5
	}
	if (in.Kind == "service" || in.Kind == "security" || in.Kind == "event") && in.Param == "" {
		core.Fail(w, r, core.ErrBadRequest("Paramètre obligatoire pour ce type de règle"))
		return
	}
	if in.IncidentPriority < 1 || in.IncidentPriority > 20 {
		in.IncidentPriority = 3
	}
	if in.Targets.Empty() {
		in.Targets = core.Targets{All: true}
	}
	if in.RemediationScriptID != nil && *in.RemediationScriptID == "" {
		in.RemediationScriptID = nil
	}
	in.RemediationMaxRuns = min(max(in.RemediationMaxRuns, 1), 5)
	in.RemediationDelaySeconds = min(max(in.RemediationDelaySeconds, 0), 3600)
	if in.RemediationScriptID != nil && !rbac.From(r.Context()).Can("scripts.run") {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : scripts.run (remédiation)"))
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	t, _ := json.Marshal(in.Targets)
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO alert_rules(name, kind, metric, operator, threshold, duration_minutes, param, severity, targets, channel_ids, enabled,
			create_incident, incident_priority, incident_auto_resolve, remediation_script_id, remediation_max_runs, remediation_delay_seconds)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text[]::uuid[],$11,$12,$13,$14,$15,$16,$17) RETURNING id::text`,
			in.Name, in.Kind, in.Metric, in.Operator, in.Threshold, in.DurationMinutes, in.Param, in.Severity, t, core.NonNil(in.ChannelIDs), in.Enabled,
			in.CreateIncident, in.IncidentPriority, in.IncidentAutoResolve, in.RemediationScriptID, in.RemediationMaxRuns, in.RemediationDelaySeconds).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE alert_rules SET name=$2, kind=$3, metric=$4, operator=$5, threshold=$6, duration_minutes=$7, param=$8, severity=$9,
			targets=$10, channel_ids=$11::text[]::uuid[], enabled=$12,
			create_incident=$13, incident_priority=$14, incident_auto_resolve=$15,
			remediation_script_id=$16, remediation_max_runs=$17, remediation_delay_seconds=$18 WHERE id=$1`,
			id, in.Name, in.Kind, in.Metric, in.Operator, in.Threshold, in.DurationMinutes, in.Param, in.Severity, t, core.NonNil(in.ChannelIDs), in.Enabled,
			in.CreateIncident, in.IncidentPriority, in.IncidentAutoResolve, in.RemediationScriptID, in.RemediationMaxRuns, in.RemediationDelaySeconds)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "alert.rule_save", in.Name, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteRule(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM alert_rules WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "alert.rule_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Canaux ----------

type channelView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Enabled   bool      `json:"enabled"`
	Target    string    `json:"target"` // destination masquée
	CreatedAt time.Time `json:"created_at"`
}

func maskURL(u string) string {
	if len(u) > 28 {
		return u[:24] + "…"
	}
	return u
}

func (f *feature) listChannels(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, name, kind, enabled, config_enc, created_at FROM alert_channels ORDER BY name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []channelView{}
	for rows.Next() {
		var c channelView
		var enc []byte
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Enabled, &enc, &c.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		var cfg ChannelConfig
		if f.d.Secrets.OpenJSON(enc, &cfg) == nil {
			if c.Kind == "email" {
				c.Target = strings.Join(cfg.Recipients, ", ")
			} else {
				c.Target = maskURL(cfg.URL)
			}
		}
		out = append(out, c)
	}
	core.OK(w, out)
}

func (f *feature) saveChannel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string        `json:"name"`
		Kind    string        `json:"kind"`
		Enabled bool          `json:"enabled"`
		Config  ChannelConfig `json:"config"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Name) == "" || !slices.Contains([]string{"email", "webhook", "teams", "ntfy", "homeassistant"}, in.Kind) {
		core.Fail(w, r, core.ErrBadRequest("Nom et type valides obligatoires"))
		return
	}
	id := chi.URLParam(r, "id")
	if id != "" && in.Config.URL == "" && len(in.Config.Recipients) == 0 {
		var enc []byte
		if err := f.d.DB.QueryRow(r.Context(), `SELECT config_enc FROM alert_channels WHERE id=$1`, id).Scan(&enc); err == nil {
			_ = f.d.Secrets.OpenJSON(enc, &in.Config)
		}
	}
	if in.Kind == "email" && len(in.Config.Recipients) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Au moins un destinataire"))
		return
	}
	if in.Kind != "email" && !strings.HasPrefix(in.Config.URL, "http") {
		core.Fail(w, r, core.ErrBadRequest("URL http(s) obligatoire"))
		return
	}
	enc, err := f.d.Secrets.SealJSON(in.Config)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO alert_channels(name, kind, config_enc, enabled) VALUES ($1,$2,$3,$4) RETURNING id::text`, in.Name, in.Kind, enc, in.Enabled).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE alert_channels SET name=$2, kind=$3, config_enc=$4, enabled=$5 WHERE id=$1`, id, in.Name, in.Kind, enc, in.Enabled)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "alert.channel_save", in.Name, "", map[string]any{"kind": in.Kind})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteChannel(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM alert_channels WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "alert.channel_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) testChannel(w http.ResponseWriter, r *http.Request) {
	var kind string
	var enc []byte
	if err := f.d.DB.QueryRow(r.Context(), `SELECT kind, config_enc FROM alert_channels WHERE id=$1`, chi.URLParam(r, "id")).Scan(&kind, &enc); err != nil {
		core.Fail(w, r, err)
		return
	}
	var cfg ChannelConfig
	if err := f.d.Secrets.OpenJSON(enc, &cfg); err != nil {
		core.Fail(w, r, err)
		return
	}
	msg := Notification{Title: "Test de notification Régie", Message: "Ce canal est correctement configuré.", Severity: "info", State: "open", URL: f.d.Cfg.PublicURL}
	if err := f.n.Send(r.Context(), kind, cfg, msg); err != nil {
		core.Fail(w, r, core.ErrBadRequest("Échec de l'envoi : "+err.Error()))
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) getSMTP(w http.ResponseWriter, r *http.Request) {
	var s SMTPSettings
	_, _ = core.GetSetting(r.Context(), f.d.DB, "smtp", &s)
	hasPw := len(s.PasswordEnc) > 0
	s.PasswordEnc, s.Password = nil, ""
	core.OK(w, map[string]any{"host": s.Host, "port": s.Port, "username": s.Username, "from": s.From, "security": s.Security, "has_password": hasPw})
}

func (f *feature) putSMTP(w http.ResponseWriter, r *http.Request) {
	var in SMTPSettings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	var old SMTPSettings
	_, _ = core.GetSetting(r.Context(), f.d.DB, "smtp", &old)
	if in.Password != "" {
		enc, err := f.d.Secrets.Seal([]byte(in.Password))
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		in.PasswordEnc = enc
	} else {
		in.PasswordEnc = old.PasswordEnc
	}
	in.Password = ""
	if err := core.SetSetting(r.Context(), f.d.DB, "smtp", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "settings.smtp", in.Host, "", map[string]any{"from": in.From, "username": in.Username})
	core.OK(w, map[string]any{"ok": true})
}
