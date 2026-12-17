package monitoring

import (
	"context"
	"sync"
)

// AlertEvent : ouverture ou résolution d'une alerte, diffusée aux autres
// fonctionnalités (ex. création d'incident, L19).
type AlertEvent struct {
	AlertID   string
	Rule      Rule
	MachineID string
	Hostname  string
	Message   string
	State     string // open | resolved
	ProbeID   string // 1.5 : alerte de sonde (Rule.ID = identifiant de la sonde)
}

var (
	hookMu sync.RWMutex
	hooks  []func(context.Context, AlertEvent)
)

// OnAlert enregistre un rappel appelé à chaque ouverture / résolution d'alerte.
func OnAlert(fn func(context.Context, AlertEvent)) {
	hookMu.Lock()
	defer hookMu.Unlock()
	hooks = append(hooks, fn)
}

func fireAlert(ctx context.Context, ev AlertEvent) {
	hookMu.RLock()
	list := append([]func(context.Context, AlertEvent){}, hooks...)
	hookMu.RUnlock()
	for _, fn := range list {
		func() {
			defer func() { _ = recover() }()
			fn(ctx, ev)
		}()
	}
}

// ---------- 1.5 : maintenance et dépendances ----------

// Suppression : décision prise avant d'ouvrir (ou de démasquer) une alerte.
type Suppression struct {
	Maintenance bool   // en maintenance : aucune alerte levée
	MaskedBy    string // parent en panne : alerte enregistrée « masquée », sans notification ni incident
}

var (
	supMu      sync.RWMutex
	suppressor func(ctx context.Context, machineID string) Suppression
)

// SetSuppressor installe la fonction consultée avant chaque alerte de machine
// (fournie par la fonctionnalité probes).
func SetSuppressor(fn func(ctx context.Context, machineID string) Suppression) {
	supMu.Lock()
	defer supMu.Unlock()
	suppressor = fn
}

func suppress(ctx context.Context, machineID string) Suppression {
	supMu.RLock()
	fn := suppressor
	supMu.RUnlock()
	if fn == nil || machineID == "" {
		return Suppression{}
	}
	return fn(ctx, machineID)
}
