// Command agentsim simule un parc d'agents Régie pour les tests de charge.
//
// Chaque agent simulé s'enrôle avec un nom et une clé matérielle uniques, ouvre
// la même connexion mTLS + WebSocket qu'un vrai agent, envoie un inventaire,
// des métriques et des battements de cœur, et répond « succès » à tout job.
// Rien n'est exécuté sur la machine qui lance la simulation.
//
//	go run ./tools/agentsim -server https://localhost:8443 -token JETON -n 500
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/maxb1906/regie/proto"
)

var (
	server   = flag.String("server", "https://localhost:8443", "URL de la passerelle agents")
	token    = flag.String("token", "", "jeton d'enrôlement (requis au premier lancement)")
	count    = flag.Int("n", 50, "nombre d'agents simulés")
	dir      = flag.String("dir", ".agentsim", "dossier des identités simulées (réutilisées d'un lancement à l'autre)")
	prefix   = flag.String("prefix", "SIM", "préfixe des noms de machine")
	rampMS   = flag.Int("ramp", 20, "délai entre deux connexions (ms)")
	duration = flag.Duration("duration", 0, "durée de la simulation (0 = jusqu'à Ctrl+C)")
)

var stats struct {
	connected, sent, jobs, errors atomic.Int64
}

func main() {
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}
	if err := os.MkdirAll(*dir, 0o700); err != nil {
		log.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 1; i <= *count; i++ {
		s := &sim{n: i, name: fmt.Sprintf("%s-%04d", *prefix, i), dir: filepath.Join(*dir, fmt.Sprintf("%s-%04d", *prefix, i))}
		if i%3 == 0 {
			s.os = "linux"
		} else {
			s.os = "windows"
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.run(ctx) }()
		select {
		case <-ctx.Done():
		case <-time.After(time.Duration(*rampMS) * time.Millisecond):
		}
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	start := time.Now()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			report(start)
			return
		case <-tick.C:
			report(start)
		}
	}
}

func report(start time.Time) {
	log.Printf("%s  connectés %d/%d  messages envoyés %d  jobs traités %d  erreurs %d",
		time.Since(start).Round(time.Second), stats.connected.Load(), *count, stats.sent.Load(), stats.jobs.Load(), stats.errors.Load())
}

type sim struct {
	n         int
	name, os  string
	dir       string
	machineID string
	ws        *websocket.Conn
	wmu       sync.Mutex
}

func (s *sim) run(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		if err := s.session(ctx); err != nil && ctx.Err() == nil {
			stats.errors.Add(1)
			log.Printf("%s : %v", s.name, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff + time.Duration(mrand.Int64N(int64(backoff)))):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (s *sim) enroll(ctx context.Context) error {
	if *token == "" {
		return errors.New("identité absente : relancer avec -token")
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: s.name}}, key)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(proto.EnrollRequest{
		Token: *token, Hostname: s.name, OS: s.os, Arch: "amd64", MachineKey: "agentsim-" + s.name,
		CSR: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csr})),
	})
	// Premier contact : l'AC n'est pas encore connue (simulation uniquement).
	cl := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(*server, "/")+"/agent/enroll", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("enrôlement HTTP %d : %s", resp.StatusCode, strings.TrimSpace(string(rb)))
	}
	var er proto.EnrollResponse
	if err := json.Unmarshal(rb, &er); err != nil {
		return err
	}
	kder, _ := x509.MarshalECPrivateKey(key)
	files := map[string][]byte{
		"agent.key": pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}),
		"agent.crt": []byte(er.CertificatePEM),
		"ca.crt":    []byte(er.CAPEM),
		"id":        []byte(er.MachineID),
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(s.dir, n), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (s *sim) tlsConfig() (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(filepath.Join(s.dir, "agent.crt"), filepath.Join(s.dir, "agent.key"))
	if err != nil {
		return nil, err
	}
	caPEM, err := os.ReadFile(filepath.Join(s.dir, "ca.crt"))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	return &tls.Config{
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("aucun certificat serveur")
			}
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: pool, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
			return err
		},
	}, nil
}

