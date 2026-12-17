package proto

// EnrollRequest est envoyé en HTTPS (sans certificat client) sur /agent/enroll.
type EnrollRequest struct {
	Token    string `json:"token"`
	CSR      string `json:"csr"` // PEM PKCS#10
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	// MachineKey identifie de façon stable le matériel (UUID SMBIOS, machine-id…)
	// pour éviter les doublons lors d'une ré-installation.
	MachineKey string `json:"machine_key,omitempty"`
}

// EnrollResponse renvoie le certificat client signé par l'AC interne.
type EnrollResponse struct {
	MachineID       string `json:"machine_id"`
	CertificatePEM  string `json:"certificate_pem"`
	CAPEM           string `json:"ca_pem"`
	UpdatePublicKey string `json:"update_public_key"` // ed25519, base64
}

// RenewRequest : renouvellement du certificat avant expiration (mTLS requis).
type RenewRequest struct {
	CSR string `json:"csr"`
}

// RenewResponse : nouveau certificat.
type RenewResponse struct {
	CertificatePEM string `json:"certificate_pem"`
}
