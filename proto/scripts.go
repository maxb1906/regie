package proto

// Module "exec" : exécution de commandes et de scripts.
const (
	ModuleExec = "exec"
	ActionRun  = "run"
)

// ExecRequest : payload de exec/run.
type ExecRequest struct {
	Language string            `json:"language"` // powershell, bash, zsh, sh, cmd
	Script   string            `json:"script"`
	Params   map[string]string `json:"params,omitempty"`  // exposés en variables d'environnement REGIE_PARAM_<NOM>
	Context  string            `json:"context,omitempty"` // system (défaut) | user
	// SecretParams : paramètres sensibles (type « password »), stockés chiffrés
	// côté serveur et fusionnés dans Params par l'agent.
	SecretParams map[string]string `json:"secret_params,omitempty"`
}
