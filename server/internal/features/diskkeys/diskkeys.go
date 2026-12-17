// Package diskkeys (1.5) : séquestre des clés de récupération BitLocker et
// FileVault, et activation du chiffrement à distance. Les clés sont chiffrées
// par core.Secrets ; leur consultation est auditée (comme le LAPS) et une clé
// remplacée reste consultable 90 jours.
package diskkeys

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "diskkeys", Order: 62, Register: register, Start: start})
}

// KeepRetired : durée de conservation d'une clé remplacée.
const KeepRetired = 90 * 24 * time.Hour

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Hub.HandleReport(proto.ReportDiskKeys, f.onReport)
	r.With(rbac.Require("machines.read")).Get("/api/machines/{id}/diskkeys", f.get)
	r.With(rbac.Require("diskkeys.read")).Post("/api/machines/{id}/diskkeys/{key}/reveal", f.reveal)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("config.apply"))
		r.Post("/api/machines/{id}/diskkeys/collect", f.action(proto.DiskKeysCollect))
		r.Post("/api/machines/{id}/diskkeys/enable", f.action(proto.DiskKeysEnable))
	})
}

func start(ctx context.Context, d *deps.Deps) {
	d.Every(ctx, "diskkeys.cleanup", 10*time.Minute, 6*time.Hour, func(ctx context.Context) {
		_, _ = d.DB.Exec(ctx, `DELETE FROM disk_keys WHERE retired_at < $1`, time.Now().Add(-KeepRetired))
	})
}

// onReport enregistre l'état des volumes et les clés reçues.
func (f *feature) onReport(ctx context.Context, machineID string, data json.RawMessage) {
	var rep proto.DiskKeysReport
	if err := json.Unmarshal(data, &rep); err != nil {
		f.d.Log.Warn("clés de disque : rapport illisible", "machine", machineID, "err", err)
		return
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO disk_state(machine_id, os, supported, error, reported_at) VALUES ($1,$2,$3,$4,now())
			ON CONFLICT (machine_id) DO UPDATE SET os=EXCLUDED.os, supported=EXCLUDED.supported, error=EXCLUDED.error, reported_at=now()`,
			machineID, rep.OS, rep.Supported, rep.Error); err != nil {
			return err
		}
		if rep.Error != "" { // collecte en échec : on garde le dernier état connu
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM disk_volumes WHERE machine_id=$1`, machineID); err != nil {
			return err
		}
		var seen []string
		for _, v := range rep.Volumes {
			if _, err := tx.Exec(ctx, `INSERT INTO disk_volumes(machine_id, mount, kind, status, method, protection, percent) VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT DO NOTHING`, machineID, v.Mount, v.Kind, v.Status, v.Method, v.Protection, v.Percent); err != nil {
				return err
			}
			for _, k := range v.Keys {
				if k.ID == "" || k.Password == "" {
					continue
				}
				enc, err := f.d.Secrets.Seal([]byte(k.Password))
				if err != nil {
					return err
				}
				var id string
				if err := tx.QueryRow(ctx, `INSERT INTO disk_keys(machine_id, mount, key_id, password_enc) VALUES ($1,$2,$3,$4)
					ON CONFLICT (machine_id, mount, key_id) DO UPDATE SET password_enc=EXCLUDED.password_enc, last_seen=now(), retired_at=NULL
					RETURNING id::text`, machineID, v.Mount, k.ID, enc).Scan(&id); err != nil {
					return err
				}
				seen = append(seen, id)
			}
		}
		_, err := tx.Exec(ctx, `UPDATE disk_keys SET retired_at=now() WHERE machine_id=$1 AND retired_at IS NULL AND NOT (id::text = ANY($2::text[]))`, machineID, core.NonNil(seen))
		return err
	})
	if err != nil {
		f.d.Log.Error("clés de disque : enregistrement", "machine", machineID, "err", err)
	}
}

type volume struct {
	Mount      string  `json:"mount"`
	Kind       string  `json:"kind"`
	Status     string  `json:"status"`
	Method     string  `json:"method"`
	Protection string  `json:"protection"`
	Percent    float32 `json:"percent"`
}

