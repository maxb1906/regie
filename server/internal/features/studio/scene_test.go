package studio

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func ci(id, class, typ string, ports int) ciRow {
	return ciRow{Device: Device{ID: id, Label: id, ClassID: class, DeviceType: typ}, Ports: ports}
}

func link(id, a, ap, b, bp string) Cable {
	return Cable{ID: id, Layer: LayerNetwork, A: CableEnd{a, ap}, B: CableEnd{b, bp}, Kind: "manual"}
}

// Chaque bout de chaque câble tombe sur un port de la façade.
func checkEnds(t *testing.T, devices []Device, cables []Cable) {
	t.Helper()
	faces := map[string]*FaceSpec{}
	for i := range devices {
		faces[devices[i].ID] = &devices[i].Face
		seen := map[string]bool{}
		for _, p := range devices[i].Face.Ports {
			if seen[p.Key] {
				t.Errorf("%s : port %q en double", devices[i].ID, p.Key)
			}
			seen[p.Key] = true
		}
	}
	for _, c := range cables {
		for _, e := range []CableEnd{c.A, c.B} {
			if e.Port == "" || faces[e.CI] == nil || faces[e.CI].port(e.Port) == nil {
				t.Errorf("câble %s : port introuvable %+v", c.ID, e)
			}
		}
	}
}

func TestAssemblePorts(t *testing.T) {
	devices, cables := assemble(
		[]ciRow{ci("sw", "network", "switch", 2), ci("pc", "workstation", "", 0), ci("srv", "server", "", 0), ci("ups", "peripheral", "onduleur", 0), ci("pdu", "peripheral", "autre", 0)},
		nil,
		[]Cable{
			link("n1", "sw", "1", "pc", ""),        // port du poste inconnu : le port libre
			link("n2", "sw", "gi9", "srv", "eno1"), // ports absents des façades
			link("n3", "sw", "", "srv", ""),        // aucun port connu
			link("n4", "sw", "sfp1", "srv", ""),    // fibre
			link("n5", "sw", "2", "ailleurs", "x"), // autre bout hors de la scène
		},
		[]powerLink{{"p1", "ups", "prise1", "sw", "alim1"}, {"p2", "pdu", "prise3", "srv", "alim7"}, {"p3", "ailleurs", "prise1", "pc", "alim1"}})
	checkEnds(t, devices, cables)
	if len(cables) != 6 {
		t.Fatalf("%d câbles : %+v", len(cables), cables)
	}
	by := map[string]Cable{}
	for _, c := range cables {
		by[c.ID] = c
	}
	if by["n1"].B.Port != "eth1" {
		t.Errorf("le lien sans nom prend le port libre du poste, pas %q", by["n1"].B.Port)
	}
	if by["n3"].A.Port != "auto1" || by["n3"].B.Port != "eth1" || by["n4"].B.Port != "eth2" {
		t.Errorf("n3 = %+v, n4 = %+v", by["n3"], by["n4"])
	}
	if by["n4"].Media != CableFiber || by["n1"].Media != CableCopper || by["p1"].Media != CablePower || by["p1"].Layer != LayerPower {
		t.Error("type de câble incorrect")
	}
	if p := devices[4].Face.port("prise3"); p == nil || p.Media != MediaPowerOut {
		t.Errorf("prise citée non ajoutée : %+v", p)
	}
	if p := devices[2].Face.port("alim7"); p == nil || p.Media != MediaPowerIn {
		t.Errorf("entrée citée non ajoutée : %+v", p)
	}
}

