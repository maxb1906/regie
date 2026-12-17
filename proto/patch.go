package proto

// Module "patch" : mises à jour du système (Windows Update, apt, dnf, softwareupdate).
const (
	ModulePatch   = "patch"
	PatchScan     = "scan"
	PatchInstall  = "install"
	ReportPatches = "patches"
)

type PatchInfo struct {
	ID             string `json:"id"` // UpdateID Windows, nom de paquet Linux, label macOS
	Title          string `json:"title"`
	KB             string `json:"kb,omitempty"`
	Category       string `json:"category"` // security, critical, feature, driver, other
	Severity       string `json:"severity,omitempty"`
	Version        string `json:"version,omitempty"`
	SizeBytes      int64  `json:"size_bytes,omitempty"`
	RebootRequired bool   `json:"reboot_required,omitempty"`
}

type PatchScanResult struct {
	Source        string      `json:"source"` // windowsupdate, apt, dnf, softwareupdate
	Missing       []PatchInfo `json:"missing"`
	PendingReboot bool        `json:"pending_reboot"`
}

type PatchInstallRequest struct {
	IDs    []string `json:"ids"`
	Reboot string   `json:"reboot"` // never | if_required | always
}

type PatchInstallResult struct {
	Installed      []string `json:"installed"`
	Failed         []string `json:"failed"`
	RebootRequired bool     `json:"reboot_required"`
	Rebooting      bool     `json:"rebooting"`
}
