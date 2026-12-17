package discovery

import (
	"fmt"
	"strings"
	"time"

	"github.com/gosnmp/gosnmp"
)

// SNMPCred : paramètres SNMP (v2c ou v3), stockés chiffrés.
type SNMPCred struct {
	Version   string `json:"version"` // 2c | 3
	Community string `json:"community,omitempty"`
	Username  string `json:"username,omitempty"`
	AuthProto string `json:"auth_proto,omitempty"` // SHA | SHA256 | MD5
	AuthPass  string `json:"auth_pass,omitempty"`
	PrivProto string `json:"priv_proto,omitempty"` // AES | DES
	PrivPass  string `json:"priv_pass,omitempty"`
}

// SNMPInfo : informations collectées.
type SNMPInfo struct {
	SysDescr    string          `json:"sys_descr"`
	SysName     string          `json:"sys_name"`
	SysLocation string          `json:"sys_location"`
	SysContact  string          `json:"sys_contact"`
	SysObjectID string          `json:"sys_object_id"`
	UptimeSec   int64           `json:"uptime_seconds"`
	Interfaces  []SNMPIface     `json:"interfaces,omitempty"`
	Supplies    []PrinterSupply `json:"supplies,omitempty"`
	Storage     []SNMPStorage   `json:"storage,omitempty"`
	CollectedAt time.Time       `json:"collected_at"`
}

type SNMPIface struct {
	Index  int    `json:"index"`
	Name   string `json:"name"`
	Status string `json:"status"` // up | down
	Speed  uint64 `json:"speed_bps"`
}

type PrinterSupply struct {
	Name    string `json:"name"`
	Level   int    `json:"level"`
	Max     int    `json:"max"`
	Percent int    `json:"percent"` // -1 si inconnu
}

type SNMPStorage struct {
	Name      string `json:"name"`
	SizeBytes uint64 `json:"size_bytes"`
	UsedBytes uint64 `json:"used_bytes"`
}

const (
	oidSysDescr    = ".1.3.6.1.2.1.1.1.0"
	oidSysObjectID = ".1.3.6.1.2.1.1.2.0"
	oidSysUpTime   = ".1.3.6.1.2.1.1.3.0"
	oidSysContact  = ".1.3.6.1.2.1.1.4.0"
	oidSysName     = ".1.3.6.1.2.1.1.5.0"
	oidSysLocation = ".1.3.6.1.2.1.1.6.0"
	oidIfDescr     = ".1.3.6.1.2.1.2.2.1.2"
	oidIfOper      = ".1.3.6.1.2.1.2.2.1.8"
	oidIfSpeed     = ".1.3.6.1.2.1.2.2.1.5"
	oidSupplyDescr = ".1.3.6.1.2.1.43.11.1.1.6.1"
	oidSupplyMax   = ".1.3.6.1.2.1.43.11.1.1.8.1"
	oidSupplyLevel = ".1.3.6.1.2.1.43.11.1.1.9.1"
	oidHrStorDescr = ".1.3.6.1.2.1.25.2.3.1.3"
	oidHrStorUnits = ".1.3.6.1.2.1.25.2.3.1.4"
	oidHrStorSize  = ".1.3.6.1.2.1.25.2.3.1.5"
	oidHrStorUsed  = ".1.3.6.1.2.1.25.2.3.1.6"
)

func newSNMP(ip string, c SNMPCred) *gosnmp.GoSNMP {
	g := &gosnmp.GoSNMP{Target: ip, Port: 161, Timeout: 2 * time.Second, Retries: 1, MaxOids: gosnmp.MaxOids, MaxRepetitions: 20}
	if c.Version == "3" {
		g.Version = gosnmp.Version3
		g.SecurityModel = gosnmp.UserSecurityModel
		usm := &gosnmp.UsmSecurityParameters{UserName: c.Username}
		flags := gosnmp.NoAuthNoPriv
		if c.AuthPass != "" {
			flags = gosnmp.AuthNoPriv
			usm.AuthenticationPassphrase = c.AuthPass
			switch strings.ToUpper(c.AuthProto) {
			case "MD5":
				usm.AuthenticationProtocol = gosnmp.MD5
			case "SHA256":
				usm.AuthenticationProtocol = gosnmp.SHA256
			default:
				usm.AuthenticationProtocol = gosnmp.SHA
			}
			if c.PrivPass != "" {
				flags = gosnmp.AuthPriv
				usm.PrivacyPassphrase = c.PrivPass
				if strings.ToUpper(c.PrivProto) == "DES" {
					usm.PrivacyProtocol = gosnmp.DES
				} else {
					usm.PrivacyProtocol = gosnmp.AES
				}
			}
		}
		g.MsgFlags = flags
		g.SecurityParameters = usm
	} else {
		g.Version = gosnmp.Version2c
		g.Community = c.Community
		if g.Community == "" {
			g.Community = "public"
		}
	}
	return g
}

