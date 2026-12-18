// Package probes (1.5) : sondes exécutées par le serveur (ping, port TCP, HTTP,
// certificat TLS, débit d'interface SNMP), dépendances entre machines et
// sondes (alertes masquées quand le parent est en panne) et mode maintenance.
package probes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gosnmp/gosnmp"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/discovery"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "probes", Order: 31, Register: register, Start: start})
}

// KeepResults : durée de conservation de l'historique des sondes.
const KeepResults = 30 * 24 * time.Hour

// Kinds : types de sonde.
var Kinds = []string{"ping", "tcp", "http", "tls", "snmp_if"}

type feature struct {
	d        *deps.Deps
	ctx      context.Context
	inflight sync.Map
	sem      chan struct{}
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d, ctx: context.Background(), sem: make(chan struct{}, 16)}
	d.Provide("probes", f)
	monitoring.SetSuppressor(func(ctx context.Context, machineID string) monitoring.Suppression {
		return f.suppression(ctx, "machine", machineID)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("monitoring.read"))
		r.Get("/api/probes", f.list)
		r.Get("/api/probes/{id}", f.get)
		r.Get("/api/probes/{id}/results", f.results)
		r.Get("/api/monitoring/dependencies", f.listDeps)
		r.Get("/api/monitoring/maintenances", f.listMaint)
	})
	r.With(rbac.Require("machines.read")).Get("/api/machines/{id}/supervision", f.machineSupervision)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("alerts.write"))
		r.Post("/api/probes", f.save)
		r.Put("/api/probes/{id}", f.save)
		r.Delete("/api/probes/{id}", f.delete)
		r.Post("/api/probes/{id}/check", f.checkNow)
		r.Post("/api/probes/snmp-interfaces", f.snmpInterfaces)
		r.Post("/api/monitoring/dependencies", f.addDep)
		r.Delete("/api/monitoring/dependencies/{id}", f.deleteDep)
		r.Post("/api/monitoring/maintenances", f.addMaint)
		r.Post("/api/monitoring/maintenances/{id}/end", f.endMaint)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f, ok := d.Service("probes").(*feature)
	if !ok {
		return
	}
	f.ctx = ctx
	d.Every(ctx, "probes.run", 15*time.Second, 5*time.Second, f.tick)
	d.Every(ctx, "probes.cleanup", 20*time.Minute, 24*time.Hour, func(ctx context.Context) {
		_, _ = d.DB.Exec(ctx, `DELETE FROM probe_results WHERE at < $1`, time.Now().Add(-KeepResults))
		_, _ = d.DB.Exec(ctx, `DELETE FROM maintenances WHERE ends_at < $1`, time.Now().Add(-KeepResults))
	})
}

// ---------- Exécution ----------

type probeRow struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Kind             string          `json:"kind"`
	Target           string          `json:"target"`
	Port             int             `json:"port"`
	Params           Params          `json:"params"`
	IntervalSeconds  int             `json:"interval_seconds"`
	TimeoutMS        int             `json:"timeout_ms"`
	FailuresToAlert  int             `json:"failures_to_alert"`
	Severity         string          `json:"severity"`
	ChannelIDs       []string        `json:"channel_ids"`
	CreateIncident   bool            `json:"create_incident"`
	IncidentPriority int             `json:"incident_priority"`
	MachineID        *string         `json:"machine_id"`
	MachineName      *string         `json:"machine_name"`
	GroupID          *string         `json:"group_id"`
	GroupName        *string         `json:"group_name"`
	Enabled          bool            `json:"enabled"`
	Status           string          `json:"status"`
	LastValue        *float32        `json:"last_value"`
	LastMessage      string          `json:"last_message"`
	LastCheck        *time.Time      `json:"last_check"`
	Failures         int             `json:"failures"`
	Alerting         bool            `json:"alerting"`
	Masked           bool            `json:"masked"`
	Maintenance      bool            `json:"maintenance"`
	CreatedBy        string          `json:"created_by"`
	CreatedAt        time.Time       `json:"created_at"`
	state            json.RawMessage `json:"-"`
}

