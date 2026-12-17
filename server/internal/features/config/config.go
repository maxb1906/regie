// Package config (lot L11) : actions de configuration ponctuelles, politiques
// d'état désiré réappliquées par l'agent, rapport de conformité et rotation du
// mot de passe administrateur local (façon LAPS).
package config

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/agentgw"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "config", Order: 60, Register: register, RegisterAgent: registerAgent, Start: start})
}

type feature struct{ d *deps.Deps }

var providers = []string{
	proto.ProviderRegistry, proto.ProviderService, proto.ProviderPrinter, proto.ProviderLocalUser,
	proto.ProviderLocalGroup, proto.ProviderFile, proto.ProviderScheduledTask, proto.ProviderFirewall,
}

// Champs sensibles chiffrés dans les items stockés.
var secretFields = []string{"password"}

const secretMask = "********"

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Hub.HandleReport(proto.ReportPolicyCompliance, f.onCompliance)
	d.Jobs.OnResult(proto.ModuleConfig, f.onResult)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("config.read"))
		r.Get("/api/config/policies", f.listPolicies)
		r.Get("/api/config/policies/{id}", f.getPolicy)
		r.Get("/api/config/policies/{id}/compliance", f.policyCompliance)
		r.Get("/api/machines/{id}/policies", f.machinePolicies)
		r.Get("/api/config/laps", f.getLAPS)
		r.Get("/api/config/laps/status", f.lapsStatus)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("config.write"))
		r.Post("/api/config/policies", f.savePolicy)
		r.Put("/api/config/policies/{id}", f.savePolicy)
		r.Delete("/api/config/policies/{id}", f.deletePolicy)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("config.apply"))
		r.Post("/api/config/actions", f.action)
		r.Post("/api/config/policies/{id}/apply", f.applyNow)
		r.Post("/api/machines/{id}/laps/rotate", f.rotateOne)
	})
	r.With(rbac.Require("settings.admin")).Put("/api/config/laps", f.putLAPS)
	r.With(rbac.Require("laps.read")).Post("/api/machines/{id}/laps/reveal", f.revealLAPS)
}

func registerAgent(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Get("/policies", f.agentBundle)
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "laps.rotation", 2*time.Minute, time.Hour, f.autoRotate)
}

// ---------- Politiques ----------

// Policy : politique d'état désiré.
type Policy struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Description  string             `json:"description"`
	OS           string             `json:"os"`
	Enforce      bool               `json:"enforce"`
	Items        []proto.ConfigItem `json:"items"`
	Targets      core.Targets       `json:"targets"`
	Enabled      bool               `json:"enabled"`
	Revision     int                `json:"revision"`
	CreatedBy    string             `json:"created_by"`
	UpdatedAt    time.Time          `json:"updated_at"`
	Compliant    int                `json:"compliant"`
	NonCompliant int                `json:"non_compliant"`
}

const policyCols = `p.id::text, p.name, p.description, p.os, p.enforce, p.items, p.targets, p.enabled, p.revision, p.created_by, p.updated_at,
	(SELECT count(*) FROM policy_compliance c WHERE c.policy_id=p.id AND c.compliant),
	(SELECT count(*) FROM policy_compliance c WHERE c.policy_id=p.id AND NOT c.compliant)`

func scanPolicy(row interface{ Scan(...any) error }) (Policy, error) {
	var p Policy
	var items, targets []byte
	err := row.Scan(&p.ID, &p.Name, &p.Description, &p.OS, &p.Enforce, &items, &targets, &p.Enabled, &p.Revision, &p.CreatedBy, &p.UpdatedAt, &p.Compliant, &p.NonCompliant)
	_ = json.Unmarshal(items, &p.Items)
	_ = json.Unmarshal(targets, &p.Targets)
	p.Items = core.NonNil(p.Items)
	return p, err
}

// maskSecrets remplace les secrets chiffrés par un masque pour l'API.
func maskSecrets(items []proto.ConfigItem) []proto.ConfigItem {
	out := make([]proto.ConfigItem, len(items))
	for i, it := range items {
		var m map[string]any
		if json.Unmarshal(it.Params, &m) == nil {
			for _, k := range secretFields {
				if v, ok := m[k].(string); ok && v != "" {
					m[k] = secretMask
				}
			}
			it.Params, _ = json.Marshal(m)
		}
		out[i] = it
	}
	return out
}

