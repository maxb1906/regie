package studio

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// ---------- Fabrique de scènes ----------

func ip(n int) *int { return &n }

// sdev : un appareil. typ : device_type ; form : forme de façade ("" : générique).
func sdev(id, class, typ, form string) Device {
	f := FaceSpec{Form: FormGeneric, Source: SourceDeduced, Ports: []Port{{Key: "alim1", Label: "Alim. 1", Side: SideRear, Media: MediaPowerIn}}}
	if form != "" {
		f.Form = form
	}
	return Device{ID: id, Label: strings.ToUpper(id), ClassID: class, ClassLabel: class, DeviceType: typ, Criticality: "medium", Face: f}
}

func snet(id, a, b string) Cable {
	return Cable{ID: id, Layer: LayerNetwork, A: CableEnd{a, "1"}, B: CableEnd{b, "2"}, Media: CableCopper, Kind: "manual", Manual: true}
}

func spow(id, source, target string) Cable {
	return Cable{ID: id, Layer: LayerPower, A: CableEnd{source, "prise"}, B: CableEnd{target, "alim1"}, Media: CablePower, Kind: "power", Manual: true}
}

func offDevices(ids ...string) SimulationInput {
	return SimulationInput{Devices: ids, Cables: []string{}}
}

func offCables(ids ...string) SimulationInput {
	return SimulationInput{Devices: []string{}, Cables: ids}
}

func lossOf(r SimulationResult, id string) (SimulationLoss, bool) {
	for _, l := range append(slices.Clone(r.Lost), r.Services...) {
		if l.ID == id {
			return l, true
		}
	}
	return SimulationLoss{}, false
}

// expectLoss : id est perdu pour cette raison, avec cette cause ("" : non vérifiée).
func expectLoss(t *testing.T, r SimulationResult, id, reason, via string) {
	t.Helper()
	l, ok := lossOf(r, id)
	switch {
	case !ok:
		t.Errorf("%s devrait être perdu (%s) : %+v", id, reason, r)
	case l.Reason != reason:
		t.Errorf("%s : raison %q, attendu %q", id, l.Reason, reason)
	case via != "" && l.Via != via:
		t.Errorf("%s : cause %q, attendu %q", id, l.Via, via)
	}
}

func expectKept(t *testing.T, r SimulationResult, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if l, ok := lossOf(r, id); ok {
			t.Errorf("%s ne devrait pas être perdu : %+v", id, l)
		}
	}
}

func upsOf(t *testing.T, r SimulationResult, id string) SimulationUPS {
	t.Helper()
	for _, u := range r.UPS {
		if u.ID == id {
			return u
		}
	}
	t.Fatalf("onduleur %s absent : %+v", id, r.UPS)
	return SimulationUPS{}
}

func warned(r SimulationResult, part string) bool {
	return slices.ContainsFunc(r.Warnings, func(w string) bool { return strings.Contains(w, part) })
}

// ---------- Généralités ----------

func TestSimulateEmpty(t *testing.T) {
	s := Scene{Devices: []Device{sdev("srv", "server", "", FormServer)}}
	for _, in := range []SimulationInput{{}, {Devices: []string{}, Cables: []string{}}} {
		r := simulate(s, nil, nil, in)
		b, _ := json.Marshal(r)
		if string(b) != `{"lost":[],"services":[],"ups":[],"warnings":[]}` {
			t.Errorf("demande vide : %s", b)
		}
	}
	// Aucune liste à null, même avec une scène vide.
	b, _ := json.Marshal(simulate(Scene{}, nil, nil, SimulationInput{Mains: true}))
	if strings.Contains(string(b), "null") {
		t.Errorf("liste à null : %s", b)
	}
}

func TestCheckSimInput(t *testing.T) {
	s := Scene{Devices: []Device{sdev("sw", "network", "switch", FormSwitch)}, Cables: []Cable{snet("c1", "sw", "sw")}}
	if err := checkSimInput(s, SimulationInput{Devices: []string{"sw"}, Cables: []string{"c1"}}); err != nil {
		t.Errorf("demande valide refusée : %v", err)
	}
	if err := checkSimInput(s, offDevices("inconnu")); status(err) != http.StatusNotFound {
		t.Errorf("CI inconnu : %v", err)
	}
	if err := checkSimInput(s, offCables("inconnu")); status(err) != http.StatusNotFound {
		t.Errorf("câble inconnu : %v", err)
	}
}

