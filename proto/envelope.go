// Package proto définit le protocole agent ↔ serveur de Régie.
//
// Transport : JSON sur WebSocket, au-dessus d'un TLS mutuel (voir docs/adr/0001).
// Chaque message est une Envelope ; Payload dépend de Type.
// Ajouter une fonctionnalité = ajouter un fichier proto/<feature>.go, jamais
// modifier les types existants de façon incompatible.
package proto

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"
)

// Version du protocole. Incrémentée uniquement en cas de rupture.
const Version = 1

// Types de messages de base.
const (
	TypeHello       = "hello"        // agent → serveur, premier message
	TypeHelloAck    = "hello.ack"    // serveur → agent
	TypeHeartbeat   = "heartbeat"    // agent → serveur
	TypeJobRequest  = "job.request"  // serveur → agent
	TypeJobProgress = "job.progress" // agent → serveur
	TypeJobResult   = "job.result"   // agent → serveur
	TypeJobCancel   = "job.cancel"   // serveur → agent
	TypeStreamOpen  = "stream.open"  // serveur → agent
	TypeStreamData  = "stream.data"  // bidirectionnel
	TypeStreamClose = "stream.close" // bidirectionnel
	TypeReport      = "report"       // agent → serveur : données périodiques (inventaire, métriques…)
	TypeAgentUpdate = "agent.update" // serveur → agent : mise à jour signée
	TypeError       = "error"
)

// Envelope est l'enveloppe commune à tous les messages.
type Envelope struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	MachineID string          `json:"machine_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	TS        time.Time       `json:"ts"`
}

// NewID retourne un identifiant aléatoire de 16 octets en hexadécimal.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// New construit une enveloppe en sérialisant payload.
func New(typ, machineID string, payload any) (Envelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return Envelope{}, err
		}
		raw = b
	}
	return Envelope{ID: NewID(), Type: typ, MachineID: machineID, Payload: raw, TS: time.Now().UTC()}, nil
}

// MustNew est New qui panique en cas d'erreur (payloads statiques uniquement).
func MustNew(typ, machineID string, payload any) Envelope {
	e, err := New(typ, machineID, payload)
	if err != nil {
		panic(err)
	}
	return e
}

// Decode désérialise le payload dans v.
func (e Envelope) Decode(v any) error {
	if len(e.Payload) == 0 {
		return nil
	}
	return json.Unmarshal(e.Payload, v)
}

// Hello est envoyé par l'agent à la connexion.
type Hello struct {
	ProtocolVersion int      `json:"protocol_version"`
	AgentVersion    string   `json:"agent_version"`
	Hostname        string   `json:"hostname"`
	OS              string   `json:"os"`   // windows, linux, darwin
	Arch            string   `json:"arch"` // amd64, arm64
	OSName          string   `json:"os_name"`
	OSVersion       string   `json:"os_version"`
	BootTime        int64    `json:"boot_time,omitempty"`
	LoggedUser      string   `json:"logged_user,omitempty"`
	IPs             []string `json:"ips,omitempty"`
}

// HelloAck répond au Hello et transmet la configuration dynamique de l'agent.
type HelloAck struct {
	ServerTime         time.Time `json:"server_time"`
	HeartbeatSeconds   int       `json:"heartbeat_seconds"`
	MetricsSeconds     int       `json:"metrics_seconds"`
	InventoryMinutes   int       `json:"inventory_minutes"`
	PolicyMinutes      int       `json:"policy_minutes"`
	LatestAgentVersion string    `json:"latest_agent_version,omitempty"`
}

// Heartbeat : signe de vie léger.
type Heartbeat struct {
	Uptime     int64   `json:"uptime"`
	CPU        float64 `json:"cpu"`
	Mem        float64 `json:"mem"`
	LoggedUser string  `json:"logged_user,omitempty"`
}

// JobRequest demande l'exécution d'une action d'un module.
type JobRequest struct {
	JobID          string          `json:"job_id"` // identifiant de la cible (job_targets.id)
	Module         string          `json:"module"`
	Action         string          `json:"action"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	TimeoutSeconds int             `json:"timeout_seconds"`
}

// JobProgress transporte un morceau de sortie en direct.
type JobProgress struct {
	JobID  string `json:"job_id"`
	Output string `json:"output"`
}

// Statuts de job.
const (
	StatusPending   = "pending"
	StatusSent      = "sent"
	StatusRunning   = "running"
	StatusSuccess   = "success"
	StatusFailed    = "failed"
	StatusTimeout   = "timeout"
	StatusCancelled = "cancelled"
)

// JobResult clôt l'exécution.
type JobResult struct {
	JobID    string          `json:"job_id"`
	Status   string          `json:"status"`
	ExitCode int             `json:"exit_code"`
	Output   string          `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// JobCancel demande l'annulation.
type JobCancel struct {
	JobID string `json:"job_id"`
}

// StreamOpen ouvre un flux multiplexé (terminal…).
type StreamOpen struct {
	StreamID string          `json:"stream_id"`
	Kind     string          `json:"kind"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// StreamData transporte des octets (base64 dans le JSON) ou un contrôle.
type StreamData struct {
	StreamID string `json:"stream_id"`
	Data     []byte `json:"data,omitempty"`
	Control  string `json:"control,omitempty"` // ex. "resize"
	Cols     int    `json:"cols,omitempty"`
	Rows     int    `json:"rows,omitempty"`
}

// StreamClose ferme un flux.
type StreamClose struct {
	StreamID string `json:"stream_id"`
	Reason   string `json:"reason,omitempty"`
}

// Report : données poussées par l'agent. Kind identifie la fonctionnalité.
type Report struct {
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

// AgentUpdate : binaire signé (ed25519 sur le SHA-256).
type AgentUpdate struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"` // base64
}

// Error : erreur protocolaire.
type Error struct {
	Message string `json:"message"`
}
