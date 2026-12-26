package cmdb

import "testing"

func TestConnectedToLabels(t *testing.T) {
	if got := RelationTypes["connected_to"]; got != [2]string{"branché sur", "alimente en réseau"} {
		t.Errorf("libellés : %v", got)
	}
}

func TestReverseDuplicate(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b [2]string
		want bool
	}{
		{"mêmes ports une fois échangés", [2]string{"eth0", "Gi1"}, [2]string{"Gi1", "eth0"}, true},
		{"aucun port", [2]string{}, [2]string{}, true},
		{"premier sans port", [2]string{}, [2]string{"Gi1", "eth0"}, true},
		{"second sans port", [2]string{"eth0", "Gi1"}, [2]string{}, true},
		{"deux câbles", [2]string{"eth0", "Gi1"}, [2]string{"Gi2", "eth1"}, false},
		{"ports non échangés", [2]string{"eth0", "Gi1"}, [2]string{"eth0", "Gi1"}, false},
		{"un seul port connu", [2]string{"eth0", ""}, [2]string{"Gi1", "eth0"}, false},
	} {
		if got := reverseDuplicate(c.a, c.b); got != c.want {
			t.Errorf("%s : %v, attendu %v", c.name, got, c.want)
		}
	}
}

func TestReversedPairs(t *testing.T) {
	list := []connection{ // du plus ancien au plus récent
		{id: "vide", source: "a", target: "b"},
		{id: "ports", source: "b", target: "a", ports: [2]string{"1", "2"}},
		{id: "miroir", source: "a", target: "b", ports: [2]string{"2", "1"}},
		{id: "autre", source: "a", target: "c"},
	}
	// Les ports identiques d'abord (« ports » reste, plus ancien), puis le lien sans port s'efface.
	got := reversedPairs(list)
	if len(got) != 2 || got[0] != [2]int{1, 2} || got[1] != [2]int{1, 0} {
		t.Errorf("paires : %v", got)
	}
	two := []connection{
		{id: "x", source: "a", target: "b", ports: [2]string{"1", "2"}},
		{id: "y", source: "b", target: "a", ports: [2]string{"3", "4"}},
	}
	if got := reversedPairs(two); len(got) != 0 {
		t.Errorf("deux câbles différents doivent rester : %v", got)
	}
}
