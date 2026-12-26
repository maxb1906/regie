package topology

import (
	"slices"
	"testing"
)

func TestLinkUpstream(t *testing.T) {
	for _, c := range []struct {
		name           string
		side           string
		relation, rank int
		upstream       string
		verify         bool
	}{
		{"choix à la main, contre tout le reste", "a", 1, 1, "source", false},
		{"choix à la main, cible", "b", -1, -1, "target", false},
		{"relation avant le rang", "", -1, 1, "source", false},
		{"relation, cible", "", 1, -1, "target", false},
		{"rang, source", "", 0, -1, "source", false},
		{"rang, cible", "", 0, 1, "target", false},
		{"rien", "", 0, 0, "target", true},
	} {
		if up, verify := linkUpstream(c.side, c.relation, c.rank); up != c.upstream || verify != c.verify {
			t.Errorf("%s : %s, %v", c.name, up, verify)
		}
	}
}

func TestAttachGuests(t *testing.T) {
	tree := func(ids ...string) map[string]*Node {
		m := map[string]*Node{}
		for _, id := range ids {
			m[id] = &Node{ID: id}
		}
		return m
	}
	m := tree("pve", "vm", "ct", "off", "x")
	m["x"].Parent = "main"
	attachGuests(m, []hosting{{"vm", "ct"}, {"pve", "vm"}, {"off", "vm"}, {"pve", "x"}, {"pve", "absent"}, {"absent", "ct"}})
	if m["ct"].Parent != "vm" || m["vm"].Parent != "pve" || m["x"].Parent != "main" || m["pve"].Parent != "" {
		t.Errorf("parents : ct=%q vm=%q x=%q pve=%q", m["ct"].Parent, m["vm"].Parent, m["x"].Parent, m["pve"].Parent)
	}

	// Une boucle ne crée pas de cadres qui se contiennent l'un l'autre.
	m = tree("a", "b", "c")
	attachGuests(m, []hosting{{"a", "b"}, {"b", "c"}, {"c", "a"}, {"a", "a"}})
	if m["b"].Parent != "a" || m["c"].Parent != "b" || m["a"].Parent != "" {
		t.Errorf("boucle : a=%q b=%q c=%q", m["a"].Parent, m["b"].Parent, m["c"].Parent)
	}

	// Pas plus de maxNestedHosts cadres imbriqués, quel que soit l'ordre des relations.
	ids := []string{"0", "1", "2", "3", "4", "5", "6"}
	chain := []hosting{}
	for i := 1; i < len(ids); i++ {
		chain = append(chain, hosting{ids[i-1], ids[i]})
	}
	for range 2 {
		m = tree(ids...)
		attachGuests(m, chain)
		for _, id := range ids {
			depth := 0
			for cur := m[id].Parent; cur != ""; cur = m[cur].Parent {
				depth++
			}
			if depth > maxNestedHosts {
				t.Errorf("%s : %d cadres imbriqués", id, depth)
			}
		}
		slices.Reverse(chain)
	}
}

func TestLocatedInIsNeverDrawn(t *testing.T) {
	for kind, types := range drawnRelations {
		if slices.Contains(types, "located_in") {
			t.Errorf("%s : « situé dans » est tracé", kind)
		}
	}
	for _, typ := range []string{"depends_on", "installed_on"} {
		if !slices.Contains(drawnRelations["physical"], typ) || slices.Contains(physicalRelations, typ) {
			t.Errorf("physique : %s se trace sans amener de CI", typ)
		}
	}
}