func TestDependencyEdge(t *testing.T) {
	for _, c := range []struct{ typ, from, to string }{
		{"depends_on", "dst", "src"}, // src dépend de dst : dst tombe, src tombe
		{"hosts", "src", "dst"},
		{"installed_on", "dst", "src"},
		{"located_in", "dst", "src"},
	} {
		from, to, ok := dependencyEdge(Relation{c.typ, "src", "dst"})
		if !ok || from != c.from || to != c.to {
			t.Errorf("%s : %s → %s (%v)", c.typ, from, to, ok)
		}
	}
	if _, _, ok := dependencyEdge(Relation{"connected_to", "a", "b"}); ok {
		t.Error("connected_to ne propage pas")
	}
}

// ---------- Alimentation ----------

// Un appareil tombe si toutes ses sources tombent ; avec deux alimentations, une seule suffit.
func TestSimulatePowerSources(t *testing.T) {
	s := Scene{
		Devices: []Device{sdev("pdu1", "peripheral", "", FormPDU), sdev("pdu2", "peripheral", "", FormPDU),
			sdev("srv", "server", "", FormServer), sdev("nas", "peripheral", "NAS", FormNAS)},
		Cables: []Cable{spow("p1", "pdu1", "srv"), spow("p2", "pdu2", "srv"), spow("p3", "pdu1", "nas")},
	}
	r := simulate(s, nil, nil, offDevices("pdu1"))
	expectLoss(t, r, "pdu1", ReasonCut, "")
	expectLoss(t, r, "nas", ReasonPower, "PDU1")
	expectKept(t, r, "srv", "pdu2")

	r = simulate(s, nil, nil, offDevices("pdu1", "pdu2"))
	expectLoss(t, r, "srv", ReasonPower, "")

	// Un câble coupé : la cause est le câble.
	r = simulate(s, nil, nil, offCables("p3"))
	expectLoss(t, r, "nas", ReasonPower, "PDU1 · prise → NAS · Alim. 1")
	expectKept(t, r, "pdu1", "srv")
	if len(r.Lost) != 1 {
		t.Errorf("seul le NAS tombe : %+v", r.Lost)
	}
}

// Sans source déclarée, jamais perdu par l'alimentation, et signalé.
func TestSimulateNoDeclaredSource(t *testing.T) {
	s := Scene{
		Devices: []Device{sdev("pc", "workstation", "", FormTower), sdev("pdu", "peripheral", "", FormPDU), sdev("nas", "peripheral", "NAS", FormNAS)},
		Cables:  []Cable{spow("p1", "pdu", "nas")},
	}
	r := simulate(s, nil, nil, SimulationInput{Mains: true})
	expectKept(t, r, "pc")
	if !warned(r, "1 appareil n'a aucune alimentation déclarée") || !warned(r, "PC") {
		t.Errorf("avertissement attendu : %q", r.Warnings)
	}
	// La tête de chaîne est au mur : elle tombe avec le secteur, et ce qu'elle alimente aussi.
	expectLoss(t, r, "pdu", ReasonPower, mainsCause)
	expectLoss(t, r, "nas", ReasonPower, "PDU")

	// Une coupure sans rapport avec l'alimentation ne produit pas l'avertissement.
	if r := simulate(s, nil, nil, offDevices("nas")); len(r.Warnings) != 0 {
		t.Errorf("avertissements inattendus : %q", r.Warnings)
	}
}

