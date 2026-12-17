package proto

import "encoding/json"

// Module "config" : configuration à distance et politiques d'état désiré.
// Chaque type de réglage est un « provider » avec Get / Test / Set côté agent.
const (
	ModuleConfig = "config"
	ConfigGet    = "get"
	ConfigTest   = "test"
	ConfigSet    = "set"
	ConfigApply  = "apply_policies" // réconciliation immédiate

	ReportPolicyCompliance = "policy_compliance"
)

// Providers disponibles.
const (
	ProviderRegistry      = "registry"
	ProviderService       = "service"
	ProviderPrinter       = "printer"
	ProviderLocalUser     = "local_user"
	ProviderLocalGroup    = "local_group"
	ProviderAdminPassword = "admin_password"
	ProviderFile          = "file"
	ProviderScheduledTask = "scheduled_task"
	ProviderFirewall      = "firewall"
)

// ConfigItem : un réglage voulu.
type ConfigItem struct {
	ID       string          `json:"id,omitempty"`
	Provider string          `json:"provider"`
	Params   json.RawMessage `json:"params"`
}

// ConfigRequest : action ponctuelle (un ou plusieurs items).
type ConfigRequest struct {
	Items []ConfigItem `json:"items"`
}

// ConfigItemResult : résultat d'un item.
type ConfigItemResult struct {
	ID        string          `json:"id,omitempty"`
	Provider  string          `json:"provider"`
	Compliant bool            `json:"compliant"`
	Changed   bool            `json:"changed"`
	Current   json.RawMessage `json:"current,omitempty"`
	Error     string          `json:"error,omitempty"`
}

// PolicyBundle : politiques assignées à la machine, poussées par le serveur
// (via un job config/apply_policies) et réappliquées périodiquement par l'agent.
type PolicyBundle struct {
	Revision string         `json:"revision"`
	Policies []PolicyAssign `json:"policies"`
}

type PolicyAssign struct {
	PolicyID string       `json:"policy_id"`
	Name     string       `json:"name"`
	Enforce  bool         `json:"enforce"` // false = audit seulement (Test sans Set)
	Items    []ConfigItem `json:"items"`
}

// PolicyCompliance : rapport de conformité envoyé après réconciliation.
type PolicyCompliance struct {
	Revision string                   `json:"revision"`
	Results  []PolicyComplianceResult `json:"results"`
}

type PolicyComplianceResult struct {
	PolicyID string             `json:"policy_id"`
	Items    []ConfigItemResult `json:"items"`
}

// Paramètres des providers (documentés pour le front et l'agent).

// RegistryParams (Windows). Type : String, ExpandString, DWord, QWord, MultiString.
type RegistryParams struct {
	Path   string `json:"path"` // HKLM\SOFTWARE\...
	Name   string `json:"name"`
	Type   string `json:"type"`
	Value  string `json:"value"`
	Ensure string `json:"ensure"` // present | absent
}

// ServiceParams : état et démarrage d'un service.
type ServiceParams struct {
	Name    string `json:"name"`
	State   string `json:"state,omitempty"`   // running | stopped
	Startup string `json:"startup,omitempty"` // auto | manual | disabled
}

// PrinterParams : file d'impression réseau (TCP/IP).
type PrinterParams struct {
	Name    string `json:"name"`
	Driver  string `json:"driver,omitempty"`
	Address string `json:"address,omitempty"` // IP ou URI
	Default bool   `json:"default,omitempty"`
	Ensure  string `json:"ensure"`
}

// LocalUserParams : compte local.
type LocalUserParams struct {
	Name     string `json:"name"`
	FullName string `json:"full_name,omitempty"`
	Password string `json:"password,omitempty"` // uniquement à la création, jamais retourné
	Disabled bool   `json:"disabled,omitempty"`
	Ensure   string `json:"ensure"`
}

// LocalGroupParams : appartenance à un groupe local.
type LocalGroupParams struct {
	Group   string   `json:"group"`
	Members []string `json:"members"`
	Mode    string   `json:"mode"` // include (ajoute) | exact (remplace)
}

// AdminPasswordParams : rotation du mot de passe admin local (type LAPS).
type AdminPasswordParams struct {
	Account  string `json:"account"`
	Password string `json:"password"` // généré par le serveur, transmis chiffré en base
}

// FileParams : fichier au contenu imposé.
type FileParams struct {
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Ensure  string `json:"ensure"`         // present | absent
	Mode    string `json:"mode,omitempty"` // unix, ex. 0644
}

// ScheduledTaskParams : tâche planifiée (schtasks / cron).
type ScheduledTaskParams struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Schedule string `json:"schedule"` // daily HH:MM | hourly | onstart | cron:<expr> (unix)
	User     string `json:"user,omitempty"`
	Ensure   string `json:"ensure"`
}

// FirewallParams : règle de pare-feu entrante.
type FirewallParams struct {
	Name     string `json:"name"`
	Port     string `json:"port"`     // 443 ou 8000-8100
	Protocol string `json:"protocol"` // tcp | udp
	Action   string `json:"action"`   // allow | block
	Ensure   string `json:"ensure"`
}
