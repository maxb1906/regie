// Package core regroupe la configuration, la base de données, le chiffrement
// des secrets et les utilitaires HTTP partagés par tous les lots.
package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config est lue depuis un fichier YAML (défaut /etc/regie/regie.yaml),
// chaque clé pouvant être surchargée par une variable REGIE_<CLE>.
type Config struct {
	Listen               string   `yaml:"listen"`          // console web (HTTP derrière le reverse proxy, ou HTTPS si console_tls)
	AgentListen          string   `yaml:"agent_listen"`    // passerelle agents (HTTPS + mTLS)
	PublicURL            string   `yaml:"public_url"`      // URL de la console
	AgentURL             string   `yaml:"agent_url"`       // URL de la passerelle vue par les agents
	AgentTLSHosts        []string `yaml:"agent_tls_hosts"` // noms/IP du certificat serveur de la passerelle
	DatabaseURL          string   `yaml:"database_url"`
	DataDir              string   `yaml:"data_dir"`
	MasterKeyFile        string   `yaml:"master_key_file"`
	ConsoleTLSCert       string   `yaml:"console_tls_cert"`
	ConsoleTLSKey        string   `yaml:"console_tls_key"`
	TrustProxy           bool     `yaml:"trust_proxy"` // lire X-Forwarded-For
	SessionHours         int      `yaml:"session_hours"`
	MetricsRetentionDays int      `yaml:"metrics_retention_days"`
	EventsRetentionDays  int      `yaml:"events_retention_days"`
	JobsRetentionDays    int      `yaml:"jobs_retention_days"`
	RustDeskKeyFile      string   `yaml:"rustdesk_key_file"` // clé publique hbbs (id_ed25519.pub)
	RustDeskHost         string   `yaml:"rustdesk_host"`     // hôte hbbs/hbbr vu par les agents
	UpdateAPIURL         string   `yaml:"update_api_url"`    // API GitHub des versions publiées (défaut https://api.github.com ; autre valeur pour les essais)
	Dev                  bool     `yaml:"dev"`
	LogLevel             string   `yaml:"log_level"`
}

// Defaults retourne une configuration de développement raisonnable.
func Defaults() Config {
	return Config{
		Listen:               "127.0.0.1:8080",
		AgentListen:          "0.0.0.0:8443",
		PublicURL:            "http://localhost:8080",
		AgentURL:             "https://localhost:8443",
		AgentTLSHosts:        []string{"localhost", "127.0.0.1"},
		DatabaseURL:          "postgres://regie:regie@localhost:5432/regie?sslmode=disable",
		DataDir:              "./data",
		SessionHours:         12,
		MetricsRetentionDays: 30,
		EventsRetentionDays:  30,
		JobsRetentionDays:    180,
		LogLevel:             "info",
	}
}

// LoadConfig lit le fichier (s'il existe) puis applique les variables d'environnement.
func LoadConfig(path string) (Config, error) {
	cfg := Defaults()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return cfg, fmt.Errorf("lecture de %s : %w", path, err)
		}
		// Fichier absent : accepté seulement si la configuration vient de
		// l'environnement (conteneur), sinon on refuse de démarrer sur les
		// valeurs par défaut (mauvaise base, clé maître neuve…).
		if os.IsNotExist(err) && os.Getenv("REGIE_DATABASE_URL") == "" {
			return cfg, fmt.Errorf("fichier de configuration %s introuvable (option -config ou variable REGIE_CONFIG)", path)
		}
		if err == nil {
			if err := yaml.Unmarshal(b, &cfg); err != nil {
				return cfg, fmt.Errorf("YAML invalide dans %s : %w", path, err)
			}
		}
	}
	env := func(k string, dst *string) {
		if v := os.Getenv("REGIE_" + k); v != "" {
			*dst = v
		}
	}
	env("LISTEN", &cfg.Listen)
	env("AGENT_LISTEN", &cfg.AgentListen)
	env("PUBLIC_URL", &cfg.PublicURL)
	env("AGENT_URL", &cfg.AgentURL)
	env("DATABASE_URL", &cfg.DatabaseURL)
	env("DATA_DIR", &cfg.DataDir)
	env("MASTER_KEY_FILE", &cfg.MasterKeyFile)
	env("RUSTDESK_HOST", &cfg.RustDeskHost)
	env("RUSTDESK_KEY_FILE", &cfg.RustDeskKeyFile)
	env("LOG_LEVEL", &cfg.LogLevel)
	if v := os.Getenv("REGIE_AGENT_TLS_HOSTS"); v != "" {
		cfg.AgentTLSHosts = strings.Split(v, ",")
	}
	if os.Getenv("REGIE_DEV") == "1" {
		cfg.Dev = true
	}
	if cfg.MasterKeyFile == "" {
		cfg.MasterKeyFile = filepath.Join(cfg.DataDir, "master.key")
	}
	if cfg.SessionHours <= 0 {
		cfg.SessionHours = 12
	}
	return cfg, os.MkdirAll(cfg.DataDir, 0o750)
}

// Path retourne un chemin dans le répertoire de données.
func (c Config) Path(elem ...string) string {
	return filepath.Join(append([]string{c.DataDir}, elem...)...)
}