// Secteur coupé : ce qui est derrière un onduleur doté d'une batterie tient, le reste de la chaîne tombe.
func TestSimulateMains(t *testing.T) {
	ups := sdev("ups", "peripheral", "onduleur", FormUPS)
	ups.BatteryWh = ip(500)
	s := Scene{
		Devices: []Device{sdev("mur", "peripheral", "", FormPDU), ups, sdev("srv", "server", "", FormServer),
			sdev("pdu2", "peripheral", "", FormPDU), sdev("nas", "peripheral", "NAS", FormNAS)},
		Cables: []Cable{spow("p1", "mur", "ups"), spow("p2", "ups", "srv"), spow("p3", "pdu2", "nas")},
	}
	r := simulate(s, nil, nil, SimulationInput{Mains: true})
	expectKept(t, r, "ups", "srv")
	expectLoss(t, r, "mur", ReasonPower, mainsCause)
	expectLoss(t, r, "pdu2", ReasonPower, mainsCause)
	expectLoss(t, r, "nas", ReasonPower, "PDU2")
	if u := upsOf(t, r, "ups"); u.RuntimeMin != nil {
		t.Errorf("consommation du serveur inconnue : autonomie %d", *u.RuntimeMin)
	}

	// Un onduleur coupé ne protège rien.
	r = simulate(s, nil, nil, offDevices("ups"))
	expectLoss(t, r, "srv", ReasonPower, "UPS")
	if len(r.UPS) != 0 {
		t.Errorf("un onduleur coupé n'est pas sur batterie : %+v", r.UPS)
	}

	// Sans coupure du secteur, l'onduleur alimenté par le mur n'est pas sur batterie.
	if r := simulate(s, nil, nil, offDevices("nas")); len(r.UPS) != 0 {
		t.Errorf("onduleur sur secteur listé : %+v", r.UPS)
	}
	// Sa prise coupée : il passe sur batterie.
	if r := simulate(s, nil, nil, offCables("p1")); len(r.UPS) != 1 {
		t.Errorf("onduleur sur batterie attendu : %+v", r.UPS)
	}
}

// Onduleur sans batterie : il tient, avec un avertissement et une autonomie inconnue.
func TestSimulateUPSWithoutBattery(t *testing.T) {
	srv := sdev("srv", "server", "", FormServer)
	srv.PowerW = ip(200)
	s := Scene{Devices: []Device{sdev("ups", "peripheral", "onduleur", FormUPS), srv}, Cables: []Cable{spow("p1", "ups", "srv")}}
	r := simulate(s, nil, nil, SimulationInput{Mains: true})
	expectKept(t, r, "ups", "srv")
	u := upsOf(t, r, "ups")
	if u.RuntimeMin != nil || u.LoadW != 200 {
		t.Errorf("onduleur sans batterie : %+v", u)
	}
	if !warned(r, "batterie non renseignée") {
		t.Errorf("avertissement attendu : %q", r.Warnings)
	}
}

// Autonomie = batterie / charge × 60, arrondie ; charge en cascade, chaque appareil compté une fois.
func TestSimulateUPSRuntime(t *testing.T) {
	ups := sdev("ups", "peripheral", "onduleur", FormUPS)
	ups.BatteryWh, ups.CapacityW = ip(600), ip(1000)
	srv := sdev("srv", "server", "", FormServer)
	srv.PowerW = ip(300)
	nas := sdev("nas", "peripheral", "NAS", FormNAS)
	nas.PowerW = ip(100)
	sw := sdev("sw", "network", "switch", FormSwitch)
	sw.PowerW = ip(35)
	s := Scene{
		// La multiprise a gardé la forme générique : elle alimente d'autres
		// appareils, sa consommation non saisie ne manque pas.
		Devices: []Device{ups, sdev("pdu", "peripheral", "", ""), srv, nas, sw},
		// Le serveur a ses deux alimentations sur la même multiprise.
		Cables: []Cable{spow("p1", "ups", "pdu"), spow("p2", "pdu", "srv"), spow("p3", "pdu", "srv"), spow("p4", "ups", "nas"), spow("p5", "pdu", "sw")},
	}
	r := simulate(s, nil, nil, SimulationInput{Mains: true})
	u := upsOf(t, r, "ups")
	if u.LoadW != 435 || u.RuntimeMin == nil || *u.RuntimeMin != 83 || u.Overload { // 600 / 435 × 60 = 82,76
		t.Fatalf("charge ou autonomie : %+v (%v)", u, u.RuntimeMin)
	}
	if *u.CapacityW != 1000 {
		t.Errorf("capacité : %v", *u.CapacityW)
	}

	// Surcharge.
	ups.CapacityW = ip(400)
	s.Devices[0] = ups
	if u := upsOf(t, simulate(s, nil, nil, SimulationInput{Mains: true}), "ups"); !u.Overload {
		t.Errorf("surcharge attendue : %+v", u)
	}

	// Une consommation inconnue : autonomie inconnue, avertissement qui nomme l'appareil.
	s.Devices[4].PowerW = nil
	r = simulate(s, nil, nil, SimulationInput{Mains: true})
	if u := upsOf(t, r, "ups"); u.RuntimeMin != nil || u.LoadW != 400 {
		t.Errorf("donnée manquante : %+v", u)
	}
	if !warned(r, "consommation non renseignée pour 1 appareil (SW)") {
		t.Errorf("avertissement attendu : %q", r.Warnings)
	}
}

