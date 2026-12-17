// Package agentgw : passerelle des agents. Hub WebSocket (présence, routage des
// messages), enrôlement par jeton, renouvellement des certificats et flux
// multiplexés (terminal).
package agentgw

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/proto"
)

// ErrOffline : la machine n'est pas connectée.
var ErrOffline = errors.New("machine hors ligne")

// MessageHandler traite un message reçu d'un agent.
type MessageHandler func(ctx context.Context, machineID string, env proto.Envelope)

// ReportHandler traite un Report d'un type donné.
type ReportHandler func(ctx context.Context, machineID string, data json.RawMessage)

// ConnectHandler est appelé à chaque connexion d'agent (après le hello).
type ConnectHandler func(ctx context.Context, machineID string, hello proto.Hello)

type conn struct {
	machineID string
	ws        *websocket.Conn
	send      chan proto.Envelope
	hello     proto.Hello
	cancel    context.CancelFunc
}

// Hub : registre des agents connectés.
type Hub struct {
	db  *pgxpool.Pool
	log *slog.Logger

	mu    sync.RWMutex
	conns map[string]*conn

	hmu          sync.RWMutex
	typeHandlers map[string][]MessageHandler
	reports      map[string][]ReportHandler
	onConnect    []ConnectHandler
	onDisconnect []func(ctx context.Context, machineID string)

	smu     sync.Mutex
	streams map[string]*Stream

	// Config transmise aux agents dans hello.ack.
	Ack proto.HelloAck
}

// NewHub crée le hub.
func NewHub(db *pgxpool.Pool, log *slog.Logger) *Hub {
	return &Hub{
		db: db, log: log,
		conns:        map[string]*conn{},
		typeHandlers: map[string][]MessageHandler{},
		reports:      map[string][]ReportHandler{},
		streams:      map[string]*Stream{},
		Ack: proto.HelloAck{
			HeartbeatSeconds: 30,
			MetricsSeconds:   60,
			InventoryMinutes: 360,
			PolicyMinutes:    30,
		},
	}
}

// HandleType enregistre un gestionnaire pour un type d'enveloppe.
func (h *Hub) HandleType(typ string, fn MessageHandler) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.typeHandlers[typ] = append(h.typeHandlers[typ], fn)
}

// HandleReport enregistre un gestionnaire de Report.
func (h *Hub) HandleReport(kind string, fn ReportHandler) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.reports[kind] = append(h.reports[kind], fn)
}

// OnConnect enregistre un rappel de connexion.
func (h *Hub) OnConnect(fn ConnectHandler) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.onConnect = append(h.onConnect, fn)
}

// OnDisconnect enregistre un rappel de déconnexion.
func (h *Hub) OnDisconnect(fn func(ctx context.Context, machineID string)) {
	h.hmu.Lock()
	defer h.hmu.Unlock()
	h.onDisconnect = append(h.onDisconnect, fn)
}

// Online indique si la machine est connectée.
func (h *Hub) Online(machineID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.conns[machineID]
	return ok
}

// OnlineCount : nombre d'agents connectés.
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.conns)
}

// HelloOf retourne le hello de la connexion courante.
func (h *Hub) HelloOf(machineID string) (proto.Hello, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	c, ok := h.conns[machineID]
	if !ok {
		return proto.Hello{}, false
	}
	return c.hello, true
}

// Send envoie une enveloppe à un agent (non bloquant au-delà de 5 s).
func (h *Hub) Send(machineID string, env proto.Envelope) error {
	h.mu.RLock()
	c, ok := h.conns[machineID]
	h.mu.RUnlock()
	if !ok {
		return ErrOffline
	}
	env.MachineID = machineID
	select {
	case c.send <- env:
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("file d'envoi de l'agent saturée")
	}
}

// SendTyped construit puis envoie.
func (h *Hub) SendTyped(machineID, typ string, payload any) error {
	env, err := proto.New(typ, machineID, payload)
	if err != nil {
		return err
	}
	return h.Send(machineID, env)
}

// Disconnect ferme la connexion d'une machine (révocation).
func (h *Hub) Disconnect(machineID string) {
	h.mu.RLock()
	c, ok := h.conns[machineID]
	h.mu.RUnlock()
	if ok {
		c.cancel()
	}
}

