package topology

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/discovery"
)

// Données collectées sur un équipement réseau.
type Port struct {
	IfIndex   int    `json:"if_index"`
	Name      string `json:"name"`
	Alias     string `json:"alias"`
	MAC       string `json:"mac"`
	SpeedMbps int64  `json:"speed_mbps"`
	Up        bool   `json:"oper_up"`
	PVID      *int   `json:"pvid"`
	Uplink    bool   `json:"is_uplink"`
	MACCount  int    `json:"mac_count"`
}

type Neighbor struct {
	IfIndex        int    `json:"if_index"`
	Protocol       string `json:"protocol"`
	RemoteChassis  string `json:"remote_chassis"`
	RemotePort     string `json:"remote_port"`
	RemotePortDesc string `json:"remote_port_desc"`
	RemoteName     string `json:"remote_name"`
	RemoteAddr     string `json:"remote_addr"`
}

type FDBEntry struct {
	MAC     string `json:"mac"`
	VLAN    int    `json:"vlan"`
	IfIndex int    `json:"if_index"`
}

type ARPEntry struct {
	IP  string `json:"ip"`
	MAC string `json:"mac"`
}

type Entity struct {
	Class    string `json:"class"`
	Descr    string `json:"descr"`
	Model    string `json:"model"`
	Serial   string `json:"serial"`
	Firmware string `json:"firmware"`
	Software string `json:"software"`
}

type Collected struct {
	SysName  string
	SysDescr string
	Chassis  string
	Ports    []Port
	Neigh    []Neighbor
	FDB      []FDBEntry
	ARP      []ARPEntry
	VLANs    map[int]string
	Entities []Entity
}

const (
	oidSysDescr      = ".1.3.6.1.2.1.1.1.0"
	oidSysName       = ".1.3.6.1.2.1.1.5.0"
	oidLldpLocChass  = ".1.0.8802.1.1.2.1.3.2.0"
	oidIfDescr       = ".1.3.6.1.2.1.2.2.1.2"
	oidIfPhys        = ".1.3.6.1.2.1.2.2.1.6"
	oidIfOper        = ".1.3.6.1.2.1.2.2.1.8"
	oidIfName        = ".1.3.6.1.2.1.31.1.1.1.1"
	oidIfHighSpeed   = ".1.3.6.1.2.1.31.1.1.1.15"
	oidIfAlias       = ".1.3.6.1.2.1.31.1.1.1.18"
	oidLldpLocPortID = ".1.0.8802.1.1.2.1.3.7.1.3"
	oidLldpRemChass  = ".1.0.8802.1.1.2.1.4.1.1.5"
	oidLldpRemPortID = ".1.0.8802.1.1.2.1.4.1.1.7"
	oidLldpRemPortDs = ".1.0.8802.1.1.2.1.4.1.1.8"
	oidLldpRemSys    = ".1.0.8802.1.1.2.1.4.1.1.9"
	oidLldpRemMan    = ".1.0.8802.1.1.2.1.4.2.1.3"
	oidCdpAddr       = ".1.3.6.1.4.1.9.9.23.1.2.1.1.4"
	oidCdpDevID      = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6"
	oidCdpDevPort    = ".1.3.6.1.4.1.9.9.23.1.2.1.1.7"
	oidBasePortIf    = ".1.3.6.1.2.1.17.1.4.1.2"
	oidDot1dFdbPort  = ".1.3.6.1.2.1.17.4.3.1.2"
	oidDot1dFdbStat  = ".1.3.6.1.2.1.17.4.3.1.3"
	oidDot1qFdbPort  = ".1.3.6.1.2.1.17.7.1.2.2.1.2"
	oidDot1qFdbStat  = ".1.3.6.1.2.1.17.7.1.2.2.1.3"
	oidDot1qVlanName = ".1.3.6.1.2.1.17.7.1.4.3.1.1"
	oidDot1qPvid     = ".1.3.6.1.2.1.17.7.1.4.5.1.1"
	oidArpPhys       = ".1.3.6.1.2.1.4.22.1.2"
	oidEntDescr      = ".1.3.6.1.2.1.47.1.1.1.1.2"
	oidEntClass      = ".1.3.6.1.2.1.47.1.1.1.1.5"
	oidEntFirmware   = ".1.3.6.1.2.1.47.1.1.1.1.9"
	oidEntSoftware   = ".1.3.6.1.2.1.47.1.1.1.1.10"
	oidEntSerial     = ".1.3.6.1.2.1.47.1.1.1.1.11"
	oidEntModel      = ".1.3.6.1.2.1.47.1.1.1.1.13"
)

