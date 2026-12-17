package agentgw

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func parsePEMCert(b []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("PEM invalide")
	}
	return x509.ParseCertificate(block.Bytes)
}

// APIRoutes : routes console (jetons d'enrôlement, binaires, mises à jour).
func (g *Gateway) APIRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("agents.enroll"))
		r.Get("/api/enrollment-tokens", g.listTokens)
		r.Post("/api/enrollment-tokens", g.createToken)
		r.Delete("/api/enrollment-tokens/{id}", g.revokeToken)
		r.Post("/api/agents/update", g.pushUpdate)
		r.Post("/api/agents/installer", g.downloadInstaller)
	})
	r.Get("/api/agents/install-info", g.installInfo)
}

type tokenView struct {
	ID          string    `json:"id"`
	Hint        string    `json:"hint"`
	Description string    `json:"description"`
	GroupID     *string   `json:"group_id"`
	GroupName   *string   `json:"group_name"`
	MaxUses     int       `json:"max_uses"`
	Uses        int       `json:"uses"`
	ExpiresAt   time.Time `json:"expires_at"`
	Revoked     bool      `json:"revoked"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

func (g *Gateway) listTokens(w http.ResponseWriter, r *http.Request) {
	rows, err := g.db.Query(r.Context(), `SELECT t.id::text, t.token_hint, t.description, t.group_id::text, gr.name, t.max_uses, t.uses,
		t.expires_at, t.revoked, t.created_by, t.created_at
		FROM enrollment_tokens t LEFT JOIN groups gr ON gr.id = t.group_id ORDER BY t.created_at DESC LIMIT 200`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []tokenView{}
	for rows.Next() {
		var t tokenView
		if err := rows.Scan(&t.ID, &t.Hint, &t.Description, &t.GroupID, &t.GroupName, &t.MaxUses, &t.Uses, &t.ExpiresAt, &t.Revoked, &t.CreatedBy, &t.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	core.OK(w, out)
}

type tokenInput struct {
	Description  string  `json:"description"`
	GroupID      *string `json:"group_id"`
	MaxUses      int     `json:"max_uses"`
	ExpiresHours int     `json:"expires_hours"`
}

// newToken valide la demande, crée le jeton et l'inscrit au journal d'audit.
func (g *Gateway) newToken(r *http.Request, in tokenInput, extra map[string]any) (id, token string, err error) {
	if in.MaxUses <= 0 {
		in.MaxUses = 1
	}
	if in.MaxUses > 1000 {
		return "", "", core.ErrBadRequest("1000 utilisations maximum par jeton")
	}
	if in.ExpiresHours <= 0 {
		in.ExpiresHours = 24
	}
	if in.ExpiresHours > 24*90 {
		return "", "", core.ErrBadRequest("Durée de validité limitée à 90 jours")
	}
	if in.GroupID != nil && *in.GroupID == "" {
		in.GroupID = nil
	}
	p := rbac.From(r.Context())
	token = "rg_" + core.RandomToken(24)
	err = g.db.QueryRow(r.Context(), `INSERT INTO enrollment_tokens(token_hash, token_hint, description, group_id, max_uses, expires_at, created_by)
		VALUES ($1,$2,$3,$4,$5, now() + $6::interval, $7) RETURNING id::text`,
		core.SHA256Hex(token), token[:9], in.Description, in.GroupID, in.MaxUses, fmt.Sprintf("%d hours", in.ExpiresHours), p.Username).Scan(&id)
	if err != nil {
		return "", "", err
	}
	details := map[string]any{"id": id, "max_uses": in.MaxUses, "group_id": in.GroupID, "hours": in.ExpiresHours}
	for k, v := range extra {
		details[k] = v
	}
	if err := g.audit.Record(r.Context(), "agent.token_create", in.Description, "", details); err != nil {
		return "", "", err
	}
	return id, token, nil
}

func (g *Gateway) createToken(w http.ResponseWriter, r *http.Request) {
	var in tokenInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, token, err := g.newToken(r, in, nil)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.JSON(w, http.StatusCreated, map[string]any{"id": id, "token": token, "commands": g.installCommands(token)})
}

// downloadInstaller crée un jeton et renvoie le binaire d'agent avec sa
// configuration embarquée : lancé sans argument, il s'installe seul.
func (g *Gateway) downloadInstaller(w http.ResponseWriter, r *http.Request) {
	var in struct {
		tokenInput
		OS   string `json:"os"`
		Arch string `json:"arch"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if !osArchRe.MatchString(in.OS) || !archRe.MatchString(in.Arch) {
		core.Fail(w, r, core.ErrBadRequest("Système ou architecture invalide"))
		return
	}
	bin := BinaryPath(g.cfg, in.OS, in.Arch)
	if _, err := os.Stat(bin); err != nil {
		core.Fail(w, r, core.ErrNotFound("Binaire d'agent non disponible pour "+in.OS+"/"+in.Arch))
		return
	}
	if in.Description == "" {
		in.Description = fmt.Sprintf("Installeur %s/%s", in.OS, in.Arch)
	}
	_, token, err := g.newToken(r, in.tokenInput, map[string]any{"installer": in.OS + "/" + in.Arch})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cfg := proto.InstallerConfig{Server: g.PublicAgentURL(), Token: token, CAFingerprint: g.CAFingerprint()}
	if err := serveInstaller(w, bin, in.OS, in.Arch, cfg); err != nil {
		g.log.Error("envoi de l'installeur", "err", err)
	}
}