// Un appareil à deux alimentations répartit sa charge entre ses sources encore actives.
func TestSimulateUPSSplit(t *testing.T) {
	a := sdev("ups-a", "peripheral", "onduleur", FormUPS)
	b := sdev("ups-b", "peripheral", "onduleur", FormUPS)
	a.BatteryWh, b.BatteryWh = ip(100), ip(100)
	srv := sdev("srv", "server", "", FormServer)
	srv.PowerW = ip(300)
	s := Scene{Devices: []Device{a, b, srv}, Cables: []Cable{spow("p1", "ups-a", "srv"), spow("p2", "ups-b", "srv")}}
	r := simulate(s, nil, nil, SimulationInput{Mains: true})
	if upsOf(t, r, "ups-a").LoadW != 150 || upsOf(t, r, "ups-b").LoadW != 150 {
		t.Errorf("charge partagée : %+v", r.UPS)
	}
	// L'onduleur B coupé : A porte tout.
	r = simulate(s, nil, nil, SimulationInput{Devices: []string{"ups-b"}, Mains: true})
	expectKept(t, r, "srv")
	if u := upsOf(t, r, "ups-a"); u.LoadW != 300 || *u.RuntimeMin != 20 {
		t.Errorf("charge reportée : %+v", u)
	}
}

// ---------- Réseau ----------

func netScene() Scene {
	return Scene{
		Devices: []Device{sdev("box", "network", "box opérateur", FormRouter), sdev("rt", "network", "routeur", FormRouter),
			sdev("sw1", "network", "switch", FormSwitch), sdev("sw2", "network", "switch", FormSwitch),
			sdev("pc", "workstation", "", FormTower), sdev("seul", "workstation", "", FormTower)},
		Cables: []Cable{snet("n1", "box", "sw1"), snet("n2", "sw1", "sw2"), snet("n3", "sw2", "pc"), snet("n4", "rt", "sw2")},
	}
}

// Isolé : atteignait une sortie avant, plus après. Les liens masqués sont ignorés.
func TestSimulateNetwork(t *testing.T) {
	s := netScene()
	r := simulate(s, nil, nil, offDevices("sw1"))
	expectLoss(t, r, "sw1", ReasonCut, "")
	expectLoss(t, r, "sw2", ReasonNetwork, "SW1")
	expectLoss(t, r, "pc", ReasonNetwork, "SW1")
	// La box existe : le routeur n'est pas une sortie, il est isolé lui aussi.
	expectLoss(t, r, "rt", ReasonNetwork, "SW1")
	// Il n'atteignait aucune sortie avant : pas perdu.
	expectKept(t, r, "seul", "box")

	r = simulate(s, nil, nil, offCables("n3"))
	expectLoss(t, r, "pc", ReasonNetwork, "SW2 · 1 → PC · 2")
	if len(r.Lost) != 1 {
		t.Errorf("seul le poste est isolé : %+v", r.Lost)
	}

	// Un lien masqué ne sauve rien.
	hidden := snet("n5", "box", "pc")
	hidden.Hidden = true
	s.Cables = append(s.Cables, hidden)
	expectLoss(t, simulate(s, nil, nil, offCables("n3")), "pc", ReasonNetwork, "")
	// Visible, il le sauve.
	s.Cables[len(s.Cables)-1].Hidden = false
	expectKept(t, simulate(s, nil, nil, offCables("n3")), "pc")
}