func (s *sim) session(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(s.dir, "id")); err != nil {
		if err := s.enroll(ctx); err != nil {
			return err
		}
	}
	id, _ := os.ReadFile(filepath.Join(s.dir, "id"))
	s.machineID = strings.TrimSpace(string(id))
	tc, err := s.tlsConfig()
	if err != nil {
		return err
	}
	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: tc}}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	ws, _, err := websocket.Dial(dctx, strings.Replace(strings.TrimRight(*server, "/"), "https://", "wss://", 1)+"/agent/ws", &websocket.DialOptions{HTTPClient: cl})
	cancel()
	if err != nil {
		return err
	}
	ws.SetReadLimit(64 << 20)
	defer ws.CloseNow()
	s.ws = ws

	osName := map[string]string{"windows": "Microsoft Windows 11 Pro", "linux": "Debian GNU/Linux 13"}[s.os]
	ip := fmt.Sprintf("10.99.%d.%d", s.n/250, s.n%250+1)
	if err := s.send(ctx, proto.TypeHello, proto.Hello{
		ProtocolVersion: proto.Version, AgentVersion: "sim", Hostname: s.name, OS: s.os, Arch: "amd64",
		OSName: osName, OSVersion: "sim", BootTime: time.Now().Add(-48 * time.Hour).Unix(), IPs: []string{ip},
	}); err != nil {
		return err
	}
	var env proto.Envelope
	if err := s.read(ctx, &env); err != nil {
		return err
	}
	var ack proto.HelloAck
	_ = env.Decode(&ack)
	stats.connected.Add(1)
	defer stats.connected.Add(-1)

	sctx, scancel := context.WithCancel(ctx)
	defer scancel()
	go s.periodic(sctx, ack, osName, ip)
	for {
		var in proto.Envelope
		if err := s.read(sctx, &in); err != nil {
			return err
		}
		switch in.Type {
		case proto.TypeJobRequest:
			var jr proto.JobRequest
			if in.Decode(&jr) == nil {
				stats.jobs.Add(1)
				go func() {
					time.Sleep(time.Duration(200+mrand.IntN(800)) * time.Millisecond)
					_ = s.send(sctx, proto.TypeJobResult, proto.JobResult{JobID: jr.JobID, Status: proto.StatusSuccess, Output: fmt.Sprintf("simulation : %s.%s sur %s\n", jr.Module, jr.Action, s.name)})
				}()
			}
		case proto.TypeStreamOpen:
			var so proto.StreamOpen
			if in.Decode(&so) == nil {
				_ = s.send(sctx, proto.TypeStreamClose, proto.StreamClose{StreamID: so.StreamID, Reason: "agent simulé"})
			}
		}
	}
}

func (s *sim) periodic(ctx context.Context, ack proto.HelloAck, osName, ip string) {
	hb := time.Duration(max(ack.HeartbeatSeconds, 5)) * time.Second
	mt := time.Duration(max(ack.MetricsSeconds, 10)) * time.Second
	_ = s.report(ctx, proto.ReportInventory, s.inventory(osName, ip))
	base := 5 + mrand.Float64()*30
	hbT, mtT := time.NewTicker(hb), time.NewTicker(mt)
	defer hbT.Stop()
	defer mtT.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hbT.C:
			_ = s.send(ctx, proto.TypeHeartbeat, proto.Heartbeat{Uptime: 172800, CPU: base, Mem: 40 + base/2})
		case <-mtT.C:
			cpu := base + mrand.Float64()*10
			_ = s.report(ctx, proto.ReportMetrics, proto.Metrics{CPUAvg: cpu, CPUMax: cpu + 15, MemPct: 40 + base/2, DiskMaxPct: 50 + base, Disks: map[string]float64{"C:": 50 + base}, Uptime: 172800, PeriodSec: int(mt.Seconds())})
		}
	}
}

func (s *sim) inventory(osName, ip string) proto.Inventory {
	inv := proto.Inventory{
		Hostname: s.name,
		OS:       proto.OSInfo{Family: s.os, Name: osName, Version: "sim", Arch: "amd64"},
		Hardware: proto.Hardware{Manufacturer: "Simulation", Model: "Agent simulé", Serial: s.name, CPUModel: "CPU simulé", CPUCores: 4, CPUThreads: 8, MemoryBytes: 16 << 30, IsVirtual: true},
		Disks:    []proto.Disk{{Mount: "C:", FSType: "NTFS", TotalBytes: 512 << 30, FreeBytes: 200 << 30, UsedPct: 61}},
		Network:  []proto.NetInterface{{Name: "eth0", MAC: fmt.Sprintf("02:00:00:00:%02x:%02x", s.n/256, s.n%256), IPs: []string{ip}, Prefixes: []int{24}}},
		Gateways: []string{fmt.Sprintf("10.99.%d.254", s.n/250)},
		Software: []proto.Software{{Name: "Navigateur simulé", Version: "1.0", Publisher: "Simulation"}, {Name: "Suite bureautique simulée", Version: "2.3", Publisher: "Simulation"}},
	}
	b, _ := json.Marshal(inv)
	h := sha256.Sum256(b)
	inv.Hash = hex.EncodeToString(h[:])
	return inv
}

func (s *sim) report(ctx context.Context, kind string, data any) error {
	raw, _ := json.Marshal(data)
	return s.send(ctx, proto.TypeReport, proto.Report{Kind: kind, Data: raw})
}

func (s *sim) send(ctx context.Context, typ string, payload any) error {
	env, err := proto.New(typ, s.machineID, payload)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(env)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.ws.Write(wctx, websocket.MessageText, b); err != nil {
		return err
	}
	stats.sent.Add(1)
	return nil
}

func (s *sim) read(ctx context.Context, v any) error {
	_, b, err := s.ws.Read(ctx)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
