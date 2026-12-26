package studio

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/maxb1906/regie/server/internal/core"
)

// Façades : choix manuel, sinon ports relevés en SNMP, sinon déduction depuis la
// classe, le type d'équipement et le nombre de ports saisi. Fonctions pures.
//
// Clés des ports déduits (elles finissent dans a_port / b_port des liens : ne
// pas les renommer) :
//   - "1", "2"… : commutateur et équipement réseau dont on connaît le nombre de ports ;
//   - "lan1"…, "wan" : routeur, box, pare-feu ; "lan1", "lan2" : NAS ;
//   - "eth1"… : tout le reste ;
//   - "alim1", "alim2" : entrées d'alimentation ; "prise1"… : sorties ;
//   - "auto1"… : port ajouté pour un lien enregistré sans nom de port.

const (
	maxPorts    = 512 // garde-fou : l'attribut « ports » est une saisie libre
	upsOutlets  = 6
	serverBays  = 8
	nasBays     = 4
	autoPortTag = "auto"
)

var autoPortRe = regexp.MustCompile(`^` + autoPortTag + `\d+$`)

// snmpPort : une interface relevée (topo_ports).
type snmpPort struct {
	Name      string
	Up        bool
	SpeedMbps int64
	VLAN      *int
	Uplink    bool
}

// virtualRe : interfaces sans prise physique, que le relevé SNMP mélange aux
// ports (VLAN, boucles, agrégats, ponts, tunnels…). Une interface écartée mais
// citée par un lien revient dans la façade (voir ensurePort).
var virtualRe = regexp.MustCompile(`(?i)^(` + strings.Join([]string{
	`vlan.*`, `vl ?\d.*`, `unrouted.*`, `irb.*`, `bvi.*`, `ve ?\d+`, `vmk\d+`,
	`lo ?\d*`, `(in)?loopback.*`, `null.*`, `nu\d+`, `cpu.*`, `dummy.*`, `ifb\d.*`,
	`po ?\d.*`, `port-?channel.*`, `ae\d.*`, `bond\d.*`, `lag.*`, `trk\d.*`, `eth-trunk.*`, `bagg\d.*`, `bridge.*`,
	`br\d.*`, `br-.*`, `virbr.*`, `vmbr.*`, `docker.*`, `veth.*`, `tap.*`, `fwbr.*`, `fwpr.*`, `fwln.*`, `vxlan.*`,
	`tun.*`, `tu\d.*`, `gre.*`, `sit\d.*`, `ip6tnl.*`, `wg\d.*`, `ppp.*`, `enc\d+`, `pflog.*`, `pfsync.*`,
	`wlan.*`, `wan miniport.*`, `local area connection\*.*`, `.*pseudo-interface.*`,
	`[a-z].*\.\d+`, // sous-interface : eth0.10, Gi0/1.100
}, "|") + `)$`)

// sfpRe : emplacements à module, reconnus à leur nom (le type n'est pas relevé).
var sfpRe = regexp.MustCompile(`(?i)sfp|xfp|fiber|fibre|^(te ?\d|ten-?gig|twe ?\d|twentyfive|fo ?\d|forty|hu ?\d|hundred|xgig|xge|xe-|et-)`)

func networkMedia(name string) string {
	if sfpRe.MatchString(name) {
		return MediaSFP
	}
	return MediaRJ45
}

func isNetwork(media string) bool { return media == MediaRJ45 || media == MediaSFP }

// networkSide : face qui porte les ports réseau, selon la forme.
func networkSide(form string) string {
	switch form {
	case FormSwitch, FormPatch, FormFirewall:
		return SideFront
	}
	return SideRear
}

func outletSide(form string) string {
	if form == FormPDU {
		return SideFront
	}
	return SideRear
}

// series : n ports « <prefix>1 », « <prefix>2 »…
func series(n int, prefix, label, side, media string) []Port {
	out := make([]Port, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, Port{Key: prefix + strconv.Itoa(i), Label: label + strconv.Itoa(i), Side: side, Media: media})
	}
	return out
}

