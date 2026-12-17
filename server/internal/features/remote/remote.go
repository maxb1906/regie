// Package remote (lot L12) : prise de main via RustDesk auto-hébergé.
// Le client RustDesk est configuré silencieusement vers les serveurs hbbs/hbbr
// de l'instance, avec un mot de passe permanent généré et stocké chiffré.
// Toute session est tracée (table remote_sessions + journal d'audit).
// Le consentement de l'utilisateur est activable par groupe (désactivé par défaut).
package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "remote", Order: 70, Register: register})
}

type feature struct{ d *deps.Deps }

// Settings : configuration RustDesk de l'instance.
type Settings struct {
	Enabled      bool              `json:"enabled"`
	IDServer     string            `json:"id_server"`
	RelayServer  string            `json:"relay_server"`
	Key          string            `json:"key"`
	InstallerApp map[string]string `json:"installer_app"` // os -> id d'application du catalogue (client RustDesk)
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Jobs.OnResult(proto.ModuleRemote, f.onResult)
	d.Hub.HandleReport(proto.ReportInventory, f.onInventory)
	r.With(rbac.Require("machines.read")).Get("/api/machines/{id}/remote", f.status)
	r.With(rbac.Require("remote.use")).Post("/api/machines/{id}/remote/setup", f.setup)
	r.With(rbac.Require("remote.use")).Post("/api/machines/{id}/remote/session", f.session)
	r.With(rbac.Require("remote.use")).Get("/api/remote/client-config", f.clientConfig)
	r.With(rbac.Require("audit.read")).Get("/api/remote/sessions", f.sessions)
	r.With(rbac.Require("settings.admin")).Get("/api/settings/remote", f.getSettings)
	r.With(rbac.Require("settings.admin")).Put("/api/settings/remote", f.putSettings)
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{InstallerApp: map[string]string{}}
	if found, _ := core.GetSetting(ctx, f.d.DB, "remote", &s); !found {
		host := f.d.Cfg.RustDeskHost
		if host == "" {
			if u, err := url.Parse(f.d.Cfg.AgentURL); err == nil {
				host = u.Hostname()
			}
		}
		s.IDServer, s.RelayServer = host, host
		if f.d.Cfg.RustDeskKeyFile != "" {
			if b, err := os.ReadFile(f.d.Cfg.RustDeskKeyFile); err == nil {
				s.Key = strings.TrimSpace(string(b))
				s.Enabled = true
			}
		}
	}
	if s.InstallerApp == nil {
		s.InstallerApp = map[string]string{}
	}
	return s
}

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Enabled && (in.IDServer == "" || in.Key == "") {
		core.Fail(w, r, core.ErrBadRequest("Serveur d'ID et clé publique obligatoires"))
		return
	}
	if err := core.SetSetting(r.Context(), f.d.DB, "remote", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "settings.remote", "rustdesk", "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, in)
}

// clientConfig : chaîne de configuration à importer dans le client RustDesk du technicien.
func (f *feature) clientConfig(w http.ResponseWriter, r *http.Request) {
	s := f.settings(r.Context())
	core.OK(w, map[string]any{"id_server": s.IDServer, "relay_server": s.RelayServer, "key": s.Key, "enabled": s.Enabled})
}

type statusView struct {
	Installed    bool       `json:"installed"`
	RustDeskID   string     `json:"rustdesk_id"`
	ConfiguredAt *time.Time `json:"configured_at"`
	Consent      bool       `json:"require_consent"`
	Enabled      bool       `json:"enabled"`
	Sessions     []any      `json:"sessions"`
}

func (f *feature) status(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	v := statusView{Enabled: f.settings(r.Context()).Enabled, Sessions: []any{}}
	_ = f.d.DB.QueryRow(r.Context(), `SELECT rustdesk_id, configured_at FROM remote_clients WHERE machine_id=$1`, id).Scan(&v.RustDeskID, &v.ConfiguredAt)
	v.Installed = v.RustDeskID != ""
	_ = f.d.DB.QueryRow(r.Context(), `SELECT coalesce(g.require_remote_consent,false) FROM machines m LEFT JOIN groups g ON g.id=m.group_id WHERE m.id=$1`, id).Scan(&v.Consent)
	rows, err := f.d.DB.Query(r.Context(), `SELECT username, reason, consent, started_at FROM remote_sessions WHERE machine_id=$1 ORDER BY started_at DESC LIMIT 20`, id)
	if err == nil {
		for rows.Next() {
			var u, reason string
			var consent bool
			var t time.Time
			if rows.Scan(&u, &reason, &consent, &t) == nil {
				v.Sessions = append(v.Sessions, map[string]any{"username": u, "reason": reason, "consent": consent, "started_at": t})
			}
		}
		rows.Close()
	}
	core.OK(w, v)
}

