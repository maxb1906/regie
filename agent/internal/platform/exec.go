// Package platform : exécution de commandes et utilitaires dépendant de l'OS.
// Le code spécifique est isolé dans les fichiers *_windows.go / *_unix.go.
package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// CmdResult : résultat d'une commande.
type CmdResult struct {
	ExitCode int
	Output   string
}

// Run exécute une commande et retourne la sortie combinée (stdout + stderr).
func Run(ctx context.Context, name string, args ...string) (CmdResult, error) {
	return RunWith(ctx, RunOptions{}, name, args...)
}

// RunOptions : options d'exécution.
type RunOptions struct {
	Env      []string
	Dir      string
	Stdin    io.Reader
	OnOutput func(string) // sortie en direct
	MaxBytes int          // limite de sortie conservée (défaut 4 Mio)
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
	cb  func(string)
	cut bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cb != nil {
		l.cb(string(p))
	}
	if l.buf.Len()+len(p) > l.max {
		if !l.cut {
			rest := l.max - l.buf.Len()
			if rest > 0 {
				l.buf.Write(p[:rest])
			}
			l.buf.WriteString("\n… [sortie tronquée]\n")
			l.cut = true
		}
		return len(p), nil
	}
	return l.buf.Write(p)
}

// RunWith exécute une commande avec options.
func RunWith(ctx context.Context, o RunOptions, name string, args ...string) (CmdResult, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	return runCmd(ctx, o, cmd)
}

// runCmd exécute une commande préparée (sortie combinée limitée).
func runCmd(ctx context.Context, o RunOptions, cmd *exec.Cmd) (CmdResult, error) {
	cmd.Env = append(os.Environ(), o.Env...)
	cmd.Dir = o.Dir
	cmd.Stdin = o.Stdin
	if o.MaxBytes <= 0 {
		o.MaxBytes = 4 << 20
	}
	out := &limitedBuffer{max: o.MaxBytes, cb: o.OnOutput}
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	res := CmdResult{Output: out.buf.String()}
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			res.ExitCode = ee.ExitCode()
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			return res, nil
		}
		res.ExitCode = -1
		return res, err
	}
	return res, nil
}

// PowerShell exécute un script PowerShell (Windows) en mode non interactif,
// sortie forcée en UTF-8.
func PowerShell(ctx context.Context, script string) (CmdResult, error) {
	return PowerShellWith(ctx, RunOptions{}, script)
}

// PowerShellWith : PowerShell avec options (le script est passé par fichier
// temporaire pour éviter les limites de ligne de commande).
func PowerShellWith(ctx context.Context, o RunOptions, script string) (CmdResult, error) {
	f, err := os.CreateTemp("", "regie-*.ps1")
	if err != nil {
		return CmdResult{ExitCode: -1}, err
	}
	defer os.Remove(f.Name())
	// BOM UTF-8 : Windows PowerShell 5.1 lit sinon le script en ANSI.
	prelude := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8\n$OutputEncoding = [System.Text.Encoding]::UTF8\n$ProgressPreference = 'SilentlyContinue'\n"
	if _, err := f.WriteString("\xEF\xBB\xBF" + prelude + script); err != nil {
		f.Close()
		return CmdResult{ExitCode: -1}, err
	}
	f.Close()
	return RunWith(ctx, o, PowerShellPath(), "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f.Name())
}

// PowerShellPath retourne powershell.exe (5.1, toujours présent).
func PowerShellPath() string {
	if p := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"); fileExists(p) {
		return p
	}
	return "powershell.exe"
}

// Shell exécute un script avec l'interpréteur Unix donné (sh, bash, zsh).
func Shell(ctx context.Context, interpreter, script string) (CmdResult, error) {
	return ShellWith(ctx, RunOptions{}, interpreter, script)
}

// ShellWith : Shell avec options.
func ShellWith(ctx context.Context, o RunOptions, interpreter, script string) (CmdResult, error) {
	f, err := os.CreateTemp("", "regie-*.sh")
	if err != nil {
		return CmdResult{ExitCode: -1}, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(script); err != nil {
		f.Close()
		return CmdResult{ExitCode: -1}, err
	}
	f.Close()
	_ = os.Chmod(f.Name(), 0o700)
	if interpreter == "" {
		interpreter = "sh"
	}
	path, err := exec.LookPath(interpreter)
	if err != nil {
		return CmdResult{ExitCode: -1}, fmt.Errorf("interpréteur %s introuvable", interpreter)
	}
	return RunWith(ctx, o, path, f.Name())
}

// Script exécute un script selon le langage déclaré.
func Script(ctx context.Context, o RunOptions, language, script string) (CmdResult, error) {
	switch strings.ToLower(language) {
	case "powershell", "ps1", "pwsh":
		if runtime.GOOS != "windows" {
			if _, err := exec.LookPath("pwsh"); err != nil {
				return CmdResult{ExitCode: -1}, errors.New("PowerShell non disponible sur cette machine")
			}
			return pwshUnix(ctx, o, script)
		}
		return PowerShellWith(ctx, o, script)
	case "cmd", "batch":
		if runtime.GOOS != "windows" {
			return CmdResult{ExitCode: -1}, errors.New("cmd n'est disponible que sous Windows")
		}
		f, err := os.CreateTemp("", "regie-*.cmd")
		if err != nil {
			return CmdResult{ExitCode: -1}, err
		}
		defer os.Remove(f.Name())
		_, _ = f.WriteString("@echo off\r\n" + strings.ReplaceAll(script, "\n", "\r\n"))
		f.Close()
		return RunWith(ctx, o, "cmd.exe", "/c", f.Name())
	case "bash", "zsh", "sh":
		if runtime.GOOS == "windows" {
			return CmdResult{ExitCode: -1}, fmt.Errorf("%s n'est pas disponible sous Windows", language)
		}
		return ShellWith(ctx, o, strings.ToLower(language), script)
	default:
		return CmdResult{ExitCode: -1}, fmt.Errorf("langage non pris en charge : %s", language)
	}
}

func pwshUnix(ctx context.Context, o RunOptions, script string) (CmdResult, error) {
	f, err := os.CreateTemp("", "regie-*.ps1")
	if err != nil {
		return CmdResult{ExitCode: -1}, err
	}
	defer os.Remove(f.Name())
	_, _ = f.WriteString(script)
	f.Close()
	return RunWith(ctx, o, "pwsh", "-NoProfile", "-NonInteractive", "-File", f.Name())
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// FileExists indique si le chemin existe.
func FileExists(p string) bool { return fileExists(p) }

// Has indique si une commande est disponible dans le PATH.
func Has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// PSQuote met une chaîne entre apostrophes PowerShell (échappement des ').
func PSQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ShQuote met une chaîne entre apostrophes POSIX.
func ShQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