// deduceFace propose une façade. ports : nombre saisi dans la CMDB, 0 si inconnu.
// Un commutateur sans nombre saisi reste sans port : en inventer tromperait.
func deduceFace(classID, deviceType string, ports int) FaceSpec {
	ports = min(max(ports, 0), maxPorts)
	f := FaceSpec{Form: FormGeneric, Source: SourceDeduced}
	var prefix, label string
	count, inputs, wan := ports, 1, false
	// or : nombre saisi, sinon valeur par défaut de la forme.
	or := func(n int) int {
		if ports > 0 {
			return ports
		}
		return n
	}
	eth := func(n int) { prefix, label, count = "eth", "Eth ", or(n) }

	switch classID {
	case "server":
		if deviceType == "NAS" {
			f.Form, f.Bays = FormNAS, nasBays
			prefix, label, count = "lan", "LAN ", or(2)
			break
		}
		f.Form, f.Bays, inputs = FormServer, serverBays, 2
		eth(2)
	case "workstation":
		f.Form = FormTower
		if deviceType == "mini PC" {
			f.Form = FormMini
		}
		eth(1)
	case "network":
		switch deviceType {
		case "switch":
			f.Form = FormSwitch
		case "routeur", "box opérateur", "pare-feu", "modem/ONT", "point d'accès 4G/5G", "passerelle VPN":
			f.Form = FormRouter
			if deviceType == "pare-feu" || deviceType == "passerelle VPN" {
				f.Form = FormFirewall
			}
			// Le nombre saisi compte tous les ports, WAN compris.
			wan = true
			prefix, label, count = "lan", "LAN ", or(5)-1
		case "panneau de brassage":
			// Passif : aucune alimentation, et aucun port inventé.
			f.Form, inputs = FormPatch, 0
		case "borne Wi-Fi", "répéteur Wi-Fi":
			f.Form = FormAP
			eth(1)
		case "lien WAN":
			inputs = 0
			eth(1)
		default:
			if ports == 0 {
				eth(1)
			}
		}
	case "peripheral":
		switch deviceType {
		case "imprimante":
			f.Form = FormPrinter
			eth(1)
		case "onduleur":
			f.Form, count = FormUPS, 0
		case "écran":
			count = 0
		default:
			eth(1)
		}
	default:
		eth(1)
	}

	side := networkSide(f.Form)
	f.Ports = series(count, prefix, label, side, MediaRJ45)
	if wan {
		f.Ports = append(f.Ports, Port{Key: "wan", Label: "WAN", Side: side, Media: MediaRJ45, Uplink: true})
	}
	f.Ports = append(f.Ports, series(inputs, "alim", "Alim. ", SideRear, MediaPowerIn)...)
	if f.Form == FormUPS {
		f.Ports = append(f.Ports, series(upsOutlets, "prise", "Prise ", outletSide(f.Form), MediaPowerOut)...)
	}
	return f
}

// withSNMP remplace les ports réseau déduits par ceux du relevé. Forme, baies de
// disques et alimentation restent déduites. Sans interface physique relevée, la
// façade est rendue telle quelle.
func withSNMP(f FaceSpec, ifs []snmpPort) FaceSpec {
	side := networkSide(f.Form)
	ports := []Port{}
	seen := map[string]bool{}
	for _, i := range ifs {
		if i.Name == "" || seen[i.Name] || virtualRe.MatchString(i.Name) {
			continue
		}
		seen[i.Name] = true
		p := Port{Key: i.Name, Label: i.Name, Side: side, Media: networkMedia(i.Name)}
		p.observe(i)
		ports = append(ports, p)
	}
	if len(ports) == 0 {
		return f
	}
	for _, p := range f.Ports {
		if !isNetwork(p.Media) && !seen[p.Key] {
			ports = append(ports, p)
		}
	}
	f.Ports, f.Source = ports, SourceSNMP
	return f
}

// observe recopie l'état relevé.
func (p *Port) observe(i snmpPort) {
	up := i.Up
	p.Up, p.SpeedMbps, p.VLAN, p.Uplink = &up, i.SpeedMbps, i.VLAN, i.Uplink
}

// withState complète une façade choisie à la main avec l'état relevé des ports
// de même nom : le choix porte sur le dessin, pas sur l'état.
func withState(f FaceSpec, ifs []snmpPort) FaceSpec {
	byName := map[string]snmpPort{}
	for _, i := range ifs {
		if _, ok := byName[i.Name]; !ok {
			byName[i.Name] = i
		}
	}
	f.Ports = slices.Clone(f.Ports)
	for k := range f.Ports {
		if i, ok := byName[f.Ports[k].Key]; ok && isNetwork(f.Ports[k].Media) {
			f.Ports[k].observe(i)
		}
	}
	return f
}

