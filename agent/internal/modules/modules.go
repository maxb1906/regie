// Package modules : framework de modules de l'agent. Chaque fonctionnalité vit
// dans agent/internal/modules/<nom>/ et s'enregistre depuis init() :
//
//	modules.Register("echo", handler)            // actions de jobs
//	modules.RegisterStream("shell", handler)     // flux interactifs
//	modules.RegisterTask("inventory", task)      // tâches de fond
//
// Aucun registre central à éditer : l'import du paquet suffit
// (voir agent/internal/modules/all).
package modules

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/maxb1906/regie/proto"
)

// Env : services de l'agent mis à disposition des modules.
type Env interface {
	// Report envoie un rapport au serveur (proto.Report).
	Report(kind string, data any) error
	// Send envoie une enveloppe brute.
	Send(typ string, payload any) error
	// HTTP : client mTLS vers la passerelle (téléchargement de paquets…).
	HTTP() *http.Client
	// GatewayURL : URL de base de la passerelle.
	GatewayURL() string
	// DataDir : répertoire de travail de l'agent.
	DataDir() string
	// Ack : configuration dynamique reçue du serveur.
	Ack() proto.HelloAck
	// Connected indique si l'agent est connecté.
	Connected() bool
}

// Job : contexte d'exécution d'une action.
type Job struct {
	context.Context
	ID      string
	Env     Env
	mu      sync.Mutex
	pending []byte
	flushT  *time.Timer
	send    func(string)
}

// NewJob prépare un contexte de job (utilisé par le cœur de l'agent).
func NewJob(ctx context.Context, id string, env Env, send func(string)) *Job {
	return &Job{Context: ctx, ID: id, Env: env, send: send}
}

// Progress envoie de la sortie en direct (regroupée toutes les 300 ms).
func (j *Job) Progress(s string) {
	if j.send == nil || s == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.pending = append(j.pending, s...)
	if len(j.pending) > 32<<10 {
		j.flushLocked()
		return
	}
	if j.flushT == nil {
		j.flushT = time.AfterFunc(300*time.Millisecond, func() {
			j.mu.Lock()
			defer j.mu.Unlock()
			j.flushLocked()
		})
	}
}

// Flush envoie la sortie en attente.
func (j *Job) Flush() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushLocked()
}

func (j *Job) flushLocked() {
	if j.flushT != nil {
		j.flushT.Stop()
		j.flushT = nil
	}
	if len(j.pending) > 0 {
		j.send(string(j.pending))
		j.pending = nil
	}
}

// Progressf : Progress formaté avec saut de ligne.
func (j *Job) Progressf(format string, a ...any) { j.Progress(fmt.Sprintf(format, a...) + "\n") }

// Result : résultat d'une action.
type Result struct {
	ExitCode int
	Output   string
	Data     any
	// Failed force l'échec même avec un code retour 0.
	Failed bool
}

// Handler traite une action d'un module.
type Handler func(j *Job, action string, payload json.RawMessage) (Result, error)

// Stream : flux interactif côté agent.
type Stream interface {
	// Recv : données reçues du serveur (fermé à la fin du flux).
	Recv() <-chan proto.StreamData
	// Send envoie des octets au serveur.
	Send(b []byte) error
}

// StreamHandler gère un flux jusqu'à sa fin.
type StreamHandler func(ctx context.Context, env Env, s Stream, params json.RawMessage) error

// Task : tâche de fond lancée à chaque connexion (le contexte est annulé à la déconnexion).
type Task func(ctx context.Context, env Env)

var (
	mu       sync.RWMutex
	handlers = map[string]Handler{}
	streams  = map[string]StreamHandler{}
	tasks    = map[string]Task{}
)

// Register enregistre un module.
func Register(name string, h Handler) {
	mu.Lock()
	defer mu.Unlock()
	handlers[name] = h
}

// RegisterStream enregistre un type de flux.
func RegisterStream(kind string, h StreamHandler) {
	mu.Lock()
	defer mu.Unlock()
	streams[kind] = h
}

// RegisterTask enregistre une tâche de fond.
func RegisterTask(name string, t Task) {
	mu.Lock()
	defer mu.Unlock()
	tasks[name] = t
}

// Lookup retourne le gestionnaire d'un module.
func Lookup(name string) (Handler, bool) {
	mu.RLock()
	defer mu.RUnlock()
	h, ok := handlers[name]
	return h, ok
}

// LookupStream retourne le gestionnaire d'un flux.
func LookupStream(kind string) (StreamHandler, bool) {
	mu.RLock()
	defer mu.RUnlock()
	h, ok := streams[kind]
	return h, ok
}

// Tasks retourne les tâches de fond.
func Tasks() map[string]Task {
	mu.RLock()
	defer mu.RUnlock()
	out := make(map[string]Task, len(tasks))
	for k, v := range tasks {
		out[k] = v
	}
	return out
}

// Names liste les modules enregistrés.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	var out []string
	for k := range handlers {
		out = append(out, k)
	}
	return out
}
