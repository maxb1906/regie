package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// Agent : connexion persistante au serveur.
type Agent struct {
	paths Paths
	cfg   Config
	log   *slog.Logger

	sendCh    atomic.Pointer[chan proto.Envelope]
	connected atomic.Bool
	ack       atomic.Value // proto.HelloAck
	client    atomic.Pointer[http.Client]

	jmu     sync.Mutex
	running map[string]context.CancelFunc

	smu     sync.Mutex
	streams map[string]chan proto.StreamData

	loggedUser atomic.Value // string
}

// NewAgent prépare l'agent.
func NewAgent(p Paths, cfg Config, log *slog.Logger) *Agent {
	a := &Agent{paths: p, cfg: cfg, log: log, running: map[string]context.CancelFunc{}, streams: map[string]chan proto.StreamData{}}
	a.ack.Store(proto.HelloAck{HeartbeatSeconds: 30, MetricsSeconds: 60, InventoryMinutes: 360, PolicyMinutes: 30})
	a.loggedUser.Store("")
	return a
}

// --- modules.Env ---

func (a *Agent) Report(kind string, data any) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return a.Send(proto.TypeReport, proto.Report{Kind: kind, Data: raw})
}

func (a *Agent) Send(typ string, payload any) error {
	env, err := proto.New(typ, a.cfg.MachineID, payload)
	if err != nil {
		return err
	}
	if !a.connected.Load() {
		return errors.New("non connecté")
	}
	ch := a.sendCh.Load()
	if ch == nil {
		return errors.New("non connecté")
	}
	select {
	case *ch <- env:
		return nil
	case <-time.After(10 * time.Second):
		return errors.New("file d'envoi saturée")
	}
}

func (a *Agent) HTTP() *http.Client  { return a.client.Load() }
func (a *Agent) GatewayURL() string  { return a.cfg.ServerURL }
func (a *Agent) DataDir() string     { return a.paths.Dir }
func (a *Agent) Ack() proto.HelloAck { return a.ack.Load().(proto.HelloAck) }
func (a *Agent) Connected() bool     { return a.connected.Load() }
func (a *Agent) MachineID() string   { return a.cfg.MachineID }

