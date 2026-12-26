package studio

import (
	"slices"
	"testing"
)

func keys(f FaceSpec, medias ...string) []string {
	out := []string{}
	for _, p := range f.Ports {
		if slices.Contains(medias, p.Media) {
			out = append(out, p.Key)
		}
	}
	return out
}

func TestDeduceFace(t *testing.T) {
	for _, c := range []struct {
		class, typ string
		ports      int
		form       string
		network    []string
		in, out    int
	}{
		{"network", "switch", 3, FormSwitch, []string{"1", "2", "3"}, 1, 0},
		{"network", "switch", 0, FormSwitch, []string{}, 1, 0}, // sans saisie, rien d'inventé
		{"network", "box opérateur", 0, FormRouter, []string{"lan1", "lan2", "lan3", "lan4", "wan"}, 1, 0},
		{"network", "routeur", 3, FormRouter, []string{"lan1", "lan2", "wan"}, 1, 0},
		{"network", "pare-feu", 1, FormFirewall, []string{"wan"}, 1, 0},
		{"network", "borne Wi-Fi", 0, FormAP, []string{"eth1"}, 1, 0},
		{"network", "lien WAN", 0, FormGeneric, []string{"eth1"}, 0, 0},
		{"network", "autre", 2, FormGeneric, []string{"1", "2"}, 1, 0},
		{"network", "", 0, FormGeneric, []string{"eth1"}, 1, 0},
		{"server", "", 0, FormServer, []string{"eth1", "eth2"}, 2, 0},
		{"workstation", "", 0, FormTower, []string{"eth1"}, 1, 0},
		{"peripheral", "imprimante", 0, FormPrinter, []string{"eth1"}, 1, 0},
		{"network", "modem/ONT", 2, FormRouter, []string{"lan1", "wan"}, 1, 0},
		{"network", "passerelle VPN", 1, FormFirewall, []string{"wan"}, 1, 0},
		{"network", "répéteur Wi-Fi", 0, FormAP, []string{"eth1"}, 1, 0},
		{"network", "panneau de brassage", 2, FormPatch, []string{"1", "2"}, 0, 0},
		{"workstation", "mini PC", 0, FormMini, []string{"eth1"}, 1, 0},
		{"server", "NAS", 0, FormNAS, []string{"lan1", "lan2"}, 1, 0},
		{"peripheral", "onduleur", 0, FormUPS, []string{}, 1, 6},
		{"peripheral", "écran", 0, FormGeneric, []string{}, 1, 0},
	} {
		f := deduceFace(c.class, c.typ, c.ports)
		name := c.class + "/" + c.typ
		if f.Form != c.form || f.Source != SourceDeduced {
			t.Errorf("%s : forme %s, source %s", name, f.Form, f.Source)
		}
		if got := keys(f, MediaRJ45, MediaSFP); !slices.Equal(got, c.network) {
			t.Errorf("%s : ports %v, attendu %v", name, got, c.network)
		}
		if in, out := len(keys(f, MediaPowerIn)), len(keys(f, MediaPowerOut)); in != c.in || out != c.out {
			t.Errorf("%s : %d entrées et %d sorties d'alimentation", name, in, out)
		}
		for _, p := range f.Ports {
			if p.Up != nil || p.SpeedMbps != 0 || p.Label == "" {
				t.Errorf("%s : port déduit %+v", name, p)
			}
		}
	}
	if n := len(deduceFace("network", "switch", 1_000_000).Ports); n > maxPorts+1 {
		t.Errorf("nombre de ports non borné : %d", n)
	}
}

func TestWithSNMP(t *testing.T) {
	vlan := 10
	f := withSNMP(deduceFace("network", "switch", 48), []snmpPort{
		{Name: "Gi1/0/1", Up: true, SpeedMbps: 1000, VLAN: &vlan, Uplink: true},
		{Name: "Gi1/0/1"}, // doublon
		{Name: ""},
		{Name: "Vlan1", Up: true}, {Name: "Vl10"}, {Name: "Po1"}, {Name: "Null0"}, {Name: "lo"}, {Name: "Gi1/0/1.20"},
		{Name: "Te1/0/1"}, {Name: "port2"}, {Name: "lan3"},
	})
	if got := keys(f, MediaRJ45, MediaSFP); !slices.Equal(got, []string{"Gi1/0/1", "Te1/0/1", "port2", "lan3"}) {
		t.Fatalf("ports = %v", got)
	}
	if f.Source != SourceSNMP || f.Form != FormSwitch || f.port("alim1") == nil {
		t.Errorf("façade = %+v", f)
	}
	p := f.port("Gi1/0/1")
	if p.Up == nil || !*p.Up || p.SpeedMbps != 1000 || p.VLAN == nil || *p.VLAN != 10 || !p.Uplink || p.Side != SideFront {
		t.Errorf("état relevé perdu : %+v", p)
	}
	if up := f.port("port2").Up; up == nil || *up {
		t.Error("un port relevé inactif est inactif, pas inconnu")
	}
	if f.port("Te1/0/1").Media != MediaSFP {
		t.Error("Te1/0/1 est un emplacement SFP")
	}

	// Relevé sans port physique : la déduction reste.
	if f := withSNMP(deduceFace("network", "switch", 8), []snmpPort{{Name: "Vlan1"}}); f.Source != SourceDeduced || len(keys(f, MediaRJ45)) != 8 {
		t.Errorf("façade = %+v", f)
	}
}

func TestCleanFace(t *testing.T) {
	up := true
	good := FaceSpec{Form: FormSwitch, Source: SourceSNMP, Ports: []Port{
		{Key: " 1 ", Side: SideFront, Media: MediaRJ45, Up: &up, SpeedMbps: 1000},
		{Key: "auto1", Label: "?", Side: SideFront, Media: MediaRJ45},
	}}
	f, err := cleanFace(good)
	if err != nil || f.Source != SourceManual || len(f.Ports) != 1 {
		t.Fatalf("façade = %+v, %v", f, err)
	}
	if p := f.Ports[0]; p.Key != "1" || p.Label != "1" || p.Up != nil || p.SpeedMbps != 0 {
		t.Errorf("l'état relevé ne s'enregistre pas : %+v", p)
	}
	port := func(p Port) FaceSpec { return FaceSpec{Form: FormSwitch, Ports: []Port{p}} }
	vlan := 5000
	for name, bad := range map[string]FaceSpec{
		"forme":    {Form: "cafetière"},
		"disques":  {Form: FormNAS, Bays: -1},
		"clé vide": port(Port{Side: SideFront, Media: MediaRJ45}),
		"face":     port(Port{Key: "1", Side: "dessus", Media: MediaRJ45}),
		"type":     port(Port{Key: "1", Side: SideFront, Media: "usb"}),
		"VLAN":     port(Port{Key: "1", Side: SideFront, Media: MediaRJ45, VLAN: &vlan}),
		"doublon":  {Form: FormSwitch, Ports: []Port{{Key: "1", Side: SideFront, Media: MediaRJ45}, {Key: "1", Side: SideRear, Media: MediaRJ45}}},
		"nombre":   {Form: FormSwitch, Ports: make([]Port, maxPorts+1)},
	} {
		if _, err := cleanFace(bad); err == nil {
			t.Errorf("%s : façade invalide acceptée", name)
		}
	}
}