const probeSelect = `SELECT p.id::text, p.name, p.kind, p.target, p.port, p.params, p.interval_seconds, p.timeout_ms, p.failures_to_alert,
	p.severity, p.channel_ids::text[], p.create_incident, p.incident_priority, p.machine_id::text, m.hostname, p.group_id::text, g.name,
	p.enabled, p.status, p.last_value, p.last_message, p.last_check, p.failures,
	EXISTS(SELECT 1 FROM alerts a WHERE a.probe_id=p.id AND a.state='open'),
	EXISTS(SELECT 1 FROM alerts a WHERE a.probe_id=p.id AND a.state='open' AND a.masked),
	EXISTS(SELECT 1 FROM maintenances mt WHERE now() BETWEEN mt.starts_at AND mt.ends_at AND (
		(mt.scope_kind='probe' AND mt.scope_id=p.id) OR (mt.scope_kind='machine' AND mt.scope_id=p.machine_id)
		OR (mt.scope_kind='group' AND (mt.scope_id=p.group_id OR mt.scope_id=m.group_id)))),
	p.created_by, p.created_at, p.state
	FROM probes p LEFT JOIN machines m ON m.id=p.machine_id LEFT JOIN groups g ON g.id=p.group_id`

func scanProbe(row pgx.Row) (probeRow, error) {
	var p probeRow
	var params []byte
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.Target, &p.Port, &params, &p.IntervalSeconds, &p.TimeoutMS, &p.FailuresToAlert,
		&p.Severity, &p.ChannelIDs, &p.CreateIncident, &p.IncidentPriority, &p.MachineID, &p.MachineName, &p.GroupID, &p.GroupName,
		&p.Enabled, &p.Status, &p.LastValue, &p.LastMessage, &p.LastCheck, &p.Failures, &p.Alerting, &p.Masked, &p.Maintenance,
		&p.CreatedBy, &p.CreatedAt, &p.state)
	if err == nil {
		_ = json.Unmarshal(params, &p.Params)
		p.ChannelIDs = core.NonNil(p.ChannelIDs)
	}
	return p, err
}

func (f *feature) loadProbe(ctx context.Context, id string) (probeRow, error) {
	return scanProbe(f.d.DB.QueryRow(ctx, probeSelect+` WHERE p.id::text=$1`, id))
}

// tick : lance les sondes dues (une seule exécution à la fois par sonde).
func (f *feature) tick(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM probes WHERE enabled
		AND (last_check IS NULL OR last_check + make_interval(secs => interval_seconds) <= now())`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if _, busy := f.inflight.LoadOrStore(id, true); busy {
			continue
		}
		go func(id string) {
			defer f.inflight.Delete(id)
			f.sem <- struct{}{}
			defer func() { <-f.sem }()
			if _, err := f.run(f.ctx, id); err != nil && !errors.Is(err, context.Canceled) {
				f.d.Log.Warn("sonde", "id", id, "err", err)
			}
		}(id)
	}
}

func (f *feature) snmp() snmpGetter {
	return func(ctx context.Context, p Probe, oids []string) (map[string]uint64, error) {
		cred, err := discovery.LoadSNMPCred(ctx, f.d, p.Params.CredentialID)
		if err != nil {
			return nil, fmt.Errorf("identifiant SNMP : %w", err)
		}
		return snmpGet(func(target string) (*gosnmp.GoSNMP, error) {
			return discovery.NewSNMPClient(target, cred), nil
		})(ctx, p, oids)
	}
}

// run exécute une sonde, enregistre le résultat et ouvre / résout l'alerte.
func (f *feature) run(ctx context.Context, id string) (Result, error) {
	p, err := f.loadProbe(ctx, id)
	if err != nil {
		return Result{}, err
	}
	pr := Probe{ID: p.ID, Kind: p.Kind, Target: p.Target, Port: p.Port, Params: p.Params, Timeout: time.Duration(p.TimeoutMS) * time.Millisecond}
	_ = json.Unmarshal(p.state, &pr.State)
	res := Check(ctx, pr, f.snmp())
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	var state any
	if res.State != nil {
		state = res.State
	}
	var failures int
	err = f.d.DB.QueryRow(ctx, `UPDATE probes SET status=$2, failures=CASE WHEN $3 THEN 0 ELSE failures+1 END, last_value=$4, last_message=$5,
		last_check=now(), state=coalesce($6::jsonb, state) WHERE id=$1 RETURNING failures`,
		p.ID, map[bool]string{true: "ok", false: "fail"}[res.OK], res.OK, res.Value, res.Message, state).Scan(&failures)
	if err != nil {
		return res, err
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO probe_results(probe_id, ok, value, message) VALUES ($1,$2,$3,$4)`, p.ID, res.OK, res.Value, res.Message)

	alert := monitoring.ProbeAlert{ProbeID: p.ID, Name: p.Name, Target: p.Target, Severity: p.Severity, ChannelIDs: p.ChannelIDs,
		CreateIncident: p.CreateIncident, IncidentPriority: p.IncidentPriority,
		Message: fmt.Sprintf("Sonde %s (%s) : %s", p.Name, p.Target, res.Message)}
	if p.MachineID != nil {
		alert.MachineID = *p.MachineID
	}
	if res.OK {
		return res, monitoring.ResolveProbeAlert(ctx, f.d, alert)
	}
	if failures < p.FailuresToAlert {
		return res, nil
	}
	s := f.suppression(ctx, "probe", p.ID)
	if s.Maintenance {
		return res, nil
	}
	alert.MaskedBy = s.MaskedBy
	return res, monitoring.OpenProbeAlert(ctx, f.d, alert)
}

