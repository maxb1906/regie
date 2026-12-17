// Package diag (1.5) : page de diagnostic pour la validation terrain
// (droit settings.admin) : e-mail de test, ports RustDesk, SNMP, winget et
// RustDesk sur un poste Windows. LDAP réutilise /api/settings/ldap/test.
package diag

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/discovery"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	"github.com/maxb1906/regie/server/internal/features/remote"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "diag", Order: 97, Register: register})
}

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Get("/api/diag", f.summary)
		r.Post("/api/diag/smtp", f.smtp)
		r.Post("/api/diag/rustdesk", f.rustdesk)
		r.Post("/api/diag/snmp", f.snmp)
		r.Post("/api/diag/windows", f.windows)
	})
}

func (f *feature) summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{}
	var smtp struct {
		Host string `json:"host"`
		Port int    `json:"port"`
		From string `json:"from"`
	}
	_, _ = core.GetSetting(ctx, f.d.DB, "smtp", &smtp)
	out["smtp"] = smtp
	rd := remote.LoadSettings(ctx, f.d)
	out["rustdesk"] = map[string]any{"id_server": rd.IDServer, "relay_server": rd.RelayServer, "enabled": rd.Enabled}
	var ldap struct {
		Enabled bool   `json:"enabled"`
		URL     string `json:"url"`
	}
	_ = f.d.DB.QueryRow(ctx, `SELECT enabled, url FROM ldap_settings WHERE id=1`).Scan(&ldap.Enabled, &ldap.URL)
	out["ldap"] = ldap
	var win, winOnline int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE online) FROM machines WHERE os='windows' AND NOT revoked`).Scan(&win, &winOnline)
	out["windows"] = map[string]int{"total": win, "online": winOnline}
	core.OK(w, out)
}

func (f *feature) smtp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		To string `json:"to"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(in.To))
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Adresse e-mail invalide"))
		return
	}
	n, ok := f.d.Service("notifier").(*monitoring.Notifier)
	if !ok {
		core.Fail(w, r, core.ErrUnavailable("Envoi d'e-mails indisponible"))
		return
	}
	sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	err = n.Send(sctx, "email", monitoring.ChannelConfig{Recipients: []string{addr.Address}}, monitoring.Notification{
		Title: "Régie : e-mail de test", Severity: "info", State: "open",
		Message: "Cet e-mail confirme que Régie peut envoyer des notifications avec le serveur SMTP configuré.",
	})
	res := map[string]any{"ok": err == nil, "ms": time.Since(start).Milliseconds()}
	if err != nil {
		res["error"] = core.ShortNetError(err)
	}
	_ = f.d.Audit.Record(ctx, "diag.smtp", addr.Address, "", res)
	core.OK(w, res)
}

// Port : résultat d'une connexion TCP.
type Port struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Role  string `json:"role"`
	OK    bool   `json:"ok"`
	MS    int64  `json:"ms"`
	Error string `json:"error,omitempty"`
}

// Host : hôte d'une adresse « hôte » ou « hôte:port » (ports RustDesk standard ensuite).
func Host(s string) string {
	s = strings.TrimSpace(s)
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	return strings.Trim(s, "[]")
}

func (f *feature) rustdesk(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rd := remote.LoadSettings(ctx, f.d)
	id := Host(rd.IDServer)
	if id == "" {
		core.Fail(w, r, core.ErrBadRequest("Serveur RustDesk non configuré (Parc > Prise en main)"))
		return
	}
	relay := Host(rd.RelayServer)
	if relay == "" {
		relay = id
	}
	checks := []Port{{Host: id, Port: 21115, Role: "ID (test NAT)"}, {Host: id, Port: 21116, Role: "ID (inscription)"}, {Host: relay, Port: 21117, Role: "relais"}}
	for i := range checks {
		c := &checks[i]
		start := time.Now()
		conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(c.Host, fmt.Sprint(c.Port)))
		c.MS = time.Since(start).Milliseconds()
		if err != nil {
			c.Error = core.ShortNetError(err)
			continue
		}
		conn.Close()
		c.OK = true
	}
	core.OK(w, map[string]any{"ports": checks, "key": rd.Key != "", "note": "Le port 21116 doit aussi être ouvert en UDP (non vérifiable par connexion TCP)."})
}