// sealSecrets chiffre les champs sensibles ; un masque conserve l'ancienne valeur.
func (f *feature) sealSecrets(items, previous []proto.ConfigItem) ([]proto.ConfigItem, error) {
	prev := map[string]map[string]any{}
	for _, it := range previous {
		var m map[string]any
		if json.Unmarshal(it.Params, &m) == nil {
			prev[it.ID] = m
		}
	}
	for i, it := range items {
		var m map[string]any
		if err := json.Unmarshal(it.Params, &m); err != nil {
			return nil, core.ErrBadRequest(fmt.Sprintf("Paramètres invalides pour l'élément %d", i+1))
		}
		for _, k := range secretFields {
			v, ok := m[k].(string)
			if !ok || v == "" {
				continue
			}
			if v == secretMask {
				if old, ok := prev[it.ID][k]; ok {
					m[k] = old
				} else {
					delete(m, k)
				}
				continue
			}
			if strings.HasPrefix(v, "enc:") {
				return nil, core.ErrBadRequest("Valeur de secret invalide")
			}
			sealed, err := f.d.Secrets.Seal([]byte(v))
			if err != nil {
				return nil, err
			}
			m[k] = "enc:" + base64.StdEncoding.EncodeToString(sealed)
		}
		items[i].Params, _ = json.Marshal(m)
	}
	return items, nil
}

// openSecrets déchiffre les secrets pour l'agent.
func (f *feature) openSecrets(items []proto.ConfigItem) []proto.ConfigItem {
	out := make([]proto.ConfigItem, len(items))
	for i, it := range items {
		var m map[string]any
		if json.Unmarshal(it.Params, &m) == nil {
			for _, k := range secretFields {
				if v, ok := m[k].(string); ok && strings.HasPrefix(v, "enc:") {
					b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v, "enc:"))
					if err == nil {
						if plain, err := f.d.Secrets.Open(b); err == nil {
							m[k] = string(plain)
						}
					}
				}
			}
			it.Params, _ = json.Marshal(m)
		}
		out[i] = it
	}
	return out
}

func validateItems(items []proto.ConfigItem) error {
	if len(items) == 0 {
		return core.ErrBadRequest("Au moins un réglage est requis")
	}
	for i := range items {
		if !slices.Contains(providers, items[i].Provider) {
			return core.ErrBadRequest("Type de réglage inconnu : " + items[i].Provider)
		}
		if items[i].ID == "" {
			items[i].ID = core.RandomToken(6)
		}
		if len(items[i].Params) == 0 {
			items[i].Params = json.RawMessage("{}")
		}
	}
	return nil
}

func (f *feature) listPolicies(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+policyCols+` FROM policies p ORDER BY lower(p.name)`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Policy{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		p.Items = maskSecrets(p.Items)
		out = append(out, p)
	}
	core.OK(w, out)
}

func (f *feature) loadPolicy(ctx context.Context, id string) (Policy, error) {
	return scanPolicy(f.d.DB.QueryRow(ctx, `SELECT `+policyCols+` FROM policies p WHERE p.id::text=$1`, id))
}

func (f *feature) getPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := f.loadPolicy(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	p.Items = maskSecrets(p.Items)
	core.OK(w, p)
}