// ---------- API : sondes ----------

func (f *feature) scope(r *http.Request, args *[]any) string {
	p := rbac.From(r.Context())
	return "(p.group_id IS NULL OR " + p.Scope("p.group_id", args) + ")"
}

func (f *feature) visible(r *http.Request, id string) (probeRow, error) {
	p, err := f.loadProbe(r.Context(), id)
	if err != nil {
		return p, err
	}
	if p.GroupID != nil && !rbac.From(r.Context()).CanGroup(*p.GroupID) {
		return p, core.ErrNotFound("Sonde introuvable")
	}
	return p, nil
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	args := []any{}
	rows, err := f.d.DB.Query(r.Context(), probeSelect+` WHERE `+f.scope(r, &args)+` ORDER BY p.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []probeRow{}
	for rows.Next() {
		p, err := scanProbe(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, p)
	}
	core.OK(w, out)
}

func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	p, err := f.visible(r, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"probe": p, "parents": core.NonNil(f.parents(r.Context(), "probe", p.ID))})
}

type point struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Value   *float64  `json:"value"`
	Message string    `json:"message,omitempty"`
}

// results : historique (au plus ~500 points, regroupés au-delà).
func (f *feature) results(w http.ResponseWriter, r *http.Request) {
	p, err := f.visible(r, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	hours = min(max(hours, 1), 720)
	if hours == 1 && r.URL.Query().Get("hours") == "" {
		hours = 24
	}
	bucket := max(hours*3600/500, p.IntervalSeconds)
	rows, err := f.d.DB.Query(r.Context(), `SELECT date_bin(make_interval(secs => $3), at, 'epoch'::timestamptz) b, bool_and(ok), avg(value)::float8,
		(array_agg(message ORDER BY at DESC) FILTER (WHERE NOT ok))[1]
		FROM probe_results WHERE probe_id=$1 AND at > now() - make_interval(hours => $2) GROUP BY b ORDER BY b`, p.ID, hours, bucket)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []point{}
	for rows.Next() {
		var pt point
		var msg *string
		if err := rows.Scan(&pt.At, &pt.OK, &pt.Value, &msg); err != nil {
			core.Fail(w, r, err)
			return
		}
		if msg != nil {
			pt.Message = *msg
		}
		out = append(out, pt)
	}
	var total, ok int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*), count(*) FILTER (WHERE ok) FROM probe_results WHERE probe_id=$1 AND at > now() - make_interval(hours => $2)`,
		p.ID, hours).Scan(&total, &ok)
	var availability *float64
	if total > 0 {
		v := float64(ok) / float64(total) * 100
		availability = &v
	}
	core.OK(w, map[string]any{"points": out, "bucket_seconds": bucket, "availability": availability, "checks": total})
}

