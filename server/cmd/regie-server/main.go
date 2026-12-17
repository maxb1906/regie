// Commande regie-server : console web, API et passerelle des agents.
//
//	regie-server [-config /etc/regie/regie.yaml] serve
//	regie-server create-admin -username admin [-password-stdin]
//	regie-server reset-mfa -username admin
//	regie-server migrate
//	regie-server version
//	regie-server apply-update     (service root regie-update, déclenché depuis la console)
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/maxb1906/regie/server/internal/app"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/selfupdate"
)

func main() {
	configPath := flag.String("config", envOr("REGIE_CONFIG", "/etc/regie/regie.yaml"), "fichier de configuration YAML")
	flag.Parse()
	cmd := "serve"
	if flag.NArg() > 0 {
		cmd = flag.Arg(0)
	}
	if cmd == "version" {
		fmt.Println(app.Version)
		return
	}
	cfg, err := core.LoadConfig(*configPath)
	if err != nil {
		fatal(err)
	}
	log := newLogger(cfg)
	slog.SetDefault(log)

	if cmd == "apply-update" {
		// Exécuté en root par regie-update.service : pas de connexion à la base,
		// aucun fichier créé dans data_dir à part le statut.
		if os.Geteuid() != 0 {
			fatal(fmt.Errorf("apply-update doit être lancé en root (service regie-update)"))
		}
		exe, err := os.Executable()
		if err != nil {
			fatal(err)
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			fatal(err)
		}
		err = selfupdate.Apply(context.Background(), selfupdate.ApplyOptions{UpdatesDir: cfg.Path("updates"), Current: app.Version, BinPath: exe})
		if err != nil {
			log.Error("mise à jour refusée ou échouée", "err", err)
			os.Exit(1)
		}
		log.Info("mise à jour appliquée")
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg, log)
	if err != nil {
		fatal(err)
	}
	defer a.Close()

	switch cmd {
	case "serve":
		a.Start(ctx)
		log.Info("Régie démarré", "version", app.Version)
		if err := a.Serve(ctx); err != nil {
			fatal(err)
		}
	case "migrate":
		fmt.Println("Migrations appliquées.")
	case "create-admin":
		fs := flag.NewFlagSet("create-admin", flag.ExitOnError)
		user := fs.String("username", "admin", "identifiant")
		pwStdin := fs.Bool("password-stdin", false, "lire le mot de passe sur l'entrée standard")
		_ = fs.Parse(flag.Args()[1:])
		pw := ""
		if *pwStdin {
			sc := bufio.NewScanner(os.Stdin)
			if sc.Scan() {
				pw = strings.TrimSpace(sc.Text())
			}
		} else {
			pw = core.RandomPassword(20)
		}
		if _, err := a.Deps.Auth.CreateLocalUser(ctx, *user, "Administrateur", "", pw, "admin", true, nil); err != nil {
			fatal(err)
		}
		_ = a.Deps.Audit.Record(core.WithActor(ctx, core.Actor{Username: "cli"}), "user.create", *user, "", map[string]any{"role": "admin", "via": "cli"})
		if *pwStdin {
			fmt.Printf("Compte administrateur « %s » créé.\n", *user)
		} else {
			fmt.Printf("Compte administrateur « %s » créé.\nMot de passe initial (à changer, affiché une seule fois) : %s\n", *user, pw)
		}
	case "reset-mfa":
		fs := flag.NewFlagSet("reset-mfa", flag.ExitOnError)
		user := fs.String("username", "", "identifiant")
		_ = fs.Parse(flag.Args()[1:])
		tag, err := a.Deps.DB.Exec(ctx, `UPDATE users SET totp_enabled=false, totp_secret=NULL, recovery_codes='{}', failed_logins=0, locked_until=NULL WHERE lower(username)=lower($1)`, *user)
		if err != nil {
			fatal(err)
		}
		if tag.RowsAffected() == 0 {
			fatal(fmt.Errorf("utilisateur %q introuvable", *user))
		}
		_ = a.Deps.Audit.Record(core.WithActor(ctx, core.Actor{Username: "cli"}), "user.mfa_reset", *user, "", map[string]any{"via": "cli"})
		fmt.Println("Double authentification réinitialisée et compte déverrouillé.")
	default:
		fatal(fmt.Errorf("commande inconnue : %s", cmd))
	}
}

func newLogger(cfg core.Config) *slog.Logger {
	lvl := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	}
	if cfg.Dev {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "erreur :", err)
	os.Exit(1)
}
