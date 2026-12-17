package topology

import (
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/maxb1906/regie/server/internal/features/cmdb"
)

// DevInput : équipement réseau collecté, vu par l'inférence.
type DevInput struct {
	CI        string
	Name      string
	SysName   string
	IP        string
	Chassis   string
	Ports     []Port
	Neighbors []Neighbor
	FDB       []FDBEntry
}

// Endpoint : CI connu (poste, serveur, imprimante…) avec ses MAC et son IP.
type Endpoint struct {
	CI   string
	Name string
	IP   string
	MACs []string
}

// Link : lien déduit. A < B (ordre canonique).
type Link struct {
	A, APort, B, BPort, Kind string
}

// PortKey identifie un port d'équipement.
type PortKey struct {
	CI      string
	IfIndex int
}

// Result : liens, ports montants et nombre de MAC par port.
type Result struct {
	Links    []Link
	Uplinks  map[PortKey]bool
	MACCount map[PortKey]int
	// Neighbors résolus : (CI local, ifIndex, protocole, châssis, port) → CI distant.
	Resolved map[string]string
}

func shortName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexByte(s, '.'); i > 0 && net.ParseIP(s) == nil {
		s = s[:i]
	}
	return s
}

func portName(d *DevInput, ifIndex int) string {
	for _, p := range d.Ports {
		if p.IfIndex == ifIndex {
			return p.Name
		}
	}
	return strconv.Itoa(ifIndex)
}

// matchPort rapproche l'identifiant de port annoncé par un voisin d'un port connu.
func matchPort(d *DevInput, ids ...string) string {
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		lid := strings.ToLower(id)
		mac := cmdb.NormMAC(id)
		for _, p := range d.Ports {
			if strings.ToLower(p.Name) == lid || (p.Alias != "" && strings.ToLower(p.Alias) == lid) || strconv.Itoa(p.IfIndex) == id || (mac != "" && p.MAC == mac) {
				return p.Name
			}
		}
	}
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}
	return ""
}

func canon(a, ap, b, bp, kind string) Link {
	if b < a {
		a, ap, b, bp = b, bp, a, ap
	}
	return Link{A: a, APort: ap, B: b, BPort: bp, Kind: kind}
}

// NeighborKey : clé de résolution d'un voisin.
func NeighborKey(ci string, n Neighbor) string {
	return ci + "|" + strconv.Itoa(n.IfIndex) + "|" + n.Protocol + "|" + n.RemoteChassis + "|" + n.RemotePort
}