func (f *feature) snmp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		IP           string `json:"ip"`
		CredentialID string `json:"credential_id"`
		Community    string `json:"community"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ip := net.ParseIP(strings.TrimSpace(in.IP))
	if ip == nil {
		core.Fail(w, r, core.ErrBadRequest("Adresse IP invalide"))
		return
	}
	cred := discovery.SNMPCred{Version: "2c", Community: in.Community}
	if in.CredentialID != "" {
		c, err := discovery.LoadSNMPCred(ctx, f.d, in.CredentialID)
		if err != nil {
			core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP introuvable"))
			return
		}
		cred = c
	} else if cred.Community == "" {
		cred.Community = "public"
	}
	start := time.Now()
	sum, err := discovery.SysInfo(ip.String(), cred)
	res := map[string]any{"ok": err == nil, "ms": time.Since(start).Milliseconds(), "version": cred.Version, "sys_descr": sum.Descr, "sys_name": sum.Name, "interfaces": sum.Interfaces}
	if err != nil {
		res["error"] = core.ShortNetError(err)
	}
	core.OK(w, res)
}

// WindowsScript : contrôle d'un poste (winget pour SYSTEM, session utilisateur, RustDesk).
const WindowsScript = `$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$w = Get-ChildItem "$env:ProgramFiles\WindowsApps\Microsoft.DesktopAppInstaller_*_x64__8wekyb3d8bbwe\winget.exe" -ErrorAction SilentlyContinue | Sort-Object FullName -Descending | Select-Object -First 1
if ($w) {
  Push-Location (Split-Path $w.FullName)
  "winget (compte SYSTEM) : $(& $w.FullName --version 2>&1)"
  Pop-Location
} else { "winget : introuvable pour le compte SYSTEM (App Installer absent ou non provisionné)" }
$u = (Get-CimInstance Win32_ComputerSystem).UserName
if ($u) { "Utilisateur connecté : $u (applications du profil analysées dans sa session)" } else { "Aucun utilisateur connecté : applications du profil analysées à sa prochaine session" }
$rd = @("$env:ProgramFiles\RustDesk\rustdesk.exe", "${env:ProgramFiles(x86)}\RustDesk\rustdesk.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if ($rd) { "RustDesk : $((Get-Item $rd).VersionInfo.ProductVersion)" } else { "RustDesk : non installé" }
$svc = Get-Service RustDesk -ErrorAction SilentlyContinue
if ($svc) { "Service RustDesk : $($svc.Status)" }
$bl = Get-BitLockerVolume -MountPoint $env:SystemDrive -ErrorAction SilentlyContinue
if ($bl) { "BitLocker ($env:SystemDrive) : $($bl.ProtectionStatus), $($bl.VolumeStatus)" } else { "BitLocker : état illisible" }
`

func (f *feature) windows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		MachineID string `json:"machine_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	var os string
	if err := f.d.DB.QueryRow(ctx, `SELECT os FROM machines WHERE id::text=$1 AND NOT revoked`, in.MachineID).Scan(&os); err != nil {
		core.Fail(w, r, core.ErrNotFound("Machine introuvable"))
		return
	}
	if os != "windows" {
		core.Fail(w, r, core.ErrBadRequest("Contrôle réservé aux postes Windows"))
		return
	}
	jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{Module: proto.ModuleExec, Action: proto.ActionRun, Description: "Diagnostic Windows (winget, RustDesk, BitLocker)",
		Payload: proto.ExecRequest{Language: "powershell", Script: WindowsScript, Context: "system"},
		Targets: core.Targets{MachineIDs: []string{in.MachineID}}, TimeoutSeconds: 120, ExpiresIn: time.Hour, Source: "diag"})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "diag.windows", "", in.MachineID, map[string]any{"job_id": jobID})
	// Mises à jour winget déjà remontées (système et profil utilisateur).
	var sys, user int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE patch_id LIKE 'winget:%'), count(*) FILTER (WHERE patch_id LIKE 'winget-user:%')
		FROM patches_missing WHERE machine_id::text = `, in.MachineID).Scan(&sys, &user)
	core.OK(w, map[string]any{"job_id": jobID, "winget_system": sys, "winget_user": user})
}
