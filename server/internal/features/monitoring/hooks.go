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
