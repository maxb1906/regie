// Package shell : terminal interactif (flux "shell") via un pseudo-terminal
// (ConPTY sous Windows, PTY Unix). Le shell tourne avec les droits du service
// de l'agent ; l'ouverture et la transcription sont auditées côté serveur.
package shell

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"runtime"

	gopty "github.com/aymanbagabas/go-pty"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.RegisterStream(proto.StreamShell, run)
}

// command choisit le shell. Seules des valeurs connues sont acceptées.
func command(want string) (string, []string) {
	if runtime.GOOS == "windows" {
		switch want {
		case "cmd":
			return os.Getenv("ComSpec"), nil
		case "pwsh":
			if platform.Has("pwsh.exe") {
				return "pwsh.exe", []string{"-NoLogo"}
			}
		}
		return platform.PowerShellPath(), []string{"-NoLogo", "-NoProfile"}
	}
	for _, s := range []string{want, os.Getenv("SHELL"), "/bin/bash", "/bin/zsh", "/bin/sh"} {
		if s == "" || (s != "bash" && s != "zsh" && s != "sh" && s[0] != '/') {
			continue
		}
		if s[0] != '/' {
			s = "/bin/" + s
		}
		if platform.FileExists(s) {
			return s, []string{"-l"}
		}
	}
	return "/bin/sh", nil
}

func run(ctx context.Context, env modules.Env, s modules.Stream, raw json.RawMessage) error {
	var p proto.ShellParams
	_ = json.Unmarshal(raw, &p)
	if p.Cols <= 0 || p.Rows <= 0 {
		p.Cols, p.Rows = 120, 32
	}
	pty, err := gopty.New()
	if err != nil {
		return err
	}
	defer pty.Close()
	if err := pty.Resize(p.Cols, p.Rows); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	name, args := command(p.Shell)
	cmd := pty.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "REGIE_SESSION=1")
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	if runtime.GOOS == "windows" {
		cmd.Dir = os.Getenv("SystemDrive") + `\`
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	// PTY -> serveur.
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 16<<10)
		for {
			n, err := pty.Read(buf)
			if n > 0 {
				if serr := s.Send(append([]byte(nil), buf[:n]...)); serr != nil {
					done <- serr
					return
				}
			}
			if err != nil {
				done <- nil
				return
			}
		}
	}()
	// Fin du processus.
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-exited:
			cancel()
			var ee interface{ ExitCode() int }
			if err != nil && !errors.As(err, &ee) {
				return err
			}
			return nil
		case err := <-done:
			if err != nil {
				return err
			}
			// Lecture terminée : on attend la fin du processus.
			select {
			case <-exited:
			case <-ctx.Done():
			}
			return nil
		case d, ok := <-s.Recv():
			if !ok {
				return nil // flux fermé par le serveur
			}
			if d.Control == "resize" {
				if d.Cols > 0 && d.Rows > 0 {
					_ = pty.Resize(d.Cols, d.Rows)
				}
				continue
			}
			if len(d.Data) > 0 {
				if _, err := pty.Write(d.Data); err != nil {
					return err
				}
			}
		}
	}
}