// Setup installe et configure le client RustDesk sur la machine.
func (f *feature) Setup(ctx context.Context, machineID string) (string, error) {
	s := f.settings(ctx)
	if !s.Enabled {
		return "", core.ErrBadRequest("La prise de main n'est pas configurée (Paramètres > Prise de main)")
	}
	var osName string
	var consent bool
	if err := f.d.DB.QueryRow(ctx, `SELECT m.os, coalesce(g.require_remote_consent,false) FROM machines m LEFT JOIN groups g ON g.id=m.group_id WHERE m.id::text=$1`,
		machineID).Scan(&osName, &consent); err != nil {
		return "", err
	}
	req := proto.RemoteSetupRequest{IDServer: s.IDServer, RelayServer: s.RelayServer, Key: s.Key, RequireConsent: consent}
	if appID := s.InstallerApp[osName]; appID != "" {
		var pkgID, sha, typ string
		if err := f.d.DB.QueryRow(ctx, `SELECT a.package_id::text, p.sha256, a.installer_type FROM apps a JOIN packages p ON p.id=a.package_id WHERE a.id::text=$1`, appID).
			Scan(&pkgID, &sha, &typ); err == nil {
			req.InstallerURL, req.InstallerSHA256, req.InstallerType = "/agent/x/packages/"+pkgID, sha, typ
		}
	}
	pw := core.RandomPassword(16)
	enc, err := f.d.Secrets.Seal([]byte(pw))
	if err != nil {
		return "", err
	}
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO remote_clients(machine_id, password_enc) VALUES ($1,$2)
		ON CONFLICT (machine_id) DO UPDATE SET password_enc=EXCLUDED.password_enc, updated_at=now()`, machineID, enc); err != nil {
		return "", err
	}
	return f.d.Jobs.Dispatch(ctx, jobs.Spec{
		Module: proto.ModuleRemote, Action: proto.RemoteSetup, Description: "Configuration de la prise de main (RustDesk)",
		Payload: req, Secret: func(string) (map[string]any, error) { return map[string]any{"password": pw}, nil },
		Targets: core.Targets{MachineIDs: []string{machineID}}, TimeoutSeconds: 1200, Source: "remote",
	})
}

func (f *feature) setup(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.Setup(r.Context(), id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

func (f *feature) onResult(ctx context.Context, res jobs.Result) {
	var st proto.RemoteStatusResult
	if json.Unmarshal(res.Data, &st) != nil || st.ID == "" {
		return
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO remote_clients(machine_id, rustdesk_id, configured_at) VALUES ($1,$2, CASE WHEN $3 THEN now() END)
		ON CONFLICT (machine_id) DO UPDATE SET rustdesk_id=EXCLUDED.rustdesk_id,
		configured_at=CASE WHEN $3 THEN now() ELSE remote_clients.configured_at END, updated_at=now()`,
		res.MachineID, st.ID, res.Action == proto.RemoteSetup && res.Status == proto.StatusSuccess)
}

func (f *feature) onInventory(ctx context.Context, machineID string, data json.RawMessage) {
	var inv struct {
		RustDeskID string `json:"rustdesk_id"`
	}
	if json.Unmarshal(data, &inv) == nil && inv.RustDeskID != "" {
		_, _ = f.d.DB.Exec(ctx, `INSERT INTO remote_clients(machine_id, rustdesk_id) VALUES ($1,$2)
			ON CONFLICT (machine_id) DO UPDATE SET rustdesk_id=EXCLUDED.rustdesk_id, updated_at=now()`, machineID, inv.RustDeskID)
	}
}

// session ouvre une session : trace puis renvoie l'ID et le mot de passe pour le client.
func (f *feature) session(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	if err := rbac.CheckMachine(r.Context(), f.d.DB, p, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Reason) == "" {
		core.Fail(w, r, core.ErrBadRequest("Indiquez le motif de l'intervention (tracé dans le journal)"))
		return
	}
	var rdID string
	var enc []byte
	if err := f.d.DB.QueryRow(r.Context(), `SELECT rustdesk_id, password_enc FROM remote_clients WHERE machine_id=$1`, id).Scan(&rdID, &enc); err != nil || rdID == "" || enc == nil {
		core.Fail(w, r, core.ErrBadRequest("RustDesk n'est pas encore configuré sur cette machine"))
		return
	}
	pw, err := f.d.Secrets.Open(enc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var consent bool
	_ = f.d.DB.QueryRow(r.Context(), `SELECT coalesce(g.require_remote_consent,false) FROM machines m LEFT JOIN groups g ON g.id=m.group_id WHERE m.id=$1`, id).Scan(&consent)
	var sid string
	if err := f.d.DB.QueryRow(r.Context(), `INSERT INTO remote_sessions(machine_id, user_id, username, reason, consent) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
		id, p.UserID, p.Username, in.Reason, consent).Scan(&sid); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "remote.session", rdID, id, map[string]any{"session_id": sid, "reason": in.Reason, "consent_required": consent}); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := f.settings(r.Context())
	core.OK(w, map[string]any{
		"session_id":       sid,
		"rustdesk_id":      rdID,
		"password":         string(pw),
		"uri":              "rustdesk://connection/new/" + rdID + "?password=" + url.QueryEscape(string(pw)),
		"consent_required": consent,
		"id_server":        s.IDServer,
		"key":              s.Key,
	})
}

func (f *feature) sessions(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT s.id::text, s.machine_id::text, m.hostname, s.username, s.reason, s.consent, s.started_at
		FROM remote_sessions s JOIN machines m ON m.id=s.machine_id WHERE `+scope+` ORDER BY s.started_at DESC LIMIT 500`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, mid, host, user, reason string
		var consent bool
		var t time.Time
		if err := rows.Scan(&id, &mid, &host, &user, &reason, &consent, &t); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "machine_id": mid, "hostname": host, "username": user, "reason": reason, "consent": consent, "started_at": t})
	}
	core.OK(w, out)
}
