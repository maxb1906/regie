// Package live (1.5.1) : flux d'événements de la console (Server-Sent Events).
//
// La console s'abonne à /api/live et recharge ses compteurs et ses listes dès
// qu'un ticket, un CI ou une alerte change, y compris quand le changement vient
// d'un autre utilisateur, du portail ou d'une règle d'alerte. Le flux ne
// transporte que le domaine touché (« tickets », « cmdb »…), jamais de données :
// la console relit ensuite ce que ses droits lui permettent de lire.
package live

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "live", Order: 95, Register: register})
}

// Domaine d'un événement et permission nécessaire pour en être prévenu.
var domains = map[string]string{
	"ticket": "tickets.read",
	"ci":     "cmdb.read",
	"alert":  "alerts.read",
}

// Topic : domaine annoncé à la console pour un événement interne (« ticket.created » → « tickets »).
func Topic(event string) (topic, perm string, ok bool) {
	prefix, _, _ := strings.Cut(event, ".")
	perm, ok = domains[prefix]
	if !ok {
		return "", "", false
	}
	switch prefix {
	case "ticket":
		return "tickets", perm, true
	case "ci":
		return "cmdb", perm, true
	default:
		return "alerts", perm, true
	}
}

type client struct {
	p  *rbac.Principal
	ch chan string
}

type hub struct {
	mu      sync.Mutex
	clients map[*client]struct{}
}

func (h *hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

// broadcast prévient les consoles autorisées ; une console lente perd l'événement
// (elle relira tout au suivant ou à son rafraîchissement périodique).
func (h *hub) broadcast(topic, perm string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if !c.p.Can(perm) {
			continue
		}
		select {
		case c.ch <- topic:
		default:
		}
	}
}

func register(r chi.Router, d *deps.Deps) {
	h := &hub{clients: map[*client]struct{}{}}
	d.Subscribe(func(_ context.Context, event string, _ any) {
		if topic, perm, ok := Topic(event); ok {
			h.broadcast(topic, perm)
		}
	})
	r.Get("/api/live", h.stream)
}

const heartbeat = 25 * time.Second

func (h *hub) stream(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	if p == nil {
		core.Fail(w, r, core.ErrUnauthorized("Authentification requise"))
		return
	}
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, "retry: 5000\n\n")
	if rc.Flush() != nil {
		return
	}
	c := &client{p: p, ch: make(chan string, 32)}
	h.add(c)
	defer h.remove(c)
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case topic := <-c.ch:
			if _, err := fmt.Fprintf(w, "event: change\ndata: %s\n\n", topic); err != nil {
				return
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
				return
			}
		}
		if rc.Flush() != nil {
			return
		}
	}
}