// macOf rend une MAC normalisée à partir d'octets bruts ou d'un texte.
func macOf(v any) string {
	switch b := v.(type) {
	case []byte:
		if len(b) == 6 {
			return net.HardwareAddr(b).String()
		}
		return cmdb.NormMAC(string(b))
	case string:
		if len(b) == 6 {
			return net.HardwareAddr([]byte(b)).String()
		}
		return cmdb.NormMAC(b)
	}
	return ""
}

// chassisString : identifiant de châssis LLDP (MAC si possible, sinon texte).
func chassisString(p gosnmp.SnmpPDU) string {
	if m := macOf(p.Value); m != "" {
		return m
	}
	return strings.ToLower(discovery.PDUString(p))
}

// idx découpe un suffixe d'OID en entiers.
func idx(s string) []int {
	parts := strings.Split(s, ".")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

func macFromIdx(n []int) string {
	if len(n) != 6 {
		return ""
	}
	b := make([]byte, 6)
	for i, v := range n {
		if v < 0 || v > 255 {
			return ""
		}
		b[i] = byte(v)
	}
	return net.HardwareAddr(b).String()
}

func toInt(p gosnmp.SnmpPDU) int64 { return gosnmp.ToBigInt(p.Value).Int64() }

// collect interroge un équipement. Les tables absentes (MIB non prise en charge)
// sont simplement vides.
func collect(ip string, cred discovery.SNMPCred) (*Collected, error) {
	g := discovery.NewSNMPClient(ip, cred)
	if err := g.Connect(); err != nil {
		return nil, err
	}
	defer g.Conn.Close()
	res, err := g.Get([]string{oidSysDescr, oidSysName})
	if err != nil {
		return nil, fmt.Errorf("SNMP sans réponse : %w", err)
	}
	c := &Collected{VLANs: map[int]string{}}
	for _, v := range res.Variables {
		switch v.Name {
		case oidSysDescr:
			c.SysDescr = discovery.PDUString(v)
		case oidSysName:
			c.SysName = discovery.PDUString(v)
		}
	}
	if c.SysDescr == "" && c.SysName == "" {
		return nil, fmt.Errorf("SNMP : aucune donnée (communauté ou identifiants refusés ?)")
	}
	walk := func(oid string) map[string]gosnmp.SnmpPDU {
		out := map[string]gosnmp.SnmpPDU{}
		pdus, err := g.BulkWalkAll(oid)
		if err != nil {
			return out
		}
		for _, p := range pdus {
			if p.Type == gosnmp.NoSuchObject || p.Type == gosnmp.NoSuchInstance || p.Type == gosnmp.EndOfMibView {
				continue
			}
			out[strings.TrimPrefix(p.Name, oid+".")] = p
		}
		return out
	}
	if r, err := g.Get([]string{oidLldpLocChass}); err == nil && len(r.Variables) == 1 && r.Variables[0].Type != gosnmp.NoSuchObject && r.Variables[0].Type != gosnmp.NoSuchInstance {
		c.Chassis = chassisString(r.Variables[0])
	}

	// Interfaces.
	descr, names, alias, phys, oper, speed := walk(oidIfDescr), walk(oidIfName), walk(oidIfAlias), walk(oidIfPhys), walk(oidIfOper), walk(oidIfHighSpeed)
	byName := map[string]int{}
	for k, d := range descr {
		n := idx(k)
		if len(n) != 1 {
			continue
		}
		p := Port{IfIndex: n[0], Name: discovery.PDUString(d)}
		if nm, ok := names[k]; ok && discovery.PDUString(nm) != "" {
			p.Name = discovery.PDUString(nm)
		}
		if a, ok := alias[k]; ok {
			p.Alias = discovery.PDUString(a)
		}
		if m, ok := phys[k]; ok {
			p.MAC = macOf(m.Value)
		}
		if o, ok := oper[k]; ok {
			p.Up = toInt(o) == 1
		}
		if s, ok := speed[k]; ok {
			p.SpeedMbps = toInt(s)
		}
		c.Ports = append(c.Ports, p)
		byName[strings.ToLower(p.Name)] = p.IfIndex
		byName[strings.ToLower(discovery.PDUString(d))] = p.IfIndex
		if len(c.Ports) >= 1024 {
			break
		}
	}

	// LLDP : numéro de port local → ifIndex (via l'identifiant de port local).
	locPort := map[int]int{}
	for k, p := range walk(oidLldpLocPortID) {
		n := idx(k)
		if len(n) != 1 {
			continue
		}
		if i, ok := byName[strings.ToLower(discovery.PDUString(p))]; ok {
			locPort[n[0]] = i
		} else {
			locPort[n[0]] = n[0]
		}
	}
	mapLocal := func(port int) int {
		if i, ok := locPort[port]; ok {
			return i
		}
		return port
	}
	manAddr := map[string]string{} // "local.remIndex" → IPv4
	for k := range walk(oidLldpRemMan) {
		n := idx(k)
		// timeMark.localPort.remIndex.addrSubtype.addrLen.a.b.c.d
		if len(n) == 9 && n[3] == 1 && n[4] == 4 {
			manAddr[fmt.Sprintf("%d.%d", n[1], n[2])] = fmt.Sprintf("%d.%d.%d.%d", n[5], n[6], n[7], n[8])
		}
	}
	rch, rpid, rpd, rsys := walk(oidLldpRemChass), walk(oidLldpRemPortID), walk(oidLldpRemPortDs), walk(oidLldpRemSys)
	for k, ch := range rch {
		n := idx(k)
		if len(n) != 3 {
			continue
		}
		nb := Neighbor{IfIndex: mapLocal(n[1]), Protocol: "lldp", RemoteChassis: chassisString(ch)}
		if p, ok := rpid[k]; ok {
			if m := macOf(p.Value); m != "" {
				nb.RemotePort = m
			} else {
				nb.RemotePort = discovery.PDUString(p)
			}
		}
		if p, ok := rpd[k]; ok {
			nb.RemotePortDesc = discovery.PDUString(p)
		}
		if p, ok := rsys[k]; ok {
			nb.RemoteName = discovery.PDUString(p)
		}
		nb.RemoteAddr = manAddr[fmt.Sprintf("%d.%d", n[1], n[2])]
		c.Neigh = append(c.Neigh, nb)
	}
	// CDP.
	caddr, cid, cport := walk(oidCdpAddr), walk(oidCdpDevID), walk(oidCdpDevPort)
	for k, d := range cid {
		n := idx(k)
		if len(n) != 2 {
			continue
		}
		nb := Neighbor{IfIndex: n[0], Protocol: "cdp", RemoteName: discovery.PDUString(d), RemoteChassis: strings.ToLower(discovery.PDUString(d))}
		if p, ok := cport[k]; ok {
			nb.RemotePort = discovery.PDUString(p)
		}
		if a, ok := caddr[k]; ok {
			if b, ok := a.Value.([]byte); ok && len(b) == 4 {
				nb.RemoteAddr = net.IP(b).String()
			}
		}
		c.Neigh = append(c.Neigh, nb)
	}

	// Table MAC (Q-BRIDGE, sinon BRIDGE-MIB).
	bridge := map[int]int{}
	for k, p := range walk(oidBasePortIf) {
		if n := idx(k); len(n) == 1 {
			bridge[n[0]] = int(toInt(p))
		}
	}
	ifOf := func(bp int) int {
		if i, ok := bridge[bp]; ok {
			return i
		}
		return bp
	}
	learned := func(stat map[string]gosnmp.SnmpPDU, k string) bool {
		s, ok := stat[k]
		return !ok || toInt(s) == 3
	}
	qport, qstat := walk(oidDot1qFdbPort), walk(oidDot1qFdbStat)
	for k, p := range qport {
		n := idx(k)
		if len(n) != 7 || !learned(qstat, k) || toInt(p) == 0 {
			continue
		}
		if m := macFromIdx(n[1:]); m != "" {
			c.FDB = append(c.FDB, FDBEntry{MAC: m, VLAN: n[0], IfIndex: ifOf(int(toInt(p)))})
		}
	}
	if len(c.FDB) == 0 {
		dport, dstat := walk(oidDot1dFdbPort), walk(oidDot1dFdbStat)
		for k, p := range dport {
			n := idx(k)
			if len(n) != 6 || !learned(dstat, k) || toInt(p) == 0 {
				continue
			}
			if m := macFromIdx(n); m != "" {
				c.FDB = append(c.FDB, FDBEntry{MAC: m, IfIndex: ifOf(int(toInt(p)))})
			}
		}
	}
	// VLAN et PVID.
	for k, p := range walk(oidDot1qVlanName) {
		if n := idx(k); len(n) == 1 {
			c.VLANs[n[0]] = discovery.PDUString(p)
		}
	}
	pvid := map[int]int{}
	for k, p := range walk(oidDot1qPvid) {
		if n := idx(k); len(n) == 1 {
			pvid[ifOf(n[0])] = int(toInt(p))
		}
	}
	for i := range c.Ports {
		if v, ok := pvid[c.Ports[i].IfIndex]; ok {
			c.Ports[i].PVID = &v
		}
	}
	// ARP.
	for k, p := range walk(oidArpPhys) {
		n := idx(k)
		if len(n) != 5 {
			continue
		}
		if m := macOf(p.Value); m != "" {
			c.ARP = append(c.ARP, ARPEntry{IP: fmt.Sprintf("%d.%d.%d.%d", n[1], n[2], n[3], n[4]), MAC: m})
		}
	}
	// ENTITY-MIB : châssis et modules.
	ecl, ed, efw, esw, esn, emo := walk(oidEntClass), walk(oidEntDescr), walk(oidEntFirmware), walk(oidEntSoftware), walk(oidEntSerial), walk(oidEntModel)
	classes := map[int64]string{3: "chassis", 9: "module", 6: "alimentation"}
	for k, cl := range ecl {
		name, ok := classes[toInt(cl)]
		if !ok {
			continue
		}
		e := Entity{Class: name, Descr: discovery.PDUString(ed[k]), Firmware: discovery.PDUString(efw[k]), Software: discovery.PDUString(esw[k]),
			Serial: discovery.PDUString(esn[k]), Model: discovery.PDUString(emo[k])}
		c.Entities = append(c.Entities, e)
		if len(c.Entities) >= 64 {
			break
		}
	}
	return c, nil
}

// Firmware : version logicielle principale (châssis), sinon extraite de sysDescr.
func (c *Collected) Firmware() string {
	for _, e := range c.Entities {
		if e.Class == "chassis" {
			if e.Software != "" {
				return e.Software
			}
			if e.Firmware != "" {
				return e.Firmware
			}
		}
	}
	return versionFromDescr(c.SysDescr)
}

// versionFromDescr : « Version 15.2(7)E3 », « firmware 1.0.4 », « V2.0.1 »…
func versionFromDescr(s string) string {
	f := strings.Fields(strings.NewReplacer(",", " ", ";", " ").Replace(s))
	digit := func(v string) bool { return v != "" && v[0] >= '0' && v[0] <= '9' }
	for i, w := range f {
		lw := strings.ToLower(w)
		if (lw == "version" || lw == "firmware" || lw == "fw") && i+1 < len(f) {
			if v := strings.Trim(f[i+1], ":"); digit(v) {
				return v
			}
		}
	}
	for _, w := range f {
		lw := strings.ToLower(w)
		if len(lw) > 2 && lw[0] == 'v' && digit(lw[1:]) && strings.Count(lw, ".") >= 2 {
			return w[1:]
		}
	}
	return ""
}