// Run maintient la connexion avec reconnexion exponentielle (1 s → 60 s, gigue).
func (a *Agent) Run(ctx context.Context) error {
	go a.watchLoggedUser(ctx)
	backoff := time.Second
	for {
		start := time.Now()
		err := a.session(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		wait := backoff + time.Duration(rand.Int64N(int64(backoff/2)+1))
		a.log.Warn("connexion perdue, nouvelle tentative", "err", err, "dans", wait.Round(time.Millisecond))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		backoff = min(backoff*2, 60*time.Second)
	}
}

func (a *Agent) session(ctx context.Context) error {
	tlsCfg, leaf, err := LoadTLS(a.paths)
	if err != nil {
		return err
	}
	tr := &http.Transport{TLSClientConfig: tlsCfg, Proxy: http.ProxyFromEnvironment, IdleConnTimeout: 90 * time.Second}
	client := &http.Client{Transport: tr, Timeout: 0}
	a.client.Store(client)

	if time.Until(leaf.NotAfter) < 30*24*time.Hour {
		rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := Renew(rctx, a.paths, a.cfg, &http.Client{Transport: tr, Timeout: 30 * time.Second}); err != nil {
			a.log.Error("renouvellement du certificat", "err", err)
		} else {
			a.log.Info("certificat renouvelé")
		}
		cancel()
		if tlsCfg, _, err = LoadTLS(a.paths); err != nil {
			return err
		}
		tr = &http.Transport{TLSClientConfig: tlsCfg, Proxy: http.ProxyFromEnvironment}
		client = &http.Client{Transport: tr}
		a.client.Store(client)
	}

	wsURL := strings.Replace(a.cfg.ServerURL, "https://", "wss://", 1) + "/agent/ws"
	dctx, dcancel := context.WithTimeout(ctx, 20*time.Second)
	ws, _, err := websocket.Dial(dctx, wsURL, &websocket.DialOptions{HTTPClient: client, CompressionMode: websocket.CompressionContextTakeover})
	dcancel()
	if err != nil {
		return fmt.Errorf("connexion WebSocket : %w", err)
	}
	ws.SetReadLimit(64 << 20)
	defer ws.CloseNow()

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	sendCh := make(chan proto.Envelope, 512)
	a.sendCh.Store(&sendCh)

	hello := a.hello(sctx)
	env := proto.MustNew(proto.TypeHello, a.cfg.MachineID, hello)
	if err := writeJSON(sctx, ws, env); err != nil {
		return err
	}
	a.connected.Store(true)
	defer a.connected.Store(false)
	a.log.Info("connecté au serveur", "url", a.cfg.ServerURL, "machine", a.cfg.MachineID)

	// Écrivain.
	werr := make(chan error, 1)
	go func() {
		for {
			select {
			case <-sctx.Done():
				return
			case e := <-sendCh:
				wctx, wc := context.WithTimeout(sctx, 60*time.Second)
				err := writeJSON(wctx, ws, e)
				wc()
				if err != nil {
					werr <- err
					cancel()
					return
				}
			}
		}
	}()
	// Battement de cœur.
	go a.heartbeat(sctx)
	// Tâches de fond des modules.
	for name, t := range modules.Tasks() {
		go func(name string, t modules.Task) {
			defer func() {
				if p := recover(); p != nil {
					a.log.Error("panique dans une tâche", "tache", name, "panic", p)
				}
			}()
			t(sctx, a)
		}(name, t)
	}

	for {
		var in proto.Envelope
		if err := readJSON(sctx, ws, &in); err != nil {
			select {
			case e := <-werr:
				return e
			default:
			}
			return err
		}
		a.handle(sctx, in)
	}
}

func (a *Agent) handle(ctx context.Context, env proto.Envelope) {
	switch env.Type {
	case proto.TypeHelloAck:
		var ack proto.HelloAck
		if env.Decode(&ack) == nil {
			a.ack.Store(ack)
		}
	case proto.TypeJobRequest:
		var req proto.JobRequest
		if env.Decode(&req) == nil {
			a.startJob(ctx, req)
		}
	case proto.TypeJobCancel:
		var c proto.JobCancel
		if env.Decode(&c) == nil {
			a.jmu.Lock()
			if cancel, ok := a.running[c.JobID]; ok {
				cancel()
			}
			a.jmu.Unlock()
		}
	case proto.TypeStreamOpen:
		var o proto.StreamOpen
		if env.Decode(&o) == nil {
			a.openStream(ctx, o)
		}
	case proto.TypeStreamData:
		var d proto.StreamData
		if env.Decode(&d) == nil {
			a.smu.Lock()
			ch := a.streams[d.StreamID]
			a.smu.Unlock()
			if ch != nil {
				select {
				case ch <- d:
				case <-time.After(5 * time.Second):
				}
			}
		}
	case proto.TypeStreamClose:
		var c proto.StreamClose
		if env.Decode(&c) == nil {
			a.closeStream(c.StreamID)
		}
	case proto.TypeAgentUpdate:
		var u proto.AgentUpdate
		if env.Decode(&u) == nil {
			go a.selfUpdate(ctx, u)
		}
	}
}

func (a *Agent) startJob(ctx context.Context, req proto.JobRequest) {
	a.jmu.Lock()
	if _, dup := a.running[req.JobID]; dup {
		a.jmu.Unlock()
		return
	}
	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	// Le job survit à une coupure réseau : contexte détaché de la session.
	jctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	a.running[req.JobID] = cancel
	a.jmu.Unlock()

	go func() {
		defer func() {
			cancel()
			a.jmu.Lock()
			delete(a.running, req.JobID)
			a.jmu.Unlock()
		}()
		res := proto.JobResult{JobID: req.JobID}
		h, ok := modules.Lookup(req.Module)
		if !ok {
			res.Status, res.Error, res.ExitCode = proto.StatusFailed, "module inconnu de l'agent : "+req.Module, -1
			a.sendResult(res)
			return
		}
		job := modules.NewJob(jctx, req.JobID, a, func(out string) {
			if !strings.HasPrefix(req.JobID, "rpc:") {
				_ = a.Send(proto.TypeJobProgress, proto.JobProgress{JobID: req.JobID, Output: out})
			}
		})
		var r modules.Result
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("panique dans le module %s : %v", req.Module, p)
				}
			}()
			r, err = h(job, req.Action, req.Payload)
		}()
		job.Flush()
		res.ExitCode = r.ExitCode
		res.Output = r.Output
		if r.Data != nil {
			res.Data, _ = json.Marshal(r.Data)
		}
		switch {
		case errors.Is(jctx.Err(), context.DeadlineExceeded):
			res.Status, res.Error = proto.StatusTimeout, "délai d'exécution dépassé"
		case errors.Is(jctx.Err(), context.Canceled):
			res.Status, res.Error = proto.StatusCancelled, "annulé"
		case err != nil:
			res.Status, res.Error = proto.StatusFailed, err.Error()
			if res.ExitCode == 0 {
				res.ExitCode = -1
			}
		case r.ExitCode != 0 || r.Failed:
			res.Status = proto.StatusFailed
		default:
			res.Status = proto.StatusSuccess
		}
		a.sendResult(res)
	}()
}

