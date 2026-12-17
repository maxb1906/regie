package proto

// Module "software" : déploiement de paquets hébergés sur le serveur.
const (
	ModuleSoftware    = "software"
	SoftwareInstall   = "install"
	SoftwareUninstall = "uninstall"
	SoftwareDetect    = "detect"
)

// DetectionRule décide si une application est installée.
//   - type "software" : Value = motif (sous-chaîne, insensible à la casse) du nom dans l'inventaire,
//     Version optionnelle (égalité ou ">=x.y")
//   - type "file"     : Value = chemin qui doit exister
//   - type "registry" : Value = clé HKLM\..., Name = valeur optionnelle (Windows)
//   - type "command"  : Value = commande dont le code retour 0 signifie « installé »
type DetectionRule struct {
	Type    string `json:"type"`
	Value   string `json:"value"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type SoftwareRequest struct {
	AppID         string        `json:"app_id"`
	Name          string        `json:"name"`
	Version       string        `json:"version"`
	PackageURL    string        `json:"package_url"` // relatif à la passerelle agents
	PackageSHA256 string        `json:"package_sha256"`
	FileName      string        `json:"file_name"`
	InstallerType string        `json:"installer_type"` // msi, exe, pkg, deb, rpm, sh, zip
	InstallArgs   string        `json:"install_args,omitempty"`
	UninstallCmd  string        `json:"uninstall_cmd,omitempty"`
	Detection     DetectionRule `json:"detection"`
	SuccessCodes  []int         `json:"success_codes,omitempty"` // défaut [0, 3010]
}

type SoftwareResult struct {
	Installed      bool `json:"installed"`
	RebootRequired bool `json:"reboot_required,omitempty"`
}
