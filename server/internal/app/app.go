// Package app assemble le serveur : base, migrations, PKI, passerelle, jobs,
// authentification, fonctionnalités et SPA. Utilisé par main et par les tests
// d'intégration.
package app

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/maxb1906/regie/server/internal/agentgw"
	"github.com/maxb1906/regie/server/internal/audit"
	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/pki"
	"github.com/maxb1906/regie/server/internal/webui"
	"github.com/maxb1906/regie/server/migrations"

	_ "github.com/maxb1906/regie/server/internal/features/all" // enregistre les fonctionnalités
)

// Version est injectée au build (-ldflags "-X .../app.Version=…").
var Version = "dev"

// App : instance assemblée.
type App struct {
	Deps     *deps.Deps
	Console  http.Handler
	Agents   http.Handler
	AgentTLS *tls.Config
}

// New initialise l'instance (connexion, migrations, services).
func New(ctx context.Context, cfg core.Config, log *slog.Logger) (*App, error) {
	secrets, err := core.LoadOrCreateMasterKey(cfg.MasterKeyFile)
	if err != nil {
		return nil, err
	}
	db, err := core.OpenDB(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if err := core.Migrate(ctx, db, migrations.Files, log); err != nil {
		return nil, err
	}
	aud := audit.New(db)
	ca, err := pki.Load(ctx, db, secrets)
	if err != nil {
		return nil, err
	}
	hub := agentgw.NewHub(db, log)
	gw := agentgw.NewGateway(hub, ca, db, aud, cfg, log)
	js := jobs.New(db, hub, aud, secrets, log)
	au := auth.New(db, secrets, aud, cfg)
	if v := gw.AgentVersion(); v != "" {
		hub.Ack.LatestAgentVersion = v
	}

	d := &deps.Deps{Version: Version, Cfg: cfg, DB: db, Log: log, Secrets: secrets, Auth: au, Audit: aud, CA: ca, Hub: hub, Gateway: gw, Jobs: js}

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)
	r.Use(middleware.Compress(5, "application/json", "text/html", "text/css", "application/javascript"))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	r.Get("/api/version", func(w http.ResponseWriter, _ *http.Request) {
		core.OK(w, map[string]any{"version": Version, "agent_version": gw.AgentVersion()})
	})
	au.PublicRoutes(r)
	for _, f := range deps.All() {
		if f.RegisterPublic != nil {
			f.RegisterPublic(r, d)
		}
	}
	r.Group(func(r chi.Router) {
		r.Use(au.Middleware)
		au.ProtectedRoutes(r)
		gw.APIRoutes(r)
		js.Routes(r)
		for _, f := range deps.All() {
			if f.Register != nil {
				f.Register(r, d)
			}
		}
	})
	r.Handle("/api/*", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		core.Fail(w, r, core.ErrNotFound("Route d'API inconnue"))
	}))
	// Téléchargements publics (scripts d'installation) aussi sur la console.
	r.Get("/download/*", gw.Router().ServeHTTP)
	r.Handle("/*", webui.Handler())

	for _, f := range deps.All() {
		if f.RegisterAgent != nil {
			f.RegisterAgent(gw.AgentRoutes, d)
		}
	}
	tlsCfg, err := gw.TLSConfig()
	if err != nil {
		return nil, err
	}
	return &App{Deps: d, Console: r, Agents: gw.Router(), AgentTLS: tlsCfg}, nil
}

// Start lance les tâches de fond (jobs, purge, fonctionnalités).
func (a *App) Start(ctx context.Context) {
	d := a.Deps
	// Au démarrage du service, aucune connexion agent n'est encore ouverte.
	_, _ = d.DB.Exec(ctx, `UPDATE machines SET online=false WHERE online`)
	d.Every(ctx, "jobs.maintain", 10*time.Second, 30*time.Second, d.Jobs.Maintain)
	d.Every(ctx, "sessions.cleanup", time.Minute, time.Hour, d.Auth.CleanupSessions)
	d.Every(ctx, "pki.revoked", time.Minute, 5*time.Minute, func(ctx context.Context) { _ = d.CA.ReloadRevoked(ctx) })
	d.Every(ctx, "jobs.retention", 5*time.Minute, 24*time.Hour, func(ctx context.Context) {
		_, _ = d.DB.Exec(ctx, `DELETE FROM jobs WHERE finished_at < now() - make_interval(days => $1)`, d.Cfg.JobsRetentionDays)
	})
	for _, f := range deps.All() {
		if f.Start != nil {
			f.Start(ctx, d)
		}
	}
}

// Close libère les ressources.
func (a *App) Close() { a.Deps.DB.Close() }

// Serve démarre les deux écouteurs et bloque jusqu'à l'arrêt du contexte.
func (a *App) Serve(ctx context.Context) error {
	cfg := a.Deps.Cfg
	console := &http.Server{Addr: cfg.Listen, Handler: a.Console, ReadHeaderTimeout: 10 * time.Second}
	agents := &http.Server{Addr: cfg.AgentListen, Handler: a.Agents, TLSConfig: a.AgentTLS, ReadHeaderTimeout: 10 * time.Second,
		ErrorLog: slog.NewLogLogger(a.Deps.Log.Handler(), slog.LevelDebug)}
	errc := make(chan error, 2)
	go func() {
		a.Deps.Log.Info("console web", "adresse", cfg.Listen, "url", cfg.PublicURL)
		var err error
		if cfg.ConsoleTLSCert != "" {
			err = console.ListenAndServeTLS(cfg.ConsoleTLSCert, cfg.ConsoleTLSKey)
		} else {
			err = console.ListenAndServe()
		}
		if !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	go func() {
		ln, err := net.Listen("tcp", cfg.AgentListen)
		if err != nil {
			errc <- err
			return
		}
		a.Deps.Log.Info("passerelle agents (mTLS)", "adresse", cfg.AgentListen, "url", cfg.AgentURL)
		if err := agents.Serve(tls.NewListener(ln, a.AgentTLS)); !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case <-ctx.Done():
	case err := <-errc:
		return err
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = console.Shutdown(sctx)
	_ = agents.Shutdown(sctx)
	return nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; frame-ancestors 'none'")
		}
		next.ServeHTTP(w, r)
	})
}
