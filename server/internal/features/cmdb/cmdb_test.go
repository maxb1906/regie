package cmdb

import "testing"

func TestNormMAC(t *testing.T) {
	cases := map[string]string{
		"AA-BB-CC-DD-EE-FF": "aa:bb:cc:dd:ee:ff",
		"aabb.ccdd.eeff":    "aa:bb:cc:dd:ee:ff",
		"00:00:00:00:00:00": "",
		"zz:bb:cc:dd:ee:ff": "",
		"":                  "",
	}
	for in, want := range cases {
		if got := NormMAC(in); got != want {
			t.Errorf("NormMAC(%q) = %q, attendu %q", in, got, want)
		}
	}
}

func TestUsableSerial(t *testing.T) {
	for _, s := range []string{"To be filled by O.E.M.", "Default string", "0", "", "VMware-56 4d"} {
		if usableSerial(s) {
			t.Errorf("%q ne devrait pas servir de clé", s)
		}
	}
	if !usableSerial("5CG1234XYZ") {
		t.Error("numéro de série valide refusé")
	}
}

func TestComputeImpact(t *testing.T) {
	// Le service « Compta » dépend de l'application, hébergée par le serveur, situé dans la baie.
	var edges []edge
	add := func(typ, src, dst string) {
		if from, to, label, ok := impactEdges(typ, src, dst); ok {
			edges = append(edges, edge{from, to, label})
		}
	}
	add("depends_on", "compta", "app")
	add("hosts", "srv", "app")
	add("located_in", "srv", "baie")
	add("connected_to", "srv", "switch") // pas de propagation
	got := ComputeImpact([]string{"baie"}, edges, 8)
	for id, depth := range map[string]int{"baie": 0, "srv": 1, "app": 2, "compta": 3} {
		if got[id].Depth != depth {
			t.Errorf("%s : profondeur %d, attendu %d", id, got[id].Depth, depth)
		}
	}
	if _, ok := got["switch"]; ok {
		t.Error("une connexion réseau ne doit pas propager l'impact")
	}
	if got := ComputeImpact([]string{"baie"}, edges, 1); len(got) != 2 {
		t.Errorf("profondeur max non respectée : %v", got)
	}
}

func TestSoftwarePattern(t *testing.T) {
	if got := SoftwarePattern("Microsoft Office*"); got != "Microsoft Office%" {
		t.Error(got)
	}
	if got := SoftwarePattern("7-Zip"); got != "%7-Zip%" {
		t.Error(got)
	}
	if got := SoftwarePattern("100%_x"); got != `%100\%\_x%` {
		t.Error(got)
	}
}

func TestInheritAttrs(t *testing.T) {
	network := Class{Label: "Équipement réseau", Fields: []Field{
		{Key: "device_type", Type: "select", Options: []string{"switch", "routeur", "autre"}},
		{Key: "firmware", Type: "text"},
	}}
	kept, dropped := inheritAttrs(network, map[string]any{"device_type": "NAS", "firmware": "1.2", "cpu": "x"})
	if len(kept) != 1 || kept["firmware"] != "1.2" {
		t.Errorf("gardés : %v", kept)
	}
	if len(dropped) != 2 || dropped[0] != "cpu" || dropped[1] != "device_type" {
		t.Errorf("abandonnés : %v", dropped)
	}
	if kept, _ := inheritAttrs(network, map[string]any{"device_type": "autre"}); kept["device_type"] != "autre" {
		t.Errorf("un type commun aux deux classes doit rester : %v", kept)
	}
}

func TestDeviceClass(t *testing.T) {
	for _, c := range []struct{ typ, descr, cls, dev string }{
		{"unknown", "", "", ""},
		{"linux", "", "server", ""},
		{"network", "RouterOS CCR", "network", "routeur"},
		{"nas", "", "server", "NAS"},
		{"printer", "", "peripheral", "imprimante"},
		{"windows", "", "workstation", ""},
	} {
		if cls, dev := DeviceClass(c.typ, c.descr); cls != c.cls || dev != c.dev {
			t.Errorf("DeviceClass(%q, %q) = %q, %q", c.typ, c.descr, cls, dev)
		}
	}
}

func TestKindLabel(t *testing.T) {
	for _, c := range [][3]string{
		{"Serveur", "NAS", "NAS"}, {"Serveur", "", "Serveur"}, {"Périphérique", "autre", "Périphérique"},
		{"Périphérique", "écran", "Écran"}, {"Poste de travail", "portable", "PC portable"}, {"Équipement réseau", "modem/ONT", "Modem/ONT"},
	} {
		if got := KindLabel(c[0], c[1]); got != c[2] {
			t.Errorf("KindLabel(%q, %q) = %q, attendu %q", c[0], c[1], got, c[2])
		}
	}
}
