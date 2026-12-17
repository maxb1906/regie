package deps

import (
	"context"
	"time"
)

// Bus d'événements interne (1.5) : une fonctionnalité publie un événement
// (« ticket.created », « ci.updated »…), les autres s'y abonnent sans dépendre
// d'elle (webhooks, par exemple). La livraison est asynchrone : Publish ne
// bloque jamais l'appelant et une panique d'abonné est journalisée.

// Subscriber reçoit les événements publiés.
type Subscriber func(ctx context.Context, event string, payload any)

// Subscribe abonne fn à tous les événements.
func (d *Deps) Subscribe(fn Subscriber) {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	d.subs = append(d.subs, fn)
}

// Publish diffuse un événement à tous les abonnés, chacun dans sa goroutine,
// avec un contexte détaché de la requête (limité à 2 minutes).
func (d *Deps) Publish(ctx context.Context, event string, payload any) {
	d.svcMu.RLock()
	subs := append([]Subscriber(nil), d.subs...)
	d.svcMu.RUnlock()
	for _, fn := range subs {
		go func(fn Subscriber) {
			defer func() {
				if p := recover(); p != nil && d.Log != nil {
					d.Log.Error("panique dans un abonné aux événements", "evenement", event, "panic", p)
				}
			}()
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			fn(c, event, payload)
		}(fn)
	}
}
