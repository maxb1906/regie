package proto

// Module "remote" : prise de main RustDesk auto-hébergée.
const (
	ModuleRemote = "remote"
	RemoteSetup  = "setup"  // installe/configure le client RustDesk
	RemoteStatus = "status" // renvoie l'ID RustDesk
)

type RemoteSetupRequest struct {
	IDServer        string `json:"id_server"`    // hbbs
	RelayServer     string `json:"relay_server"` // hbbr
	Key             string `json:"key"`          // clé publique hbbs
	Password        string `json:"password"`     // mot de passe permanent (généré par le serveur)
	RequireConsent  bool   `json:"require_consent"`
	InstallerURL    string `json:"installer_url,omitempty"` // paquet RustDesk hébergé (catalogue)
	InstallerSHA256 string `json:"installer_sha256,omitempty"`
	InstallerType   string `json:"installer_type,omitempty"`
}

type RemoteStatusResult struct {
	Installed bool   `json:"installed"`
	ID        string `json:"id"`
	Version   string `json:"version,omitempty"`
}