func (f *feature) savePolicy(w http.ResponseWriter, r *http.Request) {
	var in Policy
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	if in.OS != "" && !slices.Contains([]string{"windows", "linux", "darwin"}, in.OS) {
		core.Fail(w, r, core.ErrBadRequest("Système invalide"))
		return
	}
	if err := validateItems(in.Items); err != nil {
		core.Fail(w, r, err)
		return
	}
	pr := rbac.From(r.Context())
	if err := rbac.CheckTargets(r.Context(), f.d.DB, pr, in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	var previous []proto.ConfigItem
	if id != "" {
		old, err := f.loadPolicy(r.Context(), id)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		previous = old.Items
		// Ancien ciblage : les machines qui sortent du périmètre doivent pouvoir être réconciliées.
		if err := rbac.CheckTargets(r.Context(), f.d.DB, pr, old.Targets); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	items, err := f.sealSecrets(in.Items, previous)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	itemsJSON, _ := json.Marshal(items)
	targets, _ := json.Marshal(in.Targets)
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO policies(name, description, os, enforce, items, targets, enabled, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text`, in.Name, in.Description, in.OS, in.Enforce, itemsJSON, targets, in.Enabled, pr.Username).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE policies SET name=$2, description=$3, os=$4, enforce=$5, items=$6, targets=$7, enabled=$8,
			revision=revision+1, updated_at=now() WHERE id=$1`, id, in.Name, in.Description, in.OS, in.Enforce, itemsJSON, targets, in.Enabled)
		if err == nil {
			_, _ = f.d.DB.Exec(r.Context(), `DELETE FROM policy_compliance WHERE policy_id=$1`, id)
		}
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "policy.save", in.Name, "", map[string]any{"id": id, "enforce": in.Enforce, "items": maskSecrets(items), "targets": in.Targets, "enabled": in.Enabled}); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Réconciliation immédiate des machines en ligne concernées.
	go f.triggerApply(context.WithoutCancel(r.Context()), in.Targets)
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deletePolicy(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM policies WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "policy.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// triggerApply demande aux agents en ligne de recharger et réappliquer leurs politiques.
func (f *feature) triggerApply(ctx context.Context, t core.Targets) {
	ids, err := core.ResolveTargets(ctx, f.d.DB, t)
	if err != nil {
		return
	}
	for _, id := range ids {
		if f.d.Hub.Online(id) {
			_ = f.d.Hub.SendTyped(id, proto.TypeJobRequest, proto.JobRequest{JobID: "rpc:policy-" + proto.NewID(), Module: proto.ModuleConfig, Action: proto.ConfigApply, TimeoutSeconds: 600})
		}
	}
}

func (f *feature) applyNow(w http.ResponseWriter, r *http.Request) {
	p, err := f.loadPolicy(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), p.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.d.Jobs.Dispatch(r.Context(), jobs.Spec{Module: proto.ModuleConfig, Action: proto.ConfigApply,
		Description: "Réapplication des politiques (" + p.Name + ")", Targets: p.Targets, TimeoutSeconds: 900, Source: "policy:" + p.ID})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// Bundle calcule les politiques applicables à une machine.
func (f *feature) Bundle(ctx context.Context, machineID string) (proto.PolicyBundle, error) {
	var osName string
	if err := f.d.DB.QueryRow(ctx, `SELECT os FROM machines WHERE id::text=$1`, machineID).Scan(&osName); err != nil {
		return proto.PolicyBundle{}, err
	}
	rows, err := f.d.DB.Query(ctx, `SELECT `+policyCols+` FROM policies p WHERE p.enabled AND (p.os='' OR p.os=$1) ORDER BY p.name`, osName)
	if err != nil {
		return proto.PolicyBundle{}, err
	}
	var all []Policy
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err == nil {
			all = append(all, p)
		}
	}
	rows.Close()
	b := proto.PolicyBundle{Policies: []proto.PolicyAssign{}}
	var rev strings.Builder
	for _, p := range all {
		ok, err := core.MachineMatches(ctx, f.d.DB, p.Targets, machineID)
		if err != nil || !ok {
			continue
		}
		b.Policies = append(b.Policies, proto.PolicyAssign{PolicyID: p.ID, Name: p.Name, Enforce: p.Enforce, Items: f.openSecrets(p.Items)})
		fmt.Fprintf(&rev, "%s:%d;", p.ID, p.Revision)
	}
	b.Revision = core.SHA256Hex(rev.String())[:16]
	return b, nil
}

func (f *feature) agentBundle(w http.ResponseWriter, r *http.Request) {
	b, err := f.Bundle(r.Context(), agentgw.MachineFrom(r.Context()))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, b)
}

func (f *feature) onCompliance(ctx context.Context, machineID string, data json.RawMessage) {
	var rep proto.PolicyCompliance
	if json.Unmarshal(data, &rep) != nil {
		return
	}
	for _, res := range rep.Results {
		compliant := true
		for _, it := range res.Items {
			if !it.Compliant {
				compliant = false
			}
		}
		b, _ := json.Marshal(res.Items)
		_, _ = f.d.DB.Exec(ctx, `INSERT INTO policy_compliance(policy_id, machine_id, compliant, results) VALUES ($1,$2,$3,$4)
			ON CONFLICT (policy_id, machine_id) DO UPDATE SET compliant=EXCLUDED.compliant, results=EXCLUDED.results, updated_at=now()`,
			res.PolicyID, machineID, compliant, b)
	}
}

type complianceRow struct {
	PolicyID   string          `json:"policy_id"`
	PolicyName string          `json:"policy_name"`
	MachineID  string          `json:"machine_id"`
	Hostname   string          `json:"hostname"`
	Compliant  bool            `json:"compliant"`
	Results    json.RawMessage `json:"results"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

func (f *feature) queryCompliance(ctx context.Context, p *rbac.Principal, where string, args ...any) ([]complianceRow, error) {
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(ctx, `SELECT c.policy_id::text, po.name, c.machine_id::text, m.hostname, c.compliant, c.results, c.updated_at
		FROM policy_compliance c JOIN policies po ON po.id=c.policy_id JOIN machines m ON m.id=c.machine_id
		WHERE `+where+` AND `+scope+` ORDER BY po.name, m.hostname`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []complianceRow{}
	for rows.Next() {
		var c complianceRow
		if err := rows.Scan(&c.PolicyID, &c.PolicyName, &c.MachineID, &c.Hostname, &c.Compliant, &c.Results, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (f *feature) policyCompliance(w http.ResponseWriter, r *http.Request) {
	list, err := f.queryCompliance(r.Context(), rbac.From(r.Context()), "c.policy_id::text=$1", chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) machinePolicies(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	list, err := f.queryCompliance(r.Context(), rbac.From(r.Context()), "c.machine_id::text=$1", id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

// ---------- Actions ponctuelles ----------

func (f *feature) action(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Targets core.Targets       `json:"targets"`
		Mode    string             `json:"mode"` // set | test | get
		Items   []proto.ConfigItem `json:"items"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Mode == "" {
		in.Mode = proto.ConfigSet
	}
	if !slices.Contains([]string{proto.ConfigSet, proto.ConfigTest, proto.ConfigGet}, in.Mode) {
		core.Fail(w, r, core.ErrBadRequest("Mode invalide"))
		return
	}
	if err := validateItems(in.Items); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Les secrets ne sont pas stockés en clair dans le job : ils passent par Secret.
	public := maskSecrets(in.Items)
	secretItems := in.Items
	names := []string{}
	for _, it := range in.Items {
		names = append(names, it.Provider)
	}
	jobID, err := f.d.Jobs.Dispatch(r.Context(), jobs.Spec{
		Module: proto.ModuleConfig, Action: in.Mode,
		Description: "Configuration (" + in.Mode + ") : " + strings.Join(names, ", "),
		Payload:     proto.ConfigRequest{Items: public},
		Secret: func(string) (map[string]any, error) {
			return map[string]any{"items": secretItems}, nil
		},
		Targets: in.Targets, TimeoutSeconds: 600, Source: "config",
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// ---------- Mot de passe administrateur local ----------

// LAPSSettings : réglages de rotation.
type LAPSSettings struct {
	Enabled        bool   `json:"enabled"`
	AccountWindows string `json:"account_windows"`
	AccountUnix    string `json:"account_unix"`
	Length         int    `json:"length"`
	RotateDays     int    `json:"rotate_days"`
}

func (f *feature) lapsSettings(ctx context.Context) (LAPSSettings, error) {
	var s LAPSSettings
	err := f.d.DB.QueryRow(ctx, `SELECT enabled, account_windows, account_unix, length, rotate_days FROM laps_settings WHERE id=1`).
		Scan(&s.Enabled, &s.AccountWindows, &s.AccountUnix, &s.Length, &s.RotateDays)
	return s, err
}

func (f *feature) getLAPS(w http.ResponseWriter, r *http.Request) {
	s, err := f.lapsSettings(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, s)
}

func (f *feature) putLAPS(w http.ResponseWriter, r *http.Request) {
	var in LAPSSettings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Length < 14 || in.Length > 64 || in.RotateDays < 1 || in.AccountWindows == "" || in.AccountUnix == "" {
		core.Fail(w, r, core.ErrBadRequest("Longueur 14 à 64, rotation d'au moins 1 jour, comptes obligatoires"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE laps_settings SET enabled=$1, account_windows=$2, account_unix=$3, length=$4, rotate_days=$5 WHERE id=1`,
		in.Enabled, in.AccountWindows, in.AccountUnix, in.Length, in.RotateDays); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "laps.settings", "laps", "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, in)
}

// Rotate génère un nouveau mot de passe et l'envoie à l'agent ; il n'est
// enregistré comme actif qu'après confirmation (job réussi).
func (f *feature) Rotate(ctx context.Context, machineID string) (string, error) {
	s, err := f.lapsSettings(ctx)
	if err != nil {
		return "", err
	}
	var osName string
	if err := f.d.DB.QueryRow(ctx, `SELECT os FROM machines WHERE id::text=$1`, machineID).Scan(&osName); err != nil {
		return "", err
	}
	account := s.AccountUnix
	if osName == "windows" {
		account = s.AccountWindows
	}
	pw := core.RandomPassword(s.Length)
	enc, err := f.d.Secrets.Seal([]byte(pw))
	if err != nil {
		return "", err
	}
	item := proto.ConfigItem{ID: "laps", Provider: proto.ProviderAdminPassword, Params: mustJSON(proto.AdminPasswordParams{Account: account})}
	jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{
		Module: proto.ModuleConfig, Action: proto.ConfigSet, Description: "Rotation du mot de passe administrateur local (" + account + ")",
		Payload: proto.ConfigRequest{Items: []proto.ConfigItem{item}},
		Secret: func(string) (map[string]any, error) {
			full := item
			full.Params = mustJSON(proto.AdminPasswordParams{Account: account, Password: pw})
			return map[string]any{"items": []proto.ConfigItem{full}}, nil
		},
		Targets: core.Targets{MachineIDs: []string{machineID}}, TimeoutSeconds: 300, ExpiresIn: 24 * time.Hour, Source: "laps:" + machineID,
	})
	if err != nil {
		return "", err
	}
	_, err = f.d.DB.Exec(ctx, `INSERT INTO admin_passwords(machine_id, account, password_enc, pending_enc, pending_job) VALUES ($1,$2,'\x',$3,$4)
		ON CONFLICT (machine_id, account) DO UPDATE SET pending_enc=EXCLUDED.pending_enc, pending_job=EXCLUDED.pending_job`, machineID, account, enc, jobID)
	return jobID, err
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func (f *feature) onResult(ctx context.Context, res jobs.Result) {
	if !strings.HasPrefix(res.Source, "laps:") {
		return
	}
	if res.Status == proto.StatusSuccess {
		_, _ = f.d.DB.Exec(ctx, `UPDATE admin_passwords SET password_enc=pending_enc, pending_enc=NULL, pending_job=NULL, rotated_at=now()
			WHERE machine_id=$1 AND pending_job::text=$2`, res.MachineID, res.JobID)
	} else {
		_, _ = f.d.DB.Exec(ctx, `UPDATE admin_passwords SET pending_enc=NULL, pending_job=NULL WHERE machine_id=$1 AND pending_job::text=$2`, res.MachineID, res.JobID)
	}
}

func (f *feature) rotateOne(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.Rotate(r.Context(), id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

func (f *feature) revealLAPS(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var account string
	var enc []byte
	var rotated *time.Time
	err := f.d.DB.QueryRow(r.Context(), `SELECT account, password_enc, rotated_at FROM admin_passwords WHERE machine_id=$1 AND rotated_at IS NOT NULL
		ORDER BY rotated_at DESC LIMIT 1`, id).Scan(&account, &enc, &rotated)
	if err != nil {
		if core.IsNoRows(err) {
			core.Fail(w, r, core.ErrNotFound("Aucun mot de passe géré pour cette machine"))
			return
		}
		core.Fail(w, r, err)
		return
	}
	pw, err := f.d.Secrets.Open(enc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	// Consultation auditée AVANT de renvoyer le secret.
	if err := f.d.Audit.Record(r.Context(), "laps.reveal", account, id, nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"account": account, "password": string(pw), "rotated_at": rotated})
}

func (f *feature) lapsStatus(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT m.id::text, m.hostname, a.account, a.rotated_at, a.pending_job IS NOT NULL
		FROM admin_passwords a JOIN machines m ON m.id=a.machine_id WHERE `+scope+` ORDER BY m.hostname`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type row struct {
		MachineID string     `json:"machine_id"`
		Hostname  string     `json:"hostname"`
		Account   string     `json:"account"`
		RotatedAt *time.Time `json:"rotated_at"`
		Pending   bool       `json:"pending"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.MachineID, &x.Hostname, &x.Account, &x.RotatedAt, &x.Pending); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, x)
	}
	core.OK(w, out)
}

// autoRotate : rotation périodique des machines en ligne arrivées à échéance.
func (f *feature) autoRotate(ctx context.Context) {
	s, err := f.lapsSettings(ctx)
	if err != nil || !s.Enabled {
		return
	}
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text FROM machines m
		WHERE NOT m.revoked AND m.online AND NOT EXISTS (SELECT 1 FROM admin_passwords a WHERE a.machine_id=m.id
			AND (a.pending_job IS NOT NULL OR a.rotated_at > now() - make_interval(days => $1)))`, s.RotateDays)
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
	actx := core.WithActor(ctx, core.Actor{Username: "rotation automatique"})
	for _, id := range ids {
		if _, err := f.Rotate(actx, id); err != nil {
			f.d.Log.Warn("rotation LAPS", "machine", id, "err", err)
		}
	}
}
