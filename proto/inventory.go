package proto

// ReportInventory : Report.Kind pour l'inventaire.
const ReportInventory = "inventory"

// Inventory décrit une machine. Envoyé complet ; le serveur calcule le différentiel
// et n'enregistre dans l'historique que les changements.
type Inventory struct {
	Hostname    string         `json:"hostname"`
	Domain      string         `json:"domain,omitempty"`
	OS          OSInfo         `json:"os"`
	Hardware    Hardware       `json:"hardware"`
	Disks       []Disk         `json:"disks"`
	Network     []NetInterface `json:"network"`
	Software    []Software     `json:"software"`
	Security    SecurityState  `json:"security"`
	LoggedUsers []string       `json:"logged_users,omitempty"`
	LocalAdmins []string       `json:"local_admins,omitempty"`
	RustDeskID  string         `json:"rustdesk_id,omitempty"`
	Gateways    []string       `json:"gateways,omitempty"` // passerelles par défaut IPv4 (v1.1, topologie logique)
	Hash        string         `json:"hash,omitempty"`     // SHA-256 du contenu, calculé par l'agent
}

type OSInfo struct {
	Family      string `json:"family"` // windows, linux, darwin
	Name        string `json:"name"`
	Version     string `json:"version"`
	Build       string `json:"build,omitempty"`
	Kernel      string `json:"kernel,omitempty"`
	Arch        string `json:"arch"`
	InstallDate int64  `json:"install_date,omitempty"`
	BootTime    int64  `json:"boot_time,omitempty"`
}

type Hardware struct {
	Manufacturer string `json:"manufacturer,omitempty"`
	Model        string `json:"model,omitempty"`
	Serial       string `json:"serial,omitempty"`
	BIOS         string `json:"bios,omitempty"`
	CPUModel     string `json:"cpu_model"`
	CPUCores     int    `json:"cpu_cores"`
	CPUThreads   int    `json:"cpu_threads"`
	MemoryBytes  uint64 `json:"memory_bytes"`
	IsVirtual    bool   `json:"is_virtual,omitempty"`
}

type Disk struct {
	Mount      string  `json:"mount"`
	FSType     string  `json:"fs_type,omitempty"`
	TotalBytes uint64  `json:"total_bytes"`
	FreeBytes  uint64  `json:"free_bytes"`
	UsedPct    float64 `json:"used_pct"`
}

type NetInterface struct {
	Name string   `json:"name"`
	MAC  string   `json:"mac,omitempty"`
	IPs  []string `json:"ips,omitempty"`
	// Prefixes : longueur de préfixe de chaque adresse de IPs (v1.1).
	Prefixes []int `json:"prefixes,omitempty"`
}

type Software struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Source    string `json:"source,omitempty"` // msi, registry, dpkg, rpm, app…
	// Paquet source Linux (1.4.1, dpkg et rpm) : nom et version utilisés par la
	// base de vulnérabilités OSV. Vides pour les autres sources.
	SourceName    string `json:"source_name,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
}

// SecurityState : état de sécurité de base (repris par la supervision).
type SecurityState struct {
	Antivirus       []AVProduct `json:"antivirus,omitempty"`
	FirewallEnabled *bool       `json:"firewall_enabled,omitempty"`
	DiskEncryption  string      `json:"disk_encryption,omitempty"` // on, off, partial, unknown
	AutoUpdate      *bool       `json:"auto_update,omitempty"`
	PendingReboot   bool        `json:"pending_reboot,omitempty"`
}

type AVProduct struct {
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	UpToDate bool   `json:"up_to_date"`
}