type key struct {
	ID        string     `json:"id"`
	Mount     string     `json:"mount"`
	KeyID     string     `json:"key_id"`
	FirstSeen time.Time  `json:"first_seen"`
	LastSeen  time.Time  `json:"last_seen"`
	RetiredAt *time.Time `json:"retired_at"`
}

// get : état du chiffrement et liste des clés (sans leur valeur).
func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	if err := rbac.CheckMachine(ctx, f.d.DB, rbac.From(ctx), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"reported_at": nil, "supported": nil, "error": "", "volumes": []volume{}, "keys": []key{}}
	var os, errText string
	var supported bool
	var at time.Time
	err := f.d.DB.QueryRow(ctx, `SELECT os, supported, error, reported_at FROM disk_state WHERE machine_id::text=$1`, id).Scan(&os, &supported, &errText, &at)
	if err != nil && !core.IsNoRows(err) {
		core.Fail(w, r, err)
		return
	}
	if err == nil {
		out["os"], out["supported"], out["error"], out["reported_at"] = os, supported, errText, at
	}
	vols := []volume{}
	rows, err := f.d.DB.Query(ctx, `SELECT mount, kind, status, method, protection, percent FROM disk_volumes WHERE machine_id::text=$1 ORDER BY mount`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var v volume
		if err := rows.Scan(&v.Mount, &v.Kind, &v.Status, &v.Method, &v.Protection, &v.Percent); err != nil {
			rows.Close()
			core.Fail(w, r, err)
			return
		}
		vols = append(vols, v)
	}
	rows.Close()
	keys := []key{}
	rows, err = f.d.DB.Query(ctx, `SELECT id::text, mount, key_id, first_seen, last_seen, retired_at FROM disk_keys WHERE machine_id::text=$1
		ORDER BY retired_at NULLS FIRST, mount, first_seen DESC`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.ID, &k.Mount, &k.KeyID, &k.FirstSeen, &k.LastSeen, &k.RetiredAt); err != nil {
			rows.Close()
			core.Fail(w, r, err)
			return
		}
		keys = append(keys, k)
	}
	rows.Close()
	out["volumes"], out["keys"] = vols, keys
	core.OK(w, out)
}

// reveal : consultation d'une clé de récupération, auditée avant renvoi.
func (f *feature) reveal(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	if err := rbac.CheckMachine(ctx, f.d.DB, rbac.From(ctx), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var mount, keyID string
	var enc []byte
	err := f.d.DB.QueryRow(ctx, `SELECT mount, key_id, password_enc FROM disk_keys WHERE machine_id::text=$1 AND id::text=$2`, id, chi.URLParam(r, "key")).Scan(&mount, &keyID, &enc)
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Clé introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	pw, err := f.d.Secrets.Open(enc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "diskkeys.reveal", mount+" "+keyID, id, nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"mount": mount, "key_id": keyID, "password": string(pw)})
}

func (f *feature) action(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		ctx := r.Context()
		if err := rbac.CheckMachine(ctx, f.d.DB, rbac.From(ctx), id); err != nil {
			core.Fail(w, r, err)
			return
		}
		desc := "Relevé des clés de chiffrement"
		if action == proto.DiskKeysEnable {
			var os string
			_ = f.d.DB.QueryRow(ctx, `SELECT os FROM machines WHERE id::text=$1`, id).Scan(&os)
			if os != "windows" && os != "darwin" {
				core.Fail(w, r, core.ErrBadRequest("Chiffrement à distance : Windows (BitLocker) et macOS (FileVault) seulement"))
				return
			}
			desc = "Activation du chiffrement du disque"
		}
		jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{Module: proto.ModuleDiskKeys, Action: action, Description: desc,
			Payload: map[string]any{}, Targets: core.Targets{MachineIDs: []string{id}}, TimeoutSeconds: 600, Source: "diskkeys"})
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		_ = f.d.Audit.Record(ctx, "diskkeys."+action, desc, id, map[string]any{"job_id": jobID})
		core.OK(w, map[string]any{"job_id": jobID})
	}
}
