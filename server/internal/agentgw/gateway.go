package agentgw

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/audit"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/pki"
)

// Gateway : serveur HTTPS + mTLS des agents.
type Gateway struct {
	Hub   *Hub
	CA    *pki.CA
	db    *pgxpool.Pool
	audit *audit.Log
	cfg   core.Config
	log   *slog.Logger

	// AgentRoutes : routes supplémentaires exigeant un certificat client
	// (ex. téléchargement de paquets). Le machine_id est dans le contexte.
	AgentRoutes chi.Router

	limiter *rateLimiter
}

// NewGateway crée la passerelle.
func NewGateway(hub *Hub, ca *pki.CA, db *pgxpool.Pool, a *audit.Log, cfg core.Config, log *slog.Logger) *Gateway {
	g := &Gateway{Hub: hub, CA: ca, db: db, audit: a, cfg: cfg, log: log, limiter: newRateLimiter(30, time.Minute)}
	g.AgentRoutes = chi.NewRouter()
	return g
}

type machineKey struct{}

// MachineFrom : machine authentifiée par certificat (routes AgentRoutes).
func MachineFrom(ctx context.Context) string {
	s, _ := ctx.Value(machineKey{}).(string)
	return s
}

// TLSConfig : certificat serveur signé par l'AC, certificat client facultatif
// (vérifié s'il est présenté ; exigé par les routes protégées).
func (g *Gateway) TLSConfig() (*tls.Config, error) {
	cert, err := g.CA.ServerCertificate(g.cfg.AgentTLSHosts)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		ClientCAs:    g.CA.Pool(),
		ClientAuth:   tls.VerifyClientCertIfGiven,
	}, nil
}

// Router : routes de la passerelle.
func (g *Gateway) Router() http.Handler {
	r := chi.NewRouter()
	r.Post("/agent/enroll", g.handleEnroll)
	r.Get("/download/ca.pem", g.handleCA)
	r.Get("/download/agent/{os}/{arch}", g.handleBinary)
	r.Get("/download/install.sh", g.handleInstallScript("sh"))
	r.Get("/download/install.ps1", g.handleInstallScript("ps1"))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	r.Group(func(r chi.Router) {
		r.Use(g.requireAgentCert)
		r.Get("/agent/ws", g.handleWS)
		r.Post("/agent/renew", g.handleRenew)
		r.Get("/agent/binary/{os}/{arch}", g.handleBinary)
		r.Mount("/agent/x", g.AgentRoutes)
	})
	return r
}

// requireAgentCert authentifie l'agent par son certificat client.
func (g *Gateway) requireAgentCert(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "certificat client requis", http.StatusUnauthorized)
			return
		}
		cert := r.TLS.PeerCertificates[0]
		serial := cert.SerialNumber.Text(16)
		if g.CA.IsRevoked(serial) {
			http.Error(w, "certificat révoqué", http.StatusForbidden)
			return
		}
		if !hasClientAuth(cert) {
			http.Error(w, "usage du certificat invalide", http.StatusForbidden)
			return
		}
		machineID := cert.Subject.CommonName
		var revoked bool
		err := g.db.QueryRow(r.Context(), `SELECT revoked FROM machines WHERE id::text=$1`, machineID).Scan(&revoked)
		if err != nil || revoked {
			http.Error(w, "machine inconnue ou révoquée", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), machineKey{}, machineID)))
	})
}

func hasClientAuth(c *x509.Certificate) bool {
	for _, u := range c.ExtKeyUsage {
		if u == x509.ExtKeyUsageClientAuth {
			return true
		}
	}
	return false
}

func (g *Gateway) handleWS(w http.ResponseWriter, r *http.Request) {
	machineID := MachineFrom(r.Context())
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionContextTakeover})
	if err != nil {
		return
	}
	g.Hub.serve(context.WithoutCancel(r.Context()), machineID, ws)
}

func (g *Gateway) handleEnroll(w http.ResponseWriter, r *http.Request) {
	ip := core.ClientIP(r, false)
	// Seuls les échecs comptent : un site entier derrière une même IP NAT doit
	// pouvoir s'enrôler d'un coup (déploiement par GPO au démarrage).
	if g.limiter.blocked(ip) {
		http.Error(w, "trop de tentatives échouées, réessayer dans une minute", http.StatusTooManyRequests)
		return
	}
	var req proto.EnrollRequest
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		core.Fail(w, r, core.ErrBadRequest("requête invalide"))
		return
	}
	ctx := core.WithActor(r.Context(), core.Actor{Username: "agent:" + req.Hostname, IP: ip})
	resp, err := g.Enroll(ctx, req, ip)
	if err != nil {
		g.log.Warn("enrôlement refusé", "ip", ip, "hostname", req.Hostname, "err", err)
		g.limiter.fail(ip)
		core.Fail(w, r, err)
		return
	}
	core.OK(w, resp)
}

