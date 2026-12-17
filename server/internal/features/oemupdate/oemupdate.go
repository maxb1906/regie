// Package oemupdate (1.5) : pilotes et BIOS par l'outil du constructeur
// (Dell Command Update, HP Image Assistant, Lenovo System Update) sur les
// postes Windows : état par machine, analyse, installation, installation de
// l'outil ; sur une machine, une sélection ou un groupe.
package oemupdate

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "oemupdate", Order: 46, Register: register})
}

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Jobs.OnResult(proto.ModuleOEM, f.onResult)
	r.With(rbac.Require("machines.read")).Get("/api/machines/{id}/oemupdate", f.status)
	r.With(rbac.Require("patch.approve")).Post("/api/oemupdate", f.act)
}

var labels = map[string]string{
	proto.OEMStatus:      "Pilotes et BIOS : état",
	proto.OEMInstallTool: "Pilotes et BIOS : installation de l'outil",
	proto.OEMScan:        "Pilotes et BIOS : analyse",
	proto.OEMApply:       "Pilotes et BIOS : installation",
}

type input struct {
	Action  string       `json:"action"`
	Targets core.Targets `json:"targets"`
}

func (f *feature) act(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in input
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, ok := labels[in.Action]; !ok {
		core.Fail(w, r, core.ErrBadRequest("Action inconnue"))
		return
	}
	if in.Targets.All {
		core.Fail(w, r, core.ErrBadRequest("Choisissez des machines ou des groupes"))
		return
	}
	if err := rbac.CheckTargets(ctx, f.d.DB, rbac.From(ctx), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	ids, err := core.ResolveTargets(ctx, f.d.DB, in.Targets)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	// Postes Windows seulement.
	win := []string{}
	if rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM machines WHERE id::text = ANY($1) AND os = 'windows'`, ids); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				win = append(win, id)
			}
		}
		rows.Close()
	}
	if len(win) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Aucun poste Windows ciblé"))
		return
	}
	timeout := 2 * 3600
	if in.Action == proto.OEMStatus {
		timeout = 120
	}
	jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{Module: proto.ModuleOEM, Action: in.Action, Description: labels[in.Action],
		Targets: core.Targets{MachineIDs: win}, TimeoutSeconds: timeout, ExpiresIn: 24 * time.Hour, Source: "oemupdate"})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "oemupdate."+in.Action, "", "", map[string]any{"machines": len(win), "job_id": jobID})
	core.OK(w, map[string]any{"job_id": jobID, "machines": len(win), "skipped": len(ids) - len(win)})
}

// Status : dernier état connu d'une machine.
type Status struct {
	proto.OEMResult
	LastAction string    `json:"last_action"`
	LastStatus string    `json:"last_status"`
	LastJobID  *string   `json:"last_job_id"`
	CheckedAt  time.Time `json:"checked_at"`
}

func (f *feature) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(ctx, f.d.DB, rbac.From(ctx), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var s Status
	var ups []byte
	err := f.d.DB.QueryRow(ctx, `SELECT vendor, manufacturer, model, tool, tool_installed, available, updates, reboot_required,
		last_action, last_status, last_job_id::text, checked_at FROM oem_status WHERE machine_id::text=$1`, id).
		Scan(&s.Vendor, &s.Manufacturer, &s.Model, &s.Tool, &s.ToolInstalled, &s.Available, &ups, &s.RebootRequired,
			&s.LastAction, &s.LastStatus, &s.LastJobID, &s.CheckedAt)
	if core.IsNoRows(err) {
		core.OK(w, json.RawMessage("null"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = json.Unmarshal(ups, &s.Updates)
	core.OK(w, s)
}

func (f *feature) onResult(ctx context.Context, res jobs.Result) {
	if !slices.Contains([]string{proto.OEMStatus, proto.OEMInstallTool, proto.OEMScan, proto.OEMApply}, res.Action) {
		return
	}
	var st proto.OEMResult
	if len(res.Data) == 0 || json.Unmarshal(res.Data, &st) != nil {
		_, _ = f.d.DB.Exec(ctx, `UPDATE oem_status SET last_action=$2, last_status=$3, last_job_id=$4::uuid, checked_at=now() WHERE machine_id::text=$1`,
			res.MachineID, res.Action, res.Status, res.JobID)
		return
	}
	ups, _ := json.Marshal(core.NonNil(st.Updates))
	// Une installation ne connaît pas le nombre restant : on garde celui de la dernière analyse.
	_, err := f.d.DB.Exec(ctx, `INSERT INTO oem_status(machine_id, vendor, manufacturer, model, tool, tool_installed, available, updates,
			reboot_required, last_action, last_status, last_job_id, checked_at)
		VALUES ($1::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::uuid, now())
		ON CONFLICT (machine_id) DO UPDATE SET vendor=$2, manufacturer=$3, model=$4, tool=$5, tool_installed=$6,
			available = CASE WHEN $7 >= 0 THEN $7 WHEN $10 = 'apply' THEN -1 ELSE oem_status.available END,
			updates = CASE WHEN $7 >= 0 THEN $8 WHEN $10 = 'apply' THEN '[]'::jsonb ELSE oem_status.updates END,
			reboot_required=$9, last_action=$10, last_status=$11, last_job_id=$12::uuid, checked_at=now()`,
		res.MachineID, st.Vendor, st.Manufacturer, st.Model, st.Tool, st.ToolInstalled, st.Available, ups,
		st.RebootRequired, res.Action, res.Status, res.JobID)
	if err != nil {
		f.d.Log.Warn("oemupdate : état non enregistré", "machine", res.MachineID, "err", err)
	}
}
