// Commande regie-agent : agent Régie (service Windows, systemd, launchd).
//
//	regie-agent install --server https://regie:8443 --token rg_… --ca-fingerprint …
//	regie-agent uninstall [--purge]
//	regie-agent run [--dir …]          (utilisé par le service ; au premier plan en console)
//	regie-agent enroll --server … --token … [--dir …]
//	regie-agent status | version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/kardianos/service"

	"github.com/maxb1906/regie/agent/internal/core"
	_ "github.com/maxb1906/regie/agent/internal/modules/all"
)

const serviceName = "regie-agent"

type program struct {
	paths  core.Paths
	cancel context.CancelFunc
	done   chan struct{}
	log    *slog.Logger
}

func (p *program) Start(s service.Service) error {
	cfg, err := core.LoadConfig(p.paths)
	if err != nil {
		return fmt.Errorf("agent non enrôlé (%s) : %w", p.paths.Config(), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		_ = core.NewAgent(p.paths, cfg, p.log).Run(ctx)
	}()
	return nil
}

func (p *program) Stop(s service.Service) error {
	if p.cancel != nil {
		p.cancel()
		<-p.done
	}
	return nil
}

func serviceConfig(dir string) *service.Config {
	return &service.Config{
		Name:        serviceName,
		DisplayName: "Régie - agent de gestion",
		Description: "Agent de gestion de parc Régie (inventaire, scripts, déploiement, supervision).",
		Executable:  core.InstallPath(),
		Arguments:   []string{"run", "--dir", dir},
		Option: service.KeyValue{
			"OnFailure":              "restart",
			"OnFailureDelayDuration": "10s",
			"OnFailureResetPeriod":   60,
			"Restart":                "always",
			"RestartSec":             "10",
			"KeepAlive":              true,
			"RunAtLoad":              true,
			"StartType":              "automatic",
			"DelayedAutoStart":       false,
		},
	}
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	dir := fs.String("dir", core.DefaultDir(), "répertoire de données de l'agent")
	server := fs.String("server", "", "URL de la passerelle (https://hôte:8443)")
	token := fs.String("token", "", "jeton d'enrôlement")
	fp := fs.String("ca-fingerprint", "", "empreinte SHA-256 de l'AC du serveur")
	purge := fs.Bool("purge", false, "supprimer aussi les données (uninstall)")
	_ = fs.Parse(os.Args[2:])
	paths := core.Paths{Dir: *dir}

	switch cmd {
	case "version":
		fmt.Println(core.Version)
	case "enroll":
		requireFlags(*server, *token)
		cfg, err := core.Enroll(context.Background(), paths, *server, *token, *fp)
		check(err)
		fmt.Printf("Agent enrôlé : machine %s\n", cfg.MachineID)
	case "install":
		requireFlags(*server, *token)
		check(install(paths, *server, *token, *fp))
	case "uninstall":
		svc, err := service.New(&program{}, serviceConfig(*dir))
		check(err)
		_ = svc.Stop()
		if err := svc.Uninstall(); err != nil {
			fmt.Fprintln(os.Stderr, "désinstallation du service :", err)
		}
		if *purge {
			_ = os.RemoveAll(*dir)
		}
		fmt.Println("Agent désinstallé.")
	case "status":
		svc, err := service.New(&program{}, serviceConfig(*dir))
		check(err)
		st, err := svc.Status()
		cfg, cerr := core.LoadConfig(paths)
		fmt.Printf("Version : %s\nService : %s\n", core.Version, statusLabel(st, err))
		if cerr == nil {
			fmt.Printf("Serveur : %s\nMachine : %s\n", cfg.ServerURL, cfg.MachineID)
		} else {
			fmt.Println("Non enrôlé.")
		}
	case "run":
		logw := io.Writer(os.Stderr)
		if lf, err := core.OpenRotating(paths.Logs(), "agent.log"); err == nil {
			if service.Interactive() {
				logw = io.MultiWriter(os.Stderr, lf)
			} else {
				logw = lf
			}
		}
		log := slog.New(slog.NewTextHandler(logw, &slog.HandlerOptions{Level: slog.LevelInfo}))
		slog.SetDefault(log)
		prg := &program{paths: paths, log: log}
		if service.Interactive() {
			check(prg.Start(nil))
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
			<-sig
			_ = prg.Stop(nil)
			return
		}
		svc, err := service.New(prg, serviceConfig(*dir))
		check(err)
		check(svc.Run())
	default:
		usage()
		os.Exit(2)
	}
}

func install(paths core.Paths, server, token, fp string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target := core.InstallPath()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	svc, err := service.New(&program{}, serviceConfig(paths.Dir))
	if err != nil {
		return err
	}
	// Réinstallation : arrêt du service existant avant de remplacer le binaire.
	_ = svc.Stop()
	if abs, _ := filepath.Abs(exe); !samePath(abs, target) {
		if err := copyFile(exe, target); err != nil {
			return fmt.Errorf("copie du binaire vers %s : %w", target, err)
		}
	}
	fmt.Println("Enrôlement auprès de", server, "…")
	cfg, err := core.Enroll(context.Background(), paths, server, token, fp)
	if err != nil {
		return err
	}
	fmt.Println("Machine enregistrée :", cfg.MachineID)
	if err := svc.Install(); err != nil && !errors.Is(err, os.ErrExist) {
		fmt.Fprintln(os.Stderr, "installation du service :", err, "(déjà installé ?)")
	}
	if err := svc.Start(); err != nil {
		return fmt.Errorf("démarrage du service : %w", err)
	}
	fmt.Println("Agent Régie installé et démarré.")
	return nil
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return filepath.Clean(stringsToLower(a)) == filepath.Clean(stringsToLower(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func stringsToLower(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'A' && r <= 'Z' {
			b[i] = r + 32
		}
	}
	return string(b)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		_ = os.Remove(dst + ".old")
		_ = os.Rename(dst, dst+".old")
	}
	return os.Rename(tmp, dst)
}

func statusLabel(st service.Status, err error) string {
	if err != nil {
		return "non installé (" + err.Error() + ")"
	}
	switch st {
	case service.StatusRunning:
		return "en cours d'exécution"
	case service.StatusStopped:
		return "arrêté"
	default:
		return "inconnu"
	}
}

func requireFlags(server, token string) {
	if server == "" || token == "" {
		fmt.Fprintln(os.Stderr, "--server et --token sont obligatoires")
		os.Exit(2)
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Usage : regie-agent <commande> [options]
  install    --server URL --token JETON [--ca-fingerprint EMPREINTE]   installe le service et enrôle
  uninstall  [--purge]                                               supprime le service
  enroll     --server URL --token JETON [--dir DOSSIER]              enrôle sans installer
  run        [--dir DOSSIER]                                         exécute l'agent
  status | version`)
}