// Enroll consomme un jeton, crée (ou retrouve) la machine et signe son certificat.
func (g *Gateway) Enroll(ctx context.Context, req proto.EnrollRequest, ip string) (*proto.EnrollResponse, error) {
	if req.Token == "" || req.CSR == "" || req.Hostname == "" {
		return nil, core.ErrBadRequest("jeton, CSR et nom d'hôte obligatoires")
	}
	var resp proto.EnrollResponse
	err := pgx.BeginFunc(ctx, g.db, func(tx pgx.Tx) error {
		var tokenID string
		var groupID *string
		err := tx.QueryRow(ctx, `SELECT id::text, group_id::text FROM enrollment_tokens
			WHERE token_hash=$1 AND NOT revoked AND expires_at > now() AND uses < max_uses FOR UPDATE`,
			core.SHA256Hex(req.Token)).Scan(&tokenID, &groupID)
		if core.IsNoRows(err) {
			return core.ErrUnauthorized("jeton d'enrôlement invalide, expiré ou épuisé")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE enrollment_tokens SET uses = uses + 1 WHERE id=$1`, tokenID); err != nil {
			return err
		}
		var machineID string
		if req.MachineKey != "" {
			err = tx.QueryRow(ctx, `SELECT id::text FROM machines WHERE machine_key=$1 AND NOT revoked`, req.MachineKey).Scan(&machineID)
			if err != nil && !core.IsNoRows(err) {
				return err
			}
		}
		var key any
		if req.MachineKey != "" {
			key = req.MachineKey
		}
		if machineID == "" {
			err = tx.QueryRow(ctx, `INSERT INTO machines(machine_key, hostname, group_id, os, arch, ip)
				VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`, key, req.Hostname, groupID, req.OS, req.Arch, ip).Scan(&machineID)
			if err != nil {
				return err
			}
		} else if groupID != nil {
			if _, err := tx.Exec(ctx, `UPDATE machines SET group_id=$2 WHERE id=$1`, machineID, *groupID); err != nil {
				return err
			}
		}
		certPEM, serial, notAfter, err := g.CA.SignAgentCSR(req.CSR, machineID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE machines SET cert_serial=$2, cert_not_after=$3, hostname=$4 WHERE id=$1`,
			machineID, serial, notAfter, req.Hostname); err != nil {
			return err
		}
		resp = proto.EnrollResponse{MachineID: machineID, CertificatePEM: certPEM, CAPEM: string(g.CA.CertPEM()), UpdatePublicKey: g.CA.UpdatePublicKey()}
		return nil
	})
	if err != nil {
		_ = g.audit.Record(ctx, "agent.enroll_failed", req.Hostname, "", map[string]any{"ip": ip, "error": err.Error()})
		return nil, err
	}
	return &resp, g.audit.Record(ctx, "agent.enroll", req.Hostname, resp.MachineID, map[string]any{"ip": ip, "os": req.OS, "arch": req.Arch})
}

func (g *Gateway) handleRenew(w http.ResponseWriter, r *http.Request) {
	machineID := MachineFrom(r.Context())
	var req proto.RenewRequest
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		core.Fail(w, r, core.ErrBadRequest("requête invalide"))
		return
	}
	certPEM, serial, notAfter, err := g.CA.SignAgentCSR(req.CSR, machineID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := g.db.Exec(r.Context(), `UPDATE machines SET cert_serial=$2, cert_not_after=$3 WHERE id=$1`, machineID, serial, notAfter); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := core.WithActor(r.Context(), core.Actor{Username: "agent", IP: core.ClientIP(r, false)})
	_ = g.audit.Record(ctx, "agent.cert_renewed", machineID, machineID, map[string]any{"serial": serial})
	core.OK(w, proto.RenewResponse{CertificatePEM: certPEM})
}

func (g *Gateway) handleCA(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/x-pem-file")
	_, _ = w.Write(g.CA.CertPEM())
}

// CAFingerprint : empreinte SHA-256 du certificat de l'AC (épinglée par les agents).
func (g *Gateway) CAFingerprint() string {
	block := g.CA.CertPEM()
	cert, _ := parsePEMCert(block)
	if cert == nil {
		return ""
	}
	s := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(s[:])
}

var osArchRe = regexp.MustCompile(`^(windows|linux|darwin)$`)
var archRe = regexp.MustCompile(`^(amd64|arm64|386|arm)$`)

// BinaryPath retourne le chemin du binaire d'agent pour un couple OS/architecture.
func BinaryPath(cfg core.Config, osName, arch string) string {
	name := fmt.Sprintf("regie-agent-%s-%s", osName, arch)
	if osName == "windows" {
		name += ".exe"
	}
	return filepath.Join(cfg.DataDir, "agents", name)
}

func (g *Gateway) handleBinary(w http.ResponseWriter, r *http.Request) {
	o, a := chi.URLParam(r, "os"), chi.URLParam(r, "arch")
	if !osArchRe.MatchString(o) || !archRe.MatchString(a) {
		http.NotFound(w, r)
		return
	}
	p := BinaryPath(g.cfg, o, a)
	f, err := os.Open(p)
	if err != nil {
		http.Error(w, "binaire d'agent non disponible pour "+o+"/"+a, http.StatusNotFound)
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename="+filepath.Base(p))
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

// FileSHA256 calcule l'empreinte d'un fichier.
func FileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// rateLimiter : limiteur simple par IP (fenêtre fixe).
type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *rateLimiter) recent(key string, now time.Time) []time.Time {
	list := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			list = append(list, t)
		}
	}
	if len(list) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = list
	return list
}

// blocked : vrai si la clé a atteint le maximum d'échecs sur la fenêtre.
func (l *rateLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key, time.Now())) >= l.max
}

// fail enregistre un échec.
func (l *rateLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.hits[key] = append(l.recent(key, now), now)
}

// PublicAgentURL : URL de la passerelle sans barre finale.
func (g *Gateway) PublicAgentURL() string { return strings.TrimRight(g.cfg.AgentURL, "/") }
