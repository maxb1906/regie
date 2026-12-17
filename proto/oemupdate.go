package proto

// Module "oemupdate" (1.5) : outils constructeurs de pilotes et BIOS sous
// Windows (Dell Command Update, HP Image Assistant, Lenovo System Update).
const (
	ModuleOEM      = "oemupdate"
	OEMStatus      = "status"
	OEMInstallTool = "install_tool"
	OEMScan        = "scan"
	OEMApply       = "apply"
)

// OEMUpdate : mise à jour proposée par l'outil constructeur.
type OEMUpdate struct {
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Category string `json:"category,omitempty"` // BIOS, pilote, micrologiciel, application
	Urgency  string `json:"urgency,omitempty"`
}

// OEMResult : état renvoyé par chaque action.
type OEMResult struct {
	Vendor        string `json:"vendor"` // dell | hp | lenovo | ""
	Manufacturer  string `json:"manufacturer"`
	Model         string `json:"model"`
	Tool          string `json:"tool"`
	ToolInstalled bool   `json:"tool_installed"`
	// Available : nombre de mises à jour (-1 : l'outil n'en donne pas le compte).
	Available      int         `json:"available"`
	Updates        []OEMUpdate `json:"updates,omitempty"`
	RebootRequired bool        `json:"reboot_required,omitempty"`
}
