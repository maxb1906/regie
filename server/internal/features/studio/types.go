package studio

import "encoding/json"

// Miroir JSON exact de web/src/features/topology/studio/types.ts : modifier les
// deux ensemble. Les listes ne doivent jamais partir à nil (core.NonNil), un
// null JSON ferait planter la console. Un pointeur nil vaut « inconnu ».

// Valeurs de Port.Side.
const (
	SideFront = "front"
	SideRear  = "rear"
)

// Valeurs de Port.Media.
const (
	MediaRJ45     = "rj45"
	MediaSFP      = "sfp"
	MediaPowerIn  = "power_in"
	MediaPowerOut = "power_out"
)

// Valeurs de FaceSpec.Form.
const (
	FormSwitch   = "switch"
	FormRouter   = "router"
	FormFirewall = "firewall"
	FormAP       = "ap"
	FormServer   = "server"
	FormTower    = "tower"
	FormMini     = "mini"
	FormNAS      = "nas"
	FormUPS      = "ups"
	FormPDU      = "pdu"
	FormPatch    = "patch"
	FormPrinter  = "printer"
	FormGeneric  = "generic"
)

// Valeurs de FaceSpec.Source.
const (
	SourceSNMP    = "snmp"
	SourceManual  = "manual"
	SourceDeduced = "deduced"
)

// Valeurs de Placement.Zone.
const (
	ZoneRack  = "rack"
	ZoneBench = "bench"
)

// Valeurs de Cable.Layer.
const (
	LayerNetwork = "network"
	LayerPower   = "power"
)

// Valeurs de Cable.Media.
const (
	CableCopper = "copper"
	CableFiber  = "fiber"
	CablePower  = "power"
)

// Valeurs de SimulationLoss.Reason.
const (
	ReasonCut        = "cut"
	ReasonPower      = "power"
	ReasonNetwork    = "network"
	ReasonDependency = "dependency"
)

// Port : un port de façade. Key est stable et égal au a_port / b_port des liens.
type Port struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Side      string `json:"side"`
	Media     string `json:"media"`
	Up        *bool  `json:"up"`         // nil : inconnu
	SpeedMbps int64  `json:"speed_mbps"` // 0 : inconnu
	VLAN      *int   `json:"vlan"`
	Uplink    bool   `json:"uplink"`
}

// FaceSpec : façade d'un appareil.
type FaceSpec struct {
	Form   string `json:"form"`
	Ports  []Port `json:"ports"`
	Bays   int    `json:"bays"` // baies de disques, 0 si sans objet
	Source string `json:"source"`
}

// Placement : position en baie (RackID, U du bas, Height en U) ou sur le plan de
// travail (X, en mm). Seuls les champs de la zone sont écrits en JSON.
type Placement struct {
	Zone   string `json:"zone"`
	RackID string `json:"rack_id"`
	U      int    `json:"u"`
	Height int    `json:"height"`
	X      int    `json:"x"`
}

// MarshalJSON rend l'union du type TypeScript : un « x » à 0 reste écrit sur le
// plan de travail, et n'apparaît pas en baie. La lecture est celle par défaut ;
// l'appelant valide la zone et les valeurs.
func (p Placement) MarshalJSON() ([]byte, error) {
	if p.Zone == ZoneBench {
		return json.Marshal(struct {
			Zone string `json:"zone"`
			X    int    `json:"x"`
		}{p.Zone, p.X})
	}
	return json.Marshal(struct {
		Zone   string `json:"zone"`
		RackID string `json:"rack_id"`
		U      int    `json:"u"`
		Height int    `json:"height"`
	}{p.Zone, p.RackID, p.U, p.Height})
}

// Device : un CI matériel de la scène.
type Device struct {
	ID           string     `json:"id"`
	Label        string     `json:"label"`
	ClassID      string     `json:"class_id"`
	ClassLabel   string     `json:"class_label"`
	DeviceType   string     `json:"device_type"`
	Manufacturer string     `json:"manufacturer"`
	Model        string     `json:"model"`
	IP           string     `json:"ip"`
	Status       string     `json:"status"`
	Criticality  string     `json:"criticality"`
	MachineID    *string    `json:"machine_id"`
	Online       *bool      `json:"online"`
	Alerts       int        `json:"alerts"`
	Incidents    int        `json:"incidents"`
	Patches      int        `json:"patches"`
	Placement    *Placement `json:"placement"` // nil : à placer (catalogue)
	Face         FaceSpec   `json:"face"`
	PowerW       *int       `json:"power_w"`
	CapacityW    *int       `json:"capacity_w"`
	BatteryWh    *int       `json:"battery_wh"`
}

// Rack : une baie de la CMDB.
type Rack struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Units  int     `json:"units"`
	SiteID *string `json:"site_id"`
}

// CableEnd : une extrémité de câble.
type CableEnd struct {
	CI   string `json:"ci"`
	Port string `json:"port"`
}

// Cable : lien réseau ou d'alimentation. Alimentation : A = source, B = appareil.
type Cable struct {
	ID       string   `json:"id"`
	Layer    string   `json:"layer"`
	A        CableEnd `json:"a"`
	B        CableEnd `json:"b"`
	Media    string   `json:"media"`
	Kind     string   `json:"kind"` // lldp | cdp | fdb | manual | power
	Manual   bool     `json:"manual"`
	Hidden   bool     `json:"hidden"`
	Conflict string   `json:"conflict"`
	Note     string   `json:"note"`
}

// Scene : réponse de GET /api/topology/studio.
type Scene struct {
	Racks   []Rack   `json:"racks"`
	Devices []Device `json:"devices"`
	Cables  []Cable  `json:"cables"`
}

// SimulationInput : ce que l'on coupe. Mains : le secteur.
type SimulationInput struct {
	Devices []string `json:"devices"`
	Cables  []string `json:"cables"`
	Mains   bool     `json:"mains"`
}

// SimulationLoss : un CI perdu. Via : libellé du CI ou du câble en cause.
type SimulationLoss struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	ClassLabel  string `json:"class_label"`
	Criticality string `json:"criticality"`
	Reason      string `json:"reason"`
	Via         string `json:"via"`
}

// SimulationUPS : charge et autonomie d'un onduleur.
type SimulationUPS struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	LoadW      int    `json:"load_w"`
	CapacityW  *int   `json:"capacity_w"`
	RuntimeMin *int   `json:"runtime_min"` // nil : batterie ou charge non renseignée
	Overload   bool   `json:"overload"`
}

// SimulationResult : réponse de POST /api/topology/studio/simulate.
type SimulationResult struct {
	Lost     []SimulationLoss `json:"lost"`
	Services []SimulationLoss `json:"services"`
	UPS      []SimulationUPS  `json:"ups"`
	Warnings []string         `json:"warnings"`
}