// Infer déduit les liens :
//  1. LLDP/CDP : le voisin est reconnu par son châssis (MAC), son adresse de
//     gestion ou son nom, parmi les équipements collectés puis les CI connus ;
//  2. un port est montant s'il mène à un autre équipement collecté (voisin, ou
//     MAC d'un autre équipement apprise sur ce port) ;
//  3. table MAC : un CI est rattaché au port non montant où sa MAC est apprise,
//     en préférant le port qui voit le moins de MAC (le plus proche).
func Infer(devs []DevInput, eps []Endpoint) Result {
	res := Result{Uplinks: map[PortKey]bool{}, MACCount: map[PortKey]int{}, Resolved: map[string]string{}}
	byMAC, byIP, byName := map[string]string{}, map[string]string{}, map[string]string{}
	devMAC := map[string]string{} // MAC → équipement réseau
	devByCI := map[string]*DevInput{}
	for i := range devs {
		d := &devs[i]
		devByCI[d.CI] = d
		if m := cmdb.NormMAC(d.Chassis); m != "" {
			devMAC[m] = d.CI
		} else if d.Chassis != "" {
			byName[strings.ToLower(d.Chassis)] = d.CI
		}
		for _, p := range d.Ports {
			if p.MAC != "" {
				devMAC[p.MAC] = d.CI
			}
		}
		if d.IP != "" {
			byIP[d.IP] = d.CI
		}
		for _, n := range []string{d.Name, d.SysName} {
			if n = shortName(n); n != "" {
				byName[n] = d.CI
			}
		}
	}
	epMACs := map[string]string{}
	hasLLDP := map[string]bool{}
	for _, e := range eps {
		if devByCI[e.CI] != nil {
			continue
		}
		for _, m := range e.MACs {
			if m = cmdb.NormMAC(m); m != "" {
				if _, dev := devMAC[m]; !dev {
					epMACs[m] = e.CI
				}
			}
		}
		if e.IP != "" {
			if _, ok := byIP[e.IP]; !ok {
				byIP[e.IP] = e.CI
			}
		}
		if n := shortName(e.Name); n != "" {
			if _, ok := byName[n]; !ok {
				byName[n] = e.CI
			}
		}
	}
	for m, ci := range devMAC {
		byMAC[m] = ci
	}
	for m, ci := range epMACs {
		byMAC[m] = ci
	}

	seen := map[Link]bool{}
	pairPorts := map[string]bool{} // « A|aPort|B » déjà relié (évite le doublon LLDP+CDP)
	add := func(l Link) {
		k := l.A + "|" + l.APort + "|" + l.B
		k2 := l.B + "|" + l.BPort + "|" + l.A
		if seen[l] || (l.Kind != "fdb" && (pairPorts[k] || pairPorts[k2])) {
			return
		}
		seen[l] = true
		pairPorts[k], pairPorts[k2] = true, true
		res.Links = append(res.Links, l)
	}
	sorted := append([]DevInput{}, devs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].CI < sorted[j].CI })
	for i := range sorted {
		d := &sorted[i]
		for _, n := range d.Neighbors {
			remote := ""
			if m := cmdb.NormMAC(n.RemoteChassis); m != "" {
				remote = byMAC[m]
			}
			if remote == "" && n.RemoteAddr != "" {
				remote = byIP[n.RemoteAddr]
			}
			if remote == "" {
				for _, nm := range []string{n.RemoteName, n.RemoteChassis} {
					if r := byName[shortName(nm)]; r != "" {
						remote = r
						break
					}
				}
			}
			if remote == "" || remote == d.CI {
				continue
			}
			res.Resolved[NeighborKey(d.CI, n)] = remote
			local := portName(d, n.IfIndex)
			rport := n.RemotePort
			if rd := devByCI[remote]; rd != nil {
				res.Uplinks[PortKey{d.CI, n.IfIndex}] = true
				rport = matchPort(rd, n.RemotePort, n.RemotePortDesc)
			} else {
				hasLLDP[remote] = true
				if n.RemotePortDesc != "" && cmdb.NormMAC(n.RemotePort) != "" {
					rport = n.RemotePortDesc
				}
			}
			add(canon(d.CI, local, remote, rport, n.Protocol))
		}
	}
	// Ports qui voient les MAC d'un autre équipement collecté.
	for i := range sorted {
		d := &sorted[i]
		for _, f := range d.FDB {
			k := PortKey{d.CI, f.IfIndex}
			res.MACCount[k]++
			if o, ok := devMAC[f.MAC]; ok && o != d.CI {
				res.Uplinks[k] = true
			}
		}
	}
	// Rattachement des CI par la table MAC.
	type cand struct {
		dev   *DevInput
		port  int
		count int
	}
	best := map[string]cand{}
	for i := range sorted {
		d := &sorted[i]
		for _, f := range d.FDB {
			ep, ok := epMACs[f.MAC]
			if !ok || hasLLDP[ep] {
				continue
			}
			k := PortKey{d.CI, f.IfIndex}
			if res.Uplinks[k] {
				continue
			}
			c := cand{d, f.IfIndex, res.MACCount[k]}
			if b, ok := best[ep]; !ok || c.count < b.count || (c.count == b.count && (c.dev.CI < b.dev.CI || (c.dev.CI == b.dev.CI && c.port < b.port))) {
				best[ep] = c
			}
		}
	}
	eps2 := make([]string, 0, len(best))
	for ep := range best {
		eps2 = append(eps2, ep)
	}
	sort.Strings(eps2)
	for _, ep := range eps2 {
		c := best[ep]
		add(canon(c.dev.CI, portName(c.dev, c.port), ep, "", "fdb"))
	}
	return res
}