type probeInput struct {
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	Target           string   `json:"target"`
	Port             int      `json:"port"`
	Params           Params   `json:"params"`
	IntervalSeconds  int      `json:"interval_seconds"`
	TimeoutMS        int      `json:"timeout_ms"`
	FailuresToAlert  int      `json:"failures_to_alert"`
	Severity         string   `json:"severity"`
	ChannelIDs       []string `json:"channel_ids"`
	CreateIncident   bool     `json:"create_incident"`
	IncidentPriority int      `json:"incident_priority"`
	MachineID        *string  `json:"machine_id"`
	GroupID          *string  `json:"group_id"`
	Enabled          *bool    `json:"enabled"`
}

// Validate normalise et vérifie une sonde.
func (in *probeInput) Validate() error {
	in.Name, in.Target = strings.TrimSpace(in.Name), strings.TrimSpace(in.Target)
	if in.Name == "" {
		return core.ErrBadRequest("Nom obligatoire")
	}
	if !slices.Contains(Kinds, in.Kind) {
		return core.ErrBadRequest("Type de sonde invalide")
	}
	if in.Target == "" || strings.ContainsAny(in.Target, " \t\r\n") {
		return core.ErrBadRequest("Cible invalide")
	}
	switch in.Kind {
	case "http":
		u, err := url.Parse(in.Target)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return core.ErrBadRequest("Adresse invalide : http://… ou https://… attendu")
		}
		in.Port = 0
		if in.Params.ExpectStatus != 0 && (in.Params.ExpectStatus < 100 || in.Params.ExpectStatus > 599) {
			return core.ErrBadRequest("Code HTTP attendu invalide")
		}
	case "tcp":
		if in.Port < 1 || in.Port > 65535 {
			return core.ErrBadRequest("Port invalide (1 à 65535)")
		}
	case "tls":
		if in.Port == 0 {
			in.Port = 443
		}
		if in.Port < 1 || in.Port > 65535 {
			return core.ErrBadRequest("Port invalide (1 à 65535)")
		}
		if in.Params.WarnDays <= 0 {
			in.Params.WarnDays = 14
		}
		in.Params.WarnDays = min(in.Params.WarnDays, 365)
	case "snmp_if":
		if in.Params.IfIndex <= 0 {
			return core.ErrBadRequest("Interface SNMP obligatoire")
		}
		if in.Params.CredentialID == "" {
			return core.ErrBadRequest("Identifiant SNMP obligatoire")
		}
		if in.Params.MaxPct < 0 || in.Params.MaxPct > 100 {
			return core.ErrBadRequest("Seuil de débit invalide (0 à 100 %)")
		}
		in.Port = 0
	case "ping":
		in.Port = 0
	}
	if in.Kind != "http" && strings.Contains(in.Target, "/") {
		return core.ErrBadRequest("Cible : nom d'hôte ou adresse IP attendu")
	}
	if in.IntervalSeconds == 0 {
		in.IntervalSeconds = 60
	}
	if in.IntervalSeconds < 30 || in.IntervalSeconds > 3600 {
		return core.ErrBadRequest("Intervalle : 30 s à 1 h")
	}
	if in.TimeoutMS == 0 {
		in.TimeoutMS = 5000
	}
	in.TimeoutMS = min(max(in.TimeoutMS, 500), 30000)
	if in.FailuresToAlert == 0 {
		in.FailuresToAlert = 3
	}
	in.FailuresToAlert = min(max(in.FailuresToAlert, 1), 10)
	if !slices.Contains([]string{"info", "warning", "critical"}, in.Severity) {
		in.Severity = "warning"
	}
	if in.IncidentPriority < 1 || in.IncidentPriority > 20 {
		in.IncidentPriority = 3
	}
	if in.MachineID != nil && *in.MachineID == "" {
		in.MachineID = nil
	}
	if in.GroupID != nil && *in.GroupID == "" {
		in.GroupID = nil
	}
	return nil
}