// CollectSNMP interroge un équipement (système, interfaces, consommables, stockage).
func CollectSNMP(ip string, c SNMPCred) (*SNMPInfo, error) {
	g := newSNMP(ip, c)
	if err := g.Connect(); err != nil {
		return nil, err
	}
	defer g.Conn.Close()
	res, err := g.Get([]string{oidSysDescr, oidSysObjectID, oidSysUpTime, oidSysContact, oidSysName, oidSysLocation})
	if err != nil {
		return nil, fmt.Errorf("SNMP sans réponse : %w", err)
	}
	info := &SNMPInfo{CollectedAt: time.Now().UTC()}
	for _, v := range res.Variables {
		switch v.Name {
		case oidSysDescr:
			info.SysDescr = pduString(v)
		case oidSysObjectID:
			info.SysObjectID = pduString(v)
		case oidSysUpTime:
			info.UptimeSec = gosnmp.ToBigInt(v.Value).Int64() / 100
		case oidSysContact:
			info.SysContact = pduString(v)
		case oidSysName:
			info.SysName = pduString(v)
		case oidSysLocation:
			info.SysLocation = pduString(v)
		}
	}
	if info.SysDescr == "" && info.SysName == "" {
		return nil, fmt.Errorf("SNMP : aucune donnée (communauté ou identifiants refusés ?)")
	}
	walk := func(oid string) map[string]gosnmp.SnmpPDU {
		out := map[string]gosnmp.SnmpPDU{}
		var pdus []gosnmp.SnmpPDU
		var err error
		if g.Version == gosnmp.Version1 {
			pdus, err = g.WalkAll(oid)
		} else {
			pdus, err = g.BulkWalkAll(oid)
		}
		if err != nil {
			return out
		}
		for _, p := range pdus {
			out[strings.TrimPrefix(p.Name, oid+".")] = p
		}
		return out
	}
	descr, oper, speed := walk(oidIfDescr), walk(oidIfOper), walk(oidIfSpeed)
	for idx, d := range descr {
		it := SNMPIface{Name: pduString(d)}
		fmt.Sscanf(idx, "%d", &it.Index)
		if o, ok := oper[idx]; ok {
			if gosnmp.ToBigInt(o.Value).Int64() == 1 {
				it.Status = "up"
			} else {
				it.Status = "down"
			}
		}
		if s, ok := speed[idx]; ok {
			it.Speed = gosnmp.ToBigInt(s.Value).Uint64()
		}
		info.Interfaces = append(info.Interfaces, it)
		if len(info.Interfaces) >= 128 {
			break
		}
	}
	sd, smax, slev := walk(oidSupplyDescr), walk(oidSupplyMax), walk(oidSupplyLevel)
	for idx, d := range sd {
		s := PrinterSupply{Name: pduString(d), Percent: -1}
		if m, ok := smax[idx]; ok {
			s.Max = int(gosnmp.ToBigInt(m.Value).Int64())
		}
		if l, ok := slev[idx]; ok {
			s.Level = int(gosnmp.ToBigInt(l.Value).Int64())
		}
		if s.Max > 0 && s.Level >= 0 {
			s.Percent = s.Level * 100 / s.Max
		}
		info.Supplies = append(info.Supplies, s)
	}
	hd, hu, hs, hused := walk(oidHrStorDescr), walk(oidHrStorUnits), walk(oidHrStorSize), walk(oidHrStorUsed)
	for idx, d := range hd {
		units := gosnmp.ToBigInt(hu[idx].Value).Uint64()
		st := SNMPStorage{Name: pduString(d), SizeBytes: gosnmp.ToBigInt(hs[idx].Value).Uint64() * units, UsedBytes: gosnmp.ToBigInt(hused[idx].Value).Uint64() * units}
		if st.SizeBytes > 0 {
			info.Storage = append(info.Storage, st)
		}
	}
	return info, nil
}

func pduString(p gosnmp.SnmpPDU) string {
	switch v := p.Value.(type) {
	case []byte:
		return strings.TrimSpace(string(v))
	case string:
		return strings.TrimSpace(v)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// SysSummary : identité SNMP d'un équipement (diagnostic 1.5).
type SysSummary struct {
	Descr      string `json:"sys_descr"`
	Name       string `json:"sys_name"`
	Interfaces int    `json:"interfaces"`
}

// SysInfo : sysDescr, sysName et ifNumber d'un équipement.
func SysInfo(ip string, c SNMPCred) (SysSummary, error) {
	var out SysSummary
	g := newSNMP(ip, c)
	if err := g.Connect(); err != nil {
		return out, err
	}
	defer g.Conn.Close()
	res, err := g.Get([]string{"1.3.6.1.2.1.1.1.0", "1.3.6.1.2.1.1.5.0", "1.3.6.1.2.1.2.1.0"})
	if err != nil {
		return out, err
	}
	for _, v := range res.Variables {
		switch strings.TrimPrefix(v.Name, ".") {
		case "1.3.6.1.2.1.1.1.0":
			out.Descr = pduString(v)
		case "1.3.6.1.2.1.1.5.0":
			out.Name = pduString(v)
		case "1.3.6.1.2.1.2.1.0":
			if n := gosnmp.ToBigInt(v.Value); n != nil {
				out.Interfaces = int(n.Int64())
			}
		}
	}
	return out, nil
}
