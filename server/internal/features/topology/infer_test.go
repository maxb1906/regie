package topology

import "testing"

func TestInferLLDPAndFDB(t *testing.T) {
	// core (A) —gi1/0/24 ↔ 1/1— edge (B) ; PC sur B port 3 ; imprimante sur A port 5.
	core := DevInput{CI: "a-core", Name: "core", IP: "10.0.0.1", Chassis: "00:11:22:33:44:00",
		Ports:     []Port{{IfIndex: 24, Name: "Gi1/0/24", MAC: "00:11:22:33:44:18"}, {IfIndex: 5, Name: "Gi1/0/5"}},
		Neighbors: []Neighbor{{IfIndex: 24, Protocol: "lldp", RemoteChassis: "00:aa:bb:cc:dd:00", RemotePort: "1/1"}},
		FDB: []FDBEntry{
			{MAC: "00:aa:bb:cc:dd:00", IfIndex: 24}, // l'autre switch : port montant
			{MAC: "de:ad:be:ef:00:01", IfIndex: 24}, // le PC, vu à travers le lien montant
			{MAC: "de:ad:be:ef:00:02", IfIndex: 5},  // l'imprimante
		}}
	edge := DevInput{CI: "b-edge", Name: "edge", IP: "10.0.0.2", Chassis: "00:aa:bb:cc:dd:00",
		Ports:     []Port{{IfIndex: 1, Name: "1/1"}, {IfIndex: 3, Name: "1/3"}},
		Neighbors: []Neighbor{{IfIndex: 1, Protocol: "lldp", RemoteChassis: "00:11:22:33:44:00", RemotePort: "Gi1/0/24"}},
		FDB: []FDBEntry{
			{MAC: "00:11:22:33:44:18", IfIndex: 1},
			{MAC: "de:ad:be:ef:00:01", IfIndex: 3},
			{MAC: "de:ad:be:ef:00:02", IfIndex: 1},
		}}
	eps := []Endpoint{
		{CI: "pc", Name: "PC-01", MACs: []string{"DE-AD-BE-EF-00-01"}},
		{CI: "prn", Name: "IMP-01", MACs: []string{"de:ad:be:ef:00:02"}},
	}
	r := Infer([]DevInput{core, edge}, eps)
	want := map[Link]bool{
		{A: "a-core", APort: "Gi1/0/24", B: "b-edge", BPort: "1/1", Kind: "lldp"}: true,
		{A: "b-edge", APort: "1/3", B: "pc", BPort: "", Kind: "fdb"}:              true,
		{A: "a-core", APort: "Gi1/0/5", B: "prn", BPort: "", Kind: "fdb"}:         true,
	}
	if len(r.Links) != len(want) {
		t.Fatalf("liens = %+v", r.Links)
	}
	for _, l := range r.Links {
		if !want[l] {
			t.Errorf("lien inattendu %+v", l)
		}
	}
	if !r.Uplinks[PortKey{"a-core", 24}] || !r.Uplinks[PortKey{"b-edge", 1}] {
		t.Errorf("ports montants non détectés : %v", r.Uplinks)
	}
	if r.Uplinks[PortKey{"b-edge", 3}] {
		t.Error("port d'accès marqué montant")
	}
}

func TestInferCDPByName(t *testing.T) {
	a := DevInput{CI: "s1", Name: "sw1", Ports: []Port{{IfIndex: 10, Name: "Fa0/10"}},
		Neighbors: []Neighbor{{IfIndex: 10, Protocol: "cdp", RemoteChassis: "rtr1.example.local", RemoteName: "rtr1.example.local", RemotePort: "GigabitEthernet0/1"}}}
	r := Infer([]DevInput{a}, []Endpoint{{CI: "r1", Name: "RTR1"}})
	if len(r.Links) != 1 || r.Links[0] != (Link{A: "r1", APort: "GigabitEthernet0/1", B: "s1", BPort: "Fa0/10", Kind: "cdp"}) {
		t.Fatalf("liens = %+v", r.Links)
	}
}

func TestVersionFromDescr(t *testing.T) {
	cases := map[string]string{
		"Cisco IOS Software, C2960 Software (C2960-LANBASEK9-M), Version 15.0(2)SE11, RELEASE SOFTWARE (fc3)": "15.0(2)SE11",
		"HPE OfficeConnect Switch 1820 24G J9980A, PT.02.12, Linux 3.6.5":                                     "",
		"TL-SG2428P v1.0 firmware 1.1.4": "1.1.4",
		"UniFi Switch US-24 V6.6.55":     "6.6.55",
	}
	for in, want := range cases {
		if got := versionFromDescr(in); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}
