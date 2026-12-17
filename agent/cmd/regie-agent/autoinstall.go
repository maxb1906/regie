package main

import (
	"fmt"
	"io"
	"os"

	"github.com/maxb1906/regie/agent/internal/core"
	"github.com/maxb1906/regie/proto"
)

// embeddedConfig lit la configuration ajoutée par la console à la fin du binaire
// (nil si le binaire n'en contient pas).
func embeddedConfig(exe string) (*proto.InstallerConfig, error) {
	f, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	cfg, _, err := proto.ReadInstaller(f, st.Size())
	return cfg, err
}

// autoInstall : lancement sans argument (double-clic). Un binaire téléchargé
// depuis la console contient l'adresse du serveur et un jeton : il s'installe
// seul, après élévation des droits si besoin.
func autoInstall() int {
	defer pauseIfOwnConsole()
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		return 1
	}
	cfg, err := embeddedConfig(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		fmt.Fprintln(os.Stderr, "Téléchargez à nouveau l'installeur depuis la console (Installer l'agent).")
		return 1
	}
	if cfg == nil {
		usage()
		fmt.Fprintln(os.Stderr, "\nCe binaire ne contient pas de configuration. Téléchargez l'installeur depuis la console\n(page Installer l'agent) : il s'installe d'un double-clic.")
		return 2
	}
	relaunched, err := ensureAdmin(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		return 1
	}
	if relaunched {
		// La copie élevée prend le relais dans sa propre fenêtre.
		skipPause = true
		return 0
	}
	fmt.Printf("Installation de l'agent Régie %s (serveur %s)\n", core.Version, cfg.Server)
	if err := install(core.Paths{Dir: core.DefaultDir()}, cfg.Server, cfg.Token, cfg.CAFingerprint); err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		return 1
	}
	return 0
}

var skipPause bool

// copyBinary copie l'exécutable vers dst sans la configuration embarquée :
// le jeton d'enrôlement ne reste pas dans le binaire installé.
func copyBinary(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	n := st.Size()
	if _, bin, err := proto.ReadInstaller(in, st.Size()); err == nil {
		n = bin
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.NewSectionReader(in, 0, n)); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return replaceFile(tmp, dst)
}