// Sans box ni lien WAN, les routeurs et pare-feu servent de sortie.
func TestSimulateNetworkRouterExit(t *testing.T) {
	s := netScene()
	s.Devices = slices.DeleteFunc(s.Devices, func(d Device) bool { return d.ID == "box" })
	s.Cables = slices.DeleteFunc(s.Cables, func(c Cable) bool { return c.ID == "n1" })
	r := simulate(s, nil, nil, offDevices("sw2"))
	expectLoss(t, r, "pc", ReasonNetwork, "SW2")
	expectLoss(t, r, "sw1", ReasonNetwork, "SW2")
	expectKept(t, r, "rt")

	// Aucune sortie : pas d'isolement, un avertissement.
	s.Devices = slices.DeleteFunc(s.Devices, func(d Device) bool { return d.ID == "rt" })
	r = simulate(s, nil, nil, offDevices("sw2"))
	if len(r.Lost) != 1 || !warned(r, "Aucune sortie") {
		t.Errorf("sans sortie : %+v", r)
	}
}

// ---------- Propagation ----------

func depScene() (Scene, []Relation, []ciInfo) {
	srv := sdev("srv", "server", "", FormServer)
	srv.Criticality = "high"
	s := Scene{
		Devices: []Device{srv, sdev("sw", "network", "switch", FormSwitch), sdev("box", "network", "box opérateur", FormRouter),
			sdev("chassis", "server", "", FormServer), sdev("lame", "server", "", FormServer)},
		Cables: []Cable{snet("n1", "box", "sw"), snet("n2", "sw", "srv")},
	}
	infos := []ciInfo{
		{"vm", "VM-WEB", "vm", "Machine virtuelle", "medium"},
		{"app", "nginx", "application", "Application", "medium"},
		{"svc", "Site web", "service", "Service métier", "critical"},
		{"rack", "Baie 1", "rack", "Baie", "low"},
		{"db", "Base", "database", "Base de données", "critical"},
	}
	rels := []Relation{
		{"hosts", "srv", "vm"},
		{"installed_on", "app", "vm"},
		{"depends_on", "svc", "app"},
		{"located_in", "srv", "rack"},
		{"located_in", "lame", "chassis"},
		{"depends_on", "vm", "db"}, // la VM dépend de la base, pas l'inverse
		{"connected_to", "srv", "db"},
		{"depends_on", "vm", "fantome"}, // CI inconnu ou retiré : ignoré
	}
	return s, rels, infos
}

// depends_on, hosts, installed_on et located_in, dans le sens de l'analyse d'impact.
func TestSimulateDependency(t *testing.T) {
	s, rels, infos := depScene()
	r := simulate(s, rels, infos, offDevices("srv"))
	expectLoss(t, r, "srv", ReasonCut, "SRV")
	expectLoss(t, r, "vm", ReasonDependency, "SRV")
	expectLoss(t, r, "app", ReasonDependency, "VM-WEB")
	expectLoss(t, r, "svc", ReasonDependency, "nginx")
	expectKept(t, r, "rack", "db", "sw", "chassis", "lame")

	// Services et applications à part, sans répétition dans lost.
	ids := func(l []SimulationLoss) []string {
		out := []string{}
		for _, x := range l {
			out = append(out, x.ID)
		}
		return out
	}
	if got := ids(r.Services); !slices.Equal(got, []string{"svc", "app"}) {
		t.Errorf("services (criticité puis nom) : %v", got)
	}
	if got := ids(r.Lost); !slices.Equal(got, []string{"srv", "vm"}) {
		t.Errorf("perdus : %v", got)
	}

	// located_in : couper l'appareil ne touche que ce qui est DANS lui.
	r = simulate(s, rels, infos, offDevices("chassis"))
	expectLoss(t, r, "lame", ReasonDependency, "CHASSIS")
	r = simulate(s, rels, infos, offDevices("lame"))
	expectKept(t, r, "chassis")
}