// sendResult réessaie jusqu'à la reconnexion (le résultat ne doit pas se perdre).
func (a *Agent) sendResult(res proto.JobResult) {
	for i := 0; i < 120; i++ {
		if a.Send(proto.TypeJobResult, res) == nil {
			return
		}
		time.Sleep(5 * time.Second)
	}
	a.log.Error("résultat de job perdu", "job", res.JobID)
}

type agentStream struct {
	id   string
	a    *Agent
	recv chan proto.StreamData
}

func (s *agentStream) Recv() <-chan proto.StreamData { return s.recv }
func (s *agentStream) Send(b []byte) error {
	return s.a.Send(proto.TypeStreamData, proto.StreamData{StreamID: s.id, Data: b})
}

func (a *Agent) openStream(ctx context.Context, o proto.StreamOpen) {
	h, ok := modules.LookupStream(o.Kind)
	if !ok {
		_ = a.Send(proto.TypeStreamClose, proto.StreamClose{StreamID: o.StreamID, Reason: "type de flux inconnu"})
		return
	}
	ch := make(chan proto.StreamData, 256)
	a.smu.Lock()
	a.streams[o.StreamID] = ch
	a.smu.Unlock()
	s := &agentStream{id: o.StreamID, a: a, recv: ch}
	go func() {
		reason := ""
		defer func() {
			if p := recover(); p != nil {
				reason = fmt.Sprint("panique : ", p)
			}
			a.closeStream(o.StreamID)
			_ = a.Send(proto.TypeStreamClose, proto.StreamClose{StreamID: o.StreamID, Reason: reason})
		}()
		if err := h(ctx, a, s, o.Params); err != nil {
			reason = err.Error()
			_ = s.Send([]byte("\r\n[regie] " + err.Error() + "\r\n"))
		}
	}()
}

func (a *Agent) closeStream(id string) {
	a.smu.Lock()
	defer a.smu.Unlock()
	if ch, ok := a.streams[id]; ok {
		close(ch)
		delete(a.streams, id)
	}
}

func (a *Agent) heartbeat(ctx context.Context) {
	_, _ = cpu.Percent(0, false)
	for {
		iv := time.Duration(a.Ack().HeartbeatSeconds) * time.Second
		if iv < 5*time.Second {
			iv = 30 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(iv):
		}
		hb := proto.Heartbeat{LoggedUser: a.loggedUser.Load().(string)}
		if up, err := host.Uptime(); err == nil {
			hb.Uptime = int64(up)
		}
		if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
			hb.CPU = round1(p[0])
		}
		if vm, err := mem.VirtualMemory(); err == nil {
			hb.Mem = round1(vm.UsedPercent)
		}
		_ = a.Send(proto.TypeHeartbeat, hb)
	}
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

func (a *Agent) hello(ctx context.Context) proto.Hello {
	h := proto.Hello{ProtocolVersion: proto.Version, AgentVersion: Version, OS: runtime.GOOS, Arch: runtime.GOARCH, LoggedUser: a.loggedUser.Load().(string)}
	h.Hostname, _ = os.Hostname()
	if hi, err := host.InfoWithContext(ctx); err == nil {
		h.OSName = OSDisplayName(hi)
		h.OSVersion = hi.PlatformVersion
		h.BootTime = int64(hi.BootTime)
	}
	h.IPs = LocalIPs()
	return h
}

// OSDisplayName : libellé lisible de l'OS.
func OSDisplayName(hi *host.InfoStat) string {
	switch hi.OS {
	case "windows":
		return hi.Platform // ex. « Microsoft Windows 11 Pro »
	case "darwin":
		return "macOS " + hi.PlatformVersion
	default:
		name := hi.Platform
		if name != "" {
			name = strings.ToUpper(name[:1]) + name[1:]
		}
		return strings.TrimSpace(name + " " + hi.PlatformVersion)
	}
}

// LocalIPs : adresses IPv4 non locales.
func LocalIPs() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, ad := range addrs {
			if ipn, ok := ad.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLinkLocalUnicast() {
				out = append(out, ipn.IP.String())
			}
		}
	}
	return out
}

func (a *Agent) watchLoggedUser(ctx context.Context) {
	for {
		lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		u := platform.LoggedUser(lctx)
		cancel()
		a.loggedUser.Store(u)
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Minute):
		}
	}
}

func readJSON(ctx context.Context, ws *websocket.Conn, v any) error {
	_, b, err := ws.Read(ctx)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func writeJSON(ctx context.Context, ws *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ws.Write(ctx, websocket.MessageText, b)
}
