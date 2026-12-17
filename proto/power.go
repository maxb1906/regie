package proto

// Module "power" (1.5) : réveil par le réseau (Wake-on-LAN, relayé par un agent
// du même sous-réseau), redémarrage et arrêt.
const (
	ModulePower   = "power"
	PowerWake     = "wake"
	PowerReboot   = "reboot"
	PowerShutdown = "shutdown"
)

// WakeTarget : adresse MAC à réveiller et adresse de diffusion de son sous-réseau.
type WakeTarget struct {
	MAC       string `json:"mac"`
	Broadcast string `json:"broadcast,omitempty"`
}

// PowerWakeRequest : payload de power/wake (exécuté par l'agent relais).
type PowerWakeRequest struct {
	Targets []WakeTarget `json:"targets"`
}

// PowerRequest : payload de power/reboot et power/shutdown.
type PowerRequest struct {
	DelaySeconds int    `json:"delay_seconds,omitempty"`
	Message      string `json:"message,omitempty"`
}
