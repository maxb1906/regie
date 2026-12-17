package proto

// Séquestre des clés de chiffrement de disque (1.5) : BitLocker (Windows) et
// FileVault (macOS).
const (
	ModuleDiskKeys  = "diskkeys"
	DiskKeysCollect = "collect" // relève l'état et les clés de récupération
	DiskKeysEnable  = "enable"  // active le chiffrement du volume système
	ReportDiskKeys  = "diskkeys"
)

// RecoveryKey : clé de récupération d'un volume.
type RecoveryKey struct {
	ID       string `json:"id"`       // KeyProtectorId (BitLocker) ou « personal » (FileVault)
	Password string `json:"password"` // mot de passe de récupération (48 chiffres, ou clé FileVault)
}

// DiskVolume : état de chiffrement d'un volume.
type DiskVolume struct {
	Mount      string        `json:"mount"`      // C:, /
	Kind       string        `json:"kind"`       // OperatingSystem, Data, …
	Status     string        `json:"status"`     // FullyEncrypted, EncryptionInProgress, FullyDecrypted, On, Off, Deferred…
	Method     string        `json:"method"`     // XtsAes256…
	Protection string        `json:"protection"` // On | Off
	Percent    float64       `json:"percent"`
	Keys       []RecoveryKey `json:"keys,omitempty"`
}

// DiskKeysReport : rapport envoyé chaque jour et après chaque activation.
type DiskKeysReport struct {
	OS        string       `json:"os"`
	Supported bool         `json:"supported"`
	Volumes   []DiskVolume `json:"volumes"`
	Error     string       `json:"error,omitempty"`
}