// Un simple isolement réseau ne propage pas.
func TestSimulateNetworkDoesNotPropagate(t *testing.T) {
	s, rels, infos := depScene()
	r := simulate(s, rels, infos, offDevices("sw"))
	expectLoss(t, r, "srv", ReasonNetwork, "SW")
	expectKept(t, r, "vm", "app", "svc")
}

// Une perte d'alimentation propage comme une coupure.
func TestSimulatePowerPropagates(t *testing.T) {
	s, rels, infos := depScene()
	s.Devices = append(s.Devices, sdev("pdu", "peripheral", "", FormPDU))
	s.Cables = append(s.Cables, spow("p1", "pdu", "srv"))
	r := simulate(s, rels, infos, offDevices("pdu"))
	expectLoss(t, r, "srv", ReasonPower, "PDU")
	expectLoss(t, r, "svc", ReasonDependency, "")
}

// ---------- Boucles ----------

func TestSimulateLoops(t *testing.T) {
	// Relations en cycle : le parcours se termine.
	s, rels, infos := depScene()
	rels = append(rels, Relation{"depends_on", "app", "svc"}, Relation{"hosts", "vm", "srv"})
	r := simulate(s, rels, infos, offDevices("srv"))
	expectLoss(t, r, "svc", ReasonDependency, "")
	expectLoss(t, r, "srv", ReasonCut, "")

	// Boucle d'alimentation sans source extérieure : éteinte avant comme après,
	// donc pas perdue ; signalée.
	ups := sdev("ups", "peripheral", "onduleur", FormUPS)
	ups.BatteryWh = ip(100)
	p := Scene{
		Devices: []Device{sdev("a", "peripheral", "", FormPDU), sdev("b", "peripheral", "", FormPDU), sdev("c", "server", "", FormServer),
			ups, sdev("d", "peripheral", "", FormPDU), sdev("e", "peripheral", "", FormPDU)},
		Cables: []Cable{spow("p1", "a", "b"), spow("p2", "b", "a"), spow("p3", "b", "c"),
			// Boucle derrière un onduleur : elle tient sur batterie.
			spow("p4", "ups", "d"), spow("p5", "d", "e"), spow("p6", "e", "d")},
	}
	r = simulate(p, nil, nil, SimulationInput{Mains: true})
	expectKept(t, r, "a", "b", "c", "d", "e")
	if !warned(r, "Boucle d'alimentation déclarée entre") || !warned(r, "D, E") {
		t.Errorf("boucle non signalée : %q", r.Warnings)
	}
	upsOf(t, r, "ups")
	r = simulate(p, nil, nil, offDevices("ups"))
	expectLoss(t, r, "d", ReasonPower, "UPS")
	expectLoss(t, r, "e", ReasonPower, "D")
}

// ---------- Ordre ----------

func TestSimulateOrder(t *testing.T) {
	mk := func(id, crit string) Device {
		d := sdev(id, "workstation", "", FormTower)
		d.Criticality = crit
		return d
	}
	s := Scene{Devices: []Device{sdev("pdu", "peripheral", "", FormPDU), mk("zeta", "critical"), mk("alpha", "low"), mk("beta", "critical"), mk("gamma", "")}}
	for _, id := range []string{"zeta", "alpha", "beta", "gamma"} {
		s.Cables = append(s.Cables, spow("p-"+id, "pdu", id))
	}
	r := simulate(s, nil, nil, offDevices("pdu"))
	var got []string
	for _, l := range r.Lost {
		got = append(got, l.ID)
	}
	if want := []string{"beta", "zeta", "pdu", "alpha", "gamma"}; !slices.Equal(got, want) {
		t.Errorf("ordre %v, attendu %v", got, want)
	}
	// Même résultat d'un appel à l'autre.
	for range 5 {
		b1, _ := json.Marshal(r)
		b2, _ := json.Marshal(simulate(s, nil, nil, offDevices("pdu")))
		if string(b1) != string(b2) {
			t.Fatal("résultat instable")
		}
	}
}