func (f *FaceSpec) port(key string) *Port {
	for i := range f.Ports {
		if f.Ports[i].Key == key {
			return &f.Ports[i]
		}
	}
	return nil
}

// ensurePort garantit qu'un port cité par un câble existe. media : MediaRJ45
// pour un lien réseau (affiné d'après le nom), sinon le type d'alimentation.
func (f *FaceSpec) ensurePort(key, media string, ifs []snmpPort) {
	if f.port(key) != nil {
		return
	}
	p := Port{Key: key, Label: key, Side: SideRear, Media: media}
	switch media {
	case MediaRJ45:
		p.Side, p.Media = networkSide(f.Form), networkMedia(key)
		for _, i := range ifs {
			if i.Name == key {
				p.observe(i)
				break
			}
		}
	case MediaPowerOut:
		p.Side = outletSide(f.Form)
	}
	f.Ports = append(f.Ports, p)
}

// namelessPort choisit le port d'un lien enregistré sans nom de port (poste vu
// par une table MAC, lien manuel incomplet). Sur une façade déduite ou manuelle,
// le premier port libre convient. Sur un commutateur, un panneau de brassage ou
// un équipement relevé, les ports ont un numéro réel : en choisir un serait
// faux, un port « ? » est ajouté.
func (f *FaceSpec) namelessPort(used map[string]bool) string {
	if f.Source != SourceSNMP && f.Form != FormSwitch && f.Form != FormPatch {
		for _, p := range f.Ports {
			if isNetwork(p.Media) && !p.Uplink && !used[p.Key] {
				return p.Key
			}
		}
	}
	for i := 1; ; i++ {
		key := autoPortTag + strconv.Itoa(i)
		if f.port(key) == nil {
			f.Ports = append(f.Ports, Port{Key: key, Label: "?", Side: networkSide(f.Form), Media: MediaRJ45})
			return key
		}
	}
}

var (
	forms = []string{FormSwitch, FormRouter, FormFirewall, FormAP, FormServer, FormTower, FormMini, FormNAS, FormUPS, FormPDU,
		FormPatch, FormPrinter, FormGeneric}
	medias = []string{MediaRJ45, MediaSFP, MediaPowerIn, MediaPowerOut}
)

// cleanFace valide une façade choisie à la main et n'en garde que la
// description : l'état relevé (actif, débit) et les ports « ? » se recalculent à
// chaque lecture, les enregistrer les figerait.
func cleanFace(f FaceSpec) (FaceSpec, error) {
	if !slices.Contains(forms, f.Form) {
		return f, core.ErrBadRequest("Forme de façade inconnue")
	}
	if f.Bays < 0 || f.Bays > 200 {
		return f, core.ErrBadRequest("Nombre de baies de disques invalide (0 à 200)")
	}
	if len(f.Ports) > maxPorts {
		return f, core.ErrBadRequest(fmt.Sprintf("Trop de ports (%d au maximum)", maxPorts))
	}
	out := FaceSpec{Form: f.Form, Bays: f.Bays, Source: SourceManual, Ports: make([]Port, 0, len(f.Ports))}
	seen := map[string]bool{}
	for _, p := range f.Ports {
		p.Key, p.Label = strings.TrimSpace(p.Key), strings.TrimSpace(p.Label)
		if p.Key == "" || len(p.Key) > maxPortKey || len(p.Label) > maxPortKey {
			return f, core.ErrBadRequest("Nom de port vide ou trop long")
		}
		if seen[p.Key] {
			return f, core.ErrBadRequest("Port en double : " + p.Key)
		}
		seen[p.Key] = true
		if p.Side != SideFront && p.Side != SideRear {
			return f, core.ErrBadRequest("Face inconnue pour le port " + p.Key)
		}
		if !slices.Contains(medias, p.Media) {
			return f, core.ErrBadRequest("Type de port inconnu pour le port " + p.Key)
		}
		if p.VLAN != nil && (*p.VLAN < 1 || *p.VLAN > 4094) {
			return f, core.ErrBadRequest("VLAN invalide pour le port " + p.Key)
		}
		if autoPortRe.MatchString(p.Key) {
			continue
		}
		if p.Label == "" {
			p.Label = p.Key
		}
		p.Up, p.SpeedMbps = nil, 0
		out.Ports = append(out.Ports, p)
	}
	return out, nil
}
