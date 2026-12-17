// Package deps : dépendances partagées et registre des fonctionnalités.
//
// Chaque fonctionnalité (server/internal/features/<nom>) s'enregistre depuis
// init() avec deps.Add(...) ; la liste des paquets importés est générée dans
// features/all/all.go par `go generate` (tools/genfeatures). Aucun fichier
// central n'est à éditer à la main pour ajouter une fonctionnalité.
package deps

import (
	"context"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/agentgw"
	"github.com/maxb1906/regie/server/internal/audit"
	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/pki"
)

// Deps : services transverses mis à disposition des fonctionnalités.
type Deps struct {
	Version string // version du serveur (app.Version)
	Cfg     core.Config
	DB      *pgxpool.Pool
	Log     *slog.Logger
	Secrets *core.Secrets
	Auth    *auth.Service
	Audit   *audit.Log
	CA      *pki.CA
	Hub     *agentgw.Hub
	Gateway *agentgw.Gateway
	Jobs    *jobs.Service

	svcMu    sync.RWMutex
	services map[string]any
	subs     []Subscriber
}

// Provide publie un service partagé entre fonctionnalités (ex. "notifier").
func (d *Deps) Provide(name string, svc any) {
	d.svcMu.Lock()
	defer d.svcMu.Unlock()
	if d.services == nil {
		d.services = map[string]any{}
	}
	d.services[name] = svc
}

// Service retourne un service publié (nil s'il n'existe pas).
func (d *Deps) Service(name string) any {
	d.svcMu.RLock()
	defer d.svcMu.RUnlock()
	return d.services[name]
}

// Every exécute fn périodiquement jusqu'à l'arrêt du contexte (premier passage après delay).
func (d *Deps) Every(ctx context.Context, name string, delay, interval time.Duration, fn func(context.Context)) {
	go func() {
		t := time.NewTimer(delay)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				func() {
					defer func() {
						if p := recover(); p != nil {
							d.Log.Error("panique dans une tâche de fond", "tache", name, "panic", p)
						}
					}()
					tctx, cancel := context.WithTimeout(ctx, interval+time.Minute)
					defer cancel()
					fn(tctx)
				}()
				t.Reset(interval)
			}
		}
	}()
}

// Feature : une fonctionnalité de la console.
type Feature struct {
	Name  string
	Order int // ordre d'initialisation (les fournisseurs de services d'abord)
	// Register monte les routes /api/... (derrière l'authentification) et branche
	// les gestionnaires du hub et des jobs.
	Register func(r chi.Router, d *Deps)
	// RegisterPublic monte des routes accessibles sans session (à réserver aux
	// informations non sensibles, ex. nom affiché sur l'écran de connexion).
	RegisterPublic func(r chi.Router, d *Deps)
	// RegisterAgent monte des routes sur la passerelle agents (mTLS), sous /agent/x/.
	RegisterAgent func(r chi.Router, d *Deps)
	// Start lance les tâches de fond.
	Start func(ctx context.Context, d *Deps)
}

var (
	mu       sync.Mutex
	features []Feature
)

// Add enregistre une fonctionnalité (appelé depuis init()).
func Add(f Feature) {
	mu.Lock()
	defer mu.Unlock()
	features = append(features, f)
}

// All retourne les fonctionnalités triées.
func All() []Feature {
	mu.Lock()
	defer mu.Unlock()
	out := append([]Feature{}, features...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Name < out[j].Name
	})
	return out
}