func (f *feature) save(w http.ResponseWriter, r *http.Request) {
	var in probeInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := in.Validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	id := chi.URLParam(r, "id")
	if id != "" {
		if _, err := f.visible(r, id); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if in.GroupID == nil && !p.Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Choisissez un groupe de votre périmètre"))
		return
	}
	if in.GroupID != nil && !p.CanGroup(*in.GroupID) {
		core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
		return
	}
	if in.MachineID != nil {
		if err := rbac.CheckMachine(ctx, f.d.DB, p, *in.MachineID); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if in.Kind == "snmp_if" {
		if _, err := discovery.LoadSNMPCred(ctx, f.d, in.Params.CredentialID); err != nil {
			core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP introuvable ou non SNMP"))
			return
		}
	}
	params, _ := json.Marshal(in.Params)
	enabled := in.Enabled == nil || *in.Enabled
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO probes(name, kind, target, port, params, interval_seconds, timeout_ms, failures_to_alert, severity,
			channel_ids, create_incident, incident_priority, machine_id, group_id, enabled, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::text[]::uuid[],$11,$12,$13,$14,$15,$16) RETURNING id::text`,
			in.Name, in.Kind, in.Target, in.Port, params, in.IntervalSeconds, in.TimeoutMS, in.FailuresToAlert, in.Severity,
			core.NonNil(in.ChannelIDs), in.CreateIncident, in.IncidentPriority, in.MachineID, in.GroupID, enabled, p.Username).Scan(&id)
	} else {
		// Changement de cible ou de type : on repart de zéro (compteurs SNMP, échecs).
		_, err = f.d.DB.Exec(ctx, `UPDATE probes SET name=$2, kind=$3, target=$4, port=$5, params=$6, interval_seconds=$7, timeout_ms=$8,
			failures_to_alert=$9, severity=$10, channel_ids=$11::text[]::uuid[], create_incident=$12, incident_priority=$13, machine_id=$14,
			group_id=$15, enabled=$16,
			state=CASE WHEN kind=$3 AND target=$4 AND params=$6 THEN state ELSE '{}' END,
			failures=CASE WHEN kind=$3 AND target=$4 AND port=$5 THEN failures ELSE 0 END,
			last_check=CASE WHEN kind=$3 AND target=$4 AND port=$5 THEN last_check ELSE NULL END
			WHERE id=$1`,
			id, in.Name, in.Kind, in.Target, in.Port, params, in.IntervalSeconds, in.TimeoutMS, in.FailuresToAlert, in.Severity,
			core.NonNil(in.ChannelIDs), in.CreateIncident, in.IncidentPriority, in.MachineID, in.GroupID, enabled)
		if err == nil && !enabled {
			_, _ = f.d.DB.Exec(ctx, `UPDATE alerts SET state='resolved', resolved_at=now() WHERE probe_id=$1 AND state='open'`, id)
		}
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "probe.save", in.Name, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) delete(w http.ResponseWriter, r *http.Request) {
	p, err := f.visible(r, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM monitor_dependencies WHERE (child_kind='probe' AND child_id=$1) OR (parent_kind='probe' AND parent_id=$1)`, p.ID)
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM maintenances WHERE scope_kind='probe' AND scope_id=$1`, p.ID)
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM probes WHERE id=$1`, p.ID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "probe.delete", p.Name, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) checkNow(w http.ResponseWriter, r *http.Request) {
	p, err := f.visible(r, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, busy := f.inflight.LoadOrStore(p.ID, true); busy {
		core.Fail(w, r, core.ErrConflict("Vérification déjà en cours"))
		return
	}
	defer f.inflight.Delete(p.ID)
	res, err := f.run(r.Context(), p.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": res.OK, "value": res.Value, "message": res.Message})
}

// snmpInterfaces : interfaces d'un équipement, pour choisir l'ifIndex.
func (f *feature) snmpInterfaces(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target       string `json:"target"`
		CredentialID string `json:"credential_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Target = strings.TrimSpace(in.Target)
	if in.Target == "" || strings.ContainsAny(in.Target, " /") {
		core.Fail(w, r, core.ErrBadRequest("Cible invalide"))
		return
	}
	cred, err := discovery.LoadSNMPCred(r.Context(), f.d, in.CredentialID)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP introuvable ou non SNMP"))
		return
	}
	info, err := discovery.CollectSNMP(in.Target, cred)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("SNMP sans réponse : "+err.Error()))
		return
	}
	core.OK(w, core.NonNil(info.Interfaces))
}