// serve gère une connexion authentifiée jusqu'à sa fermeture.
func (h *Hub) serve(ctx context.Context, machineID string, ws *websocket.Conn) {
	ws.SetReadLimit(64 << 20)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Premier message : hello (10 s max).
	hctx, hcancel := context.WithTimeout(ctx, 10*time.Second)
	var first proto.Envelope
	err := readJSON(hctx, ws, &first)
	hcancel()
	if err != nil || first.Type != proto.TypeHello {
		ws.Close(websocket.StatusPolicyViolation, "hello attendu")
		return
	}
	var hello proto.Hello
	if err := first.Decode(&hello); err != nil {
		ws.Close(websocket.StatusPolicyViolation, "hello invalide")
		return
	}

	c := &conn{machineID: machineID, ws: ws, send: make(chan proto.Envelope, 256), hello: hello, cancel: cancel}
	h.mu.Lock()
	if old, ok := h.conns[machineID]; ok {
		old.cancel() // une seule connexion par machine
	}
	h.conns[machineID] = c
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		if h.conns[machineID] == c {
			delete(h.conns, machineID)
		}
		h.mu.Unlock()
		dctx, dcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer dcancel()
		if !h.Online(machineID) {
			_, _ = h.db.Exec(dctx, `UPDATE machines SET online=false, last_seen=now() WHERE id=$1`, machineID)
			h.hmu.RLock()
			ds := append([]func(context.Context, string){}, h.onDisconnect...)
			h.hmu.RUnlock()
			for _, fn := range ds {
				fn(dctx, machineID)
			}
			h.closeStreamsOf(machineID)
		}
		h.log.Info("agent déconnecté", "machine", machineID)
	}()

	ip := ""
	if len(hello.IPs) > 0 {
		ip = hello.IPs[0]
	}
	_, err = h.db.Exec(ctx, `UPDATE machines SET online=true, last_seen=now(), hostname=$2, os=$3, os_name=$4, os_version=$5,
		arch=$6, agent_version=$7, logged_user=$8, ip=CASE WHEN $9 = '' THEN ip ELSE $9 END WHERE id=$1`,
		machineID, hello.Hostname, hello.OS, hello.OSName, hello.OSVersion, hello.Arch, hello.AgentVersion, hello.LoggedUser, ip)
	if err != nil {
		h.log.Error("mise à jour machine", "err", err)
	}
	h.log.Info("agent connecté", "machine", machineID, "hostname", hello.Hostname, "version", hello.AgentVersion)

	// Écrivain.
	go func() {
		ping := time.NewTicker(30 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case env := <-c.send:
				wctx, wcancel := context.WithTimeout(ctx, 30*time.Second)
				err := writeJSON(wctx, ws, env)
				wcancel()
				if err != nil {
					cancel()
					return
				}
			case <-ping.C:
				pctx, pcancel := context.WithTimeout(ctx, 15*time.Second)
				err := ws.Ping(pctx)
				pcancel()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	ack := h.Ack
	ack.ServerTime = time.Now().UTC()
	_ = h.SendTyped(machineID, proto.TypeHelloAck, ack)

	h.hmu.RLock()
	cs := append([]ConnectHandler{}, h.onConnect...)
	h.hmu.RUnlock()
	for _, fn := range cs {
		go fn(context.WithoutCancel(ctx), machineID, hello)
	}

	for {
		var env proto.Envelope
		if err := readJSON(ctx, ws, &env); err != nil {
			ws.Close(websocket.StatusNormalClosure, "")
			return
		}
		env.MachineID = machineID // jamais celui fourni par l'agent
		h.dispatch(ctx, machineID, env)
	}
}

func (h *Hub) dispatch(ctx context.Context, machineID string, env proto.Envelope) {
	switch env.Type {
	case proto.TypeHeartbeat:
		var hb proto.Heartbeat
		if env.Decode(&hb) == nil {
			_, _ = h.db.Exec(ctx, `UPDATE machines SET last_seen=now(), online=true, cpu_pct=$2, mem_pct=$3, logged_user=$4 WHERE id=$1`,
				machineID, hb.CPU, hb.Mem, hb.LoggedUser)
		}
		return
	case proto.TypeStreamData, proto.TypeStreamClose:
		h.routeStream(machineID, env)
		return
	case proto.TypeReport:
		var rep proto.Report
		if err := env.Decode(&rep); err != nil {
			return
		}
		h.hmu.RLock()
		hs := h.reports[rep.Kind]
		h.hmu.RUnlock()
		for _, fn := range hs {
			func() {
				defer h.recoverPanic("report " + rep.Kind)
				fn(ctx, machineID, rep.Data)
			}()
		}
		return
	}
	h.hmu.RLock()
	hs := h.typeHandlers[env.Type]
	h.hmu.RUnlock()
	for _, fn := range hs {
		func() {
			defer h.recoverPanic(env.Type)
			fn(ctx, machineID, env)
		}()
	}
}

func (h *Hub) recoverPanic(what string) {
	if r := recover(); r != nil {
		h.log.Error("panique dans un gestionnaire d'agent", "message", what, "panic", r)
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