func TestAssemblePriority(t *testing.T) {
	ifs := map[string][]snmpPort{"sw": {{Name: "1", Up: true, SpeedMbps: 1000}, {Name: "2"}, {Name: "Vlan1", Up: true}}}
	row := ci("sw", "network", "switch", 24)
	devices, _ := assemble([]ciRow{row}, ifs, nil, nil)
	if f := devices[0].Face; f.Source != SourceSNMP || len(keys(f, MediaRJ45)) != 2 {
		t.Errorf("le relevé l'emporte sur la déduction : %+v", f)
	}
	row.Manual = &FaceSpec{Form: FormPatch, Ports: []Port{{Key: "1", Side: SideFront, Media: MediaRJ45}, {Key: "x", Side: SideFront, Media: MediaRJ45}}}
	devices, cables := assemble([]ciRow{row, ci("pc", "workstation", "", 0)}, ifs, []Cable{link("n", "pc", "", "sw", "Vlan1")}, nil)
	f := devices[0].Face
	if f.Source != SourceManual || f.Form != FormPatch || len(f.Ports) != 3 {
		t.Fatalf("le choix manuel l'emporte : %+v", f)
	}
	if up := f.port("1").Up; up == nil || !*up {
		t.Error("l'état relevé complète le choix manuel")
	}
	if f.port("x").Up != nil {
		t.Error("un port jamais relevé est inconnu")
	}
	if up := f.port("Vlan1").Up; up == nil || !*up {
		t.Error("une interface écartée mais citée revient avec son état")
	}
	if row.Manual.Ports[0].Up != nil {
		t.Error("la façade enregistrée ne doit pas être modifiée")
	}
	checkEnds(t, devices, cables)

	// Équipement relevé : un lien sans nom ne s'attribue pas un vrai port.
	devices, cables = assemble([]ciRow{ci("sw", "network", "switch", 0), ci("pc", "workstation", "", 0)}, ifs, []Cable{link("n", "pc", "", "sw", "")}, nil)
	if cables[0].B.Port != "auto1" {
		t.Errorf("port choisi à tort : %q", cables[0].B.Port)
	}
	checkEnds(t, devices, cables)
}

func TestSceneNeverNull(t *testing.T) {
	row := ci("x", "peripheral", "écran", 0)
	row.Manual = &FaceSpec{Form: FormGeneric}
	devices, cables := assemble([]ciRow{row}, nil, nil, nil)
	b, _ := json.Marshal(Scene{Racks: []Rack{}, Devices: devices, Cables: cables})
	if s := string(b); !strings.Contains(s, `"ports":[]`) || !strings.Contains(s, `"cables":[]`) {
		t.Errorf("liste nulle : %s", s)
	}
}

func TestSelectSite(t *testing.T) {
	a, b := "A", "B"
	racks := []Rack{{ID: "ra", SiteID: &a}, {ID: "rb", SiteID: &b}, {ID: "r0"}}
	members := []member{{"d1", a, ""}, {"d2", "", "ra"}, {"d3", a, "r0"}, {"d4", b, "r0"}, {"d5", b, "rb"}, {"d6", "", ""}}
	names := func(l []Rack) (out []string) {
		for _, r := range l {
			out = append(out, r.ID)
		}
		return
	}
	r, ids := selectSite(racks, members, a)
	if !slices.Equal(names(r), []string{"ra", "r0"}) || !slices.Equal(ids, []string{"d1", "d2", "d3", "d4"}) {
		t.Errorf("site A : baies %v, CI %v", names(r), ids)
	}
	if r, ids := selectSite(racks, members, ""); len(r) != 3 || len(ids) != 6 {
		t.Errorf("tout le parc : baies %v, CI %v", names(r), ids)
	}
	if r, ids := selectSite(racks, members, "inconnu"); len(r) != 0 || len(ids) != 0 {
		t.Errorf("site inconnu : baies %v, CI %v", names(r), ids)
	}
}

func TestPlacementOf(t *testing.T) {
	rack, u, h, x := "r", 3, 2, 40
	if p := placementOf(&rack, &u, &h, &x); p == nil || p.Zone != ZoneRack || p.U != 3 || p.Height != 2 {
		t.Errorf("en baie : %+v", p)
	}
	if p := placementOf(&rack, &u, nil, nil); p.Height != 1 {
		t.Errorf("hauteur par défaut : %+v", p)
	}
	if p := placementOf(nil, &u, &h, &x); p == nil || p.Zone != ZoneBench || p.X != 40 {
		t.Errorf("plan de travail : %+v", p)
	}
	if p := placementOf(&rack, nil, nil, nil); p != nil {
		t.Errorf("baie sans U : %+v", p)
	}
}

func TestAttrInt(t *testing.T) {
	attrs := map[string]any{"a": 24.0, "b": " 24,0 ", "c": "vingt", "d": -1.0, "e": 1e300, "f": true}
	for k, want := range map[string]int{"a": 24, "b": 24, "c": 0, "d": 0, "e": 0, "f": 0, "absent": 0} {
		if got, _ := attrInt(attrs, k); got != want {
			t.Errorf("%s = %d, attendu %d", k, got, want)
		}
	}
	if rackUnits(map[string]any{"units": "0"}) != defaultRackUnits || rackUnits(map[string]any{"units": 12.0}) != 12 {
		t.Error("hauteur de baie")
	}
}
