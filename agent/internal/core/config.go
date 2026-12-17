// Package core : cœur de l'agent (configuration, enrôlement, connexion mTLS,
// exécution des jobs, mise à jour automatique, service système).
package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Version est injectée au build.
var Version = "dev"

// Config : configuration persistante de l'agent (config.json dans le répertoire de données).
type Config struct {
	ServerURL       string `json:"server_url"`
	MachineID       string `json:"machine_id"`
	UpdatePublicKey string `json:"update_public_key"`
}

// DefaultDir : répertoire de données par OS.
func DefaultDir() string {
	switch runtime.GOOS {
	case "windows":
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "Regie", "Agent")
	case "darwin":
		return "/Library/Application Support/Regie/Agent"
	default:
		return "/var/lib/regie-agent"
	}
}

// InstallPath : emplacement du binaire installé.
func InstallPath() string {
	switch runtime.GOOS {
	case "windows":
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		return filepath.Join(pf, "Regie", "regie-agent.exe")
	default:
		return "/usr/local/bin/regie-agent"
	}
}

// Paths : fichiers de l'agent.
type Paths struct{ Dir string }

func (p Paths) Config() string { return filepath.Join(p.Dir, "config.json") }
func (p Paths) Key() string    { return filepath.Join(p.Dir, "agent.key") }
func (p Paths) Cert() string   { return filepath.Join(p.Dir, "agent.crt") }
func (p Paths) CA() string     { return filepath.Join(p.Dir, "ca.crt") }
func (p Paths) Logs() string   { return filepath.Join(p.Dir, "logs") }
func (p Paths) Cache() string  { return filepath.Join(p.Dir, "cache") }
func (p Paths) State() string  { return filepath.Join(p.Dir, "state") }

// LoadConfig lit config.json.
func LoadConfig(p Paths) (Config, error) {
	var c Config
	b, err := os.ReadFile(p.Config())
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// SaveConfig écrit config.json (0600).
func SaveConfig(p Paths, c Config) error {
	if err := os.MkdirAll(p.Dir, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return writeFileAtomic(p.Config(), b, 0o600)
}

func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