// serveInstaller envoie le binaire suivi de la configuration (jamais mis en cache).
func serveInstaller(w http.ResponseWriter, bin, osName, arch string, cfg proto.InstallerConfig) error {
	f, err := os.Open(bin)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	name := fmt.Sprintf("regie-agent-setup-%s-%s", osName, arch)
	if osName == "windows" {
		name += ".exe"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", fmt.Sprint(st.Size()+proto.InstallerTrailerSize(cfg)))
	if _, err := io.Copy(w, f); err != nil {
		return err
	}
	return proto.AppendInstaller(w, cfg)
}

func (g *Gateway) installCommands(token string) map[string]string {
	u := g.PublicAgentURL()
	fp := g.CAFingerprint()
	return map[string]string{
		"windows": fmt.Sprintf(`powershell -NoProfile -ExecutionPolicy Bypass -Command "[Net.ServicePointManager]::ServerCertificateValidationCallback={$true}; iex ((New-Object Net.WebClient).DownloadString('%s/download/install.ps1')); Install-RegieAgent -Token '%s'"`, u, token),
		"linux":   fmt.Sprintf(`curl -fsSLk %s/download/install.sh | sudo sh -s -- '%s'`, u, token),
		"macos":   fmt.Sprintf(`curl -fsSLk %s/download/install.sh | sudo sh -s -- '%s'`, u, token),
		"manual":  fmt.Sprintf(`regie-agent install --server %s --token %s --ca-fingerprint %s`, u, token, fp),
	}
}

func (g *Gateway) revokeToken(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	tag, err := g.db.Exec(r.Context(), `UPDATE enrollment_tokens SET revoked=true WHERE id=$1`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrNotFound("Jeton introuvable"))
		return
	}
	if err := g.audit.Record(r.Context(), "agent.token_revoke", id, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// BinaryInfo : binaire d'agent disponible sur le serveur.
type BinaryInfo struct {
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// AgentVersion : version des binaires d'agent publiés (fichier agents/VERSION).
func (g *Gateway) AgentVersion() string {
	b, err := os.ReadFile(g.cfg.Path("agents", "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Binaries liste les binaires publiés.
func (g *Gateway) Binaries() []BinaryInfo {
	out := []BinaryInfo{}
	for _, o := range []string{"windows", "linux", "darwin"} {
		for _, a := range []string{"amd64", "arm64", "386"} {
			p := BinaryPath(g.cfg, o, a)
			if sum, n, err := FileSHA256(p); err == nil {
				out = append(out, BinaryInfo{OS: o, Arch: a, SHA256: sum, Size: n})
			}
		}
	}
	return out
}

func (g *Gateway) installInfo(w http.ResponseWriter, r *http.Request) {
	core.OK(w, map[string]any{
		"agent_url":      g.PublicAgentURL(),
		"ca_fingerprint": g.CAFingerprint(),
		"agent_version":  g.AgentVersion(),
		"binaries":       g.Binaries(),
		"online":         g.Hub.OnlineCount(),
	})
}

// pushUpdate envoie une mise à jour signée aux agents en ligne ciblés.
func (g *Gateway) pushUpdate(w http.ResponseWriter, r *http.Request) {
	var in core.Targets
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	version := g.AgentVersion()
	if version == "" {
		core.Fail(w, r, core.ErrBadRequest("Aucune version d'agent publiée (fichier agents/VERSION absent)"))
		return
	}
	ids, err := core.ResolveTargets(r.Context(), g.db, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	sent, skipped := 0, 0
	for _, id := range ids {
		h, ok := g.Hub.HelloOf(id)
		if !ok || h.AgentVersion == version {
			skipped++
			continue
		}
		sum, _, err := FileSHA256(BinaryPath(g.cfg, h.OS, h.Arch))
		if err != nil {
			skipped++
			continue
		}
		upd := proto.AgentUpdate{Version: version, URL: fmt.Sprintf("/agent/binary/%s/%s", h.OS, h.Arch), SHA256: sum, Signature: g.CA.SignUpdate(sum)}
		if g.Hub.SendTyped(id, proto.TypeAgentUpdate, upd) == nil {
			sent++
		}
	}
	if err := g.audit.Record(r.Context(), "agent.update_push", version, "", map[string]any{"sent": sent, "skipped": skipped}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"sent": sent, "skipped": skipped, "version": version})
}

var installSh = template.Must(template.New("sh").Parse(`#!/bin/sh
# Installation de l'agent Régie (Linux / macOS).
# Usage : curl -fsSLk {{.URL}}/download/install.sh | sudo sh -s -- <JETON>
set -eu
SERVER="{{.URL}}"
FINGERPRINT="{{.FP}}"
TOKEN="${1:-}"
if [ -z "$TOKEN" ]; then echo "Usage : install.sh <jeton d'enrôlement>" >&2; exit 2; fi
if [ "$(id -u)" -ne 0 ]; then echo "À lancer en root (sudo)." >&2; exit 1; fi
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) echo "Architecture non prise en charge : $(uname -m)" >&2; exit 1 ;;
esac
TMP=$(mktemp)
trap 'rm -f "$TMP"' EXIT
echo "Téléchargement de l'agent $OS/$ARCH…"
curl -fsSLk "$SERVER/download/agent/$OS/$ARCH" -o "$TMP"
chmod 0755 "$TMP"
"$TMP" install --server "$SERVER" --token "$TOKEN" --ca-fingerprint "$FINGERPRINT"
`))

var installPs1 = template.Must(template.New("ps1").Parse(`# Installation de l'agent Régie (Windows).
function Install-RegieAgent {
  param([Parameter(Mandatory=$true)][string]$Token)
  $ErrorActionPreference = 'Stop'
  $principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
  if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw "Lancez PowerShell en administrateur." }
  $server = '{{.URL}}'
  $fp = '{{.FP}}'
  $arch = 'amd64'
  if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { $arch = 'arm64' }
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
  [Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }
  $tmp = Join-Path $env:TEMP ('regie-agent-' + [guid]::NewGuid().ToString('N') + '.exe')
  Write-Host "Téléchargement de l'agent windows/$arch..."
  (New-Object Net.WebClient).DownloadFile("$server/download/agent/windows/$arch", $tmp)
  try { & $tmp install --server $server --token $Token --ca-fingerprint $fp; if ($LASTEXITCODE -ne 0) { throw "Échec de l'installation ($LASTEXITCODE)" } }
  finally { Remove-Item $tmp -Force -ErrorAction SilentlyContinue }
}
`))

func (g *Gateway) handleInstallScript(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data := map[string]string{"URL": g.PublicAgentURL(), "FP": g.CAFingerprint()}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if kind == "sh" {
			_ = installSh.Execute(w, data)
		} else {
			_ = installPs1.Execute(w, data)
		}
	}
}
