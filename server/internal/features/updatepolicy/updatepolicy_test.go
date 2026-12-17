package updatepolicy

import (
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	cases := []struct {
		name                   string
		hasPrev, waved, missed bool
		tally                  Tally
		pct                    int
		want                   bool
	}{
		{"premier anneau", false, false, false, Tally{}, 90, true},
		{"anneau précédent pas concerné", true, false, false, Tally{}, 90, true},
		{"anneau précédent en attente", true, false, true, Tally{}, 90, false},
		{"vague sans résultat", true, true, true, Tally{}, 90, false},
		{"taux atteint", true, true, false, Tally{OK: 9, Failed: 1}, 90, true},
		{"taux insuffisant", true, true, false, Tally{OK: 8, Failed: 2}, 90, false},
		{"seuil nul", true, true, false, Tally{OK: 0, Failed: 3}, 0, true},
	}
	for _, c := range cases {
		if got := Gate(c.hasPrev, c.waved, c.missed, c.tally, c.pct); got != c.want {
			t.Errorf("%s : %v, attendu %v", c.name, got, c.want)
		}
	}
}

func TestEligible(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	ring := Ring{AutoCategories: []string{"security", "thirdparty"}, DelayDays: 3}
	if Eligible("feature", now.AddDate(0, 0, -10), now, ring, true) {
		t.Error("catégorie hors anneau acceptée")
	}
	if Eligible("security", now.AddDate(0, 0, -2), now, ring, true) {
		t.Error("délai non respecté")
	}
	if !Eligible("security", now.AddDate(0, 0, -3), now, ring, false) {
		t.Error("patch de sécurité refusé")
	}
	if Eligible("thirdparty", now.AddDate(0, 0, -5), now, ring, false) {
		t.Error("application tierce non suivie acceptée")
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.10", "1.9", 1}, {"1.2.0", "1.2", 1}, {"A12", "A9", 1}, {"15.0(2)SE11", "15.0(2)SE9", 1},
		{"2.1", "2.1", 0}, {"1.0b", "1.0", -1}, {"1.21.0", "1.22.0", -1}, {"V2.0.1", "v2.0.1", 0},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, attendu %d", c.a, c.b, got, c.want)
		}
	}
}

func TestMatchPattern(t *testing.T) {
	if !MatchPattern("Dell*", "Dell Inc.") || !MatchPattern("*", "x") || MatchPattern("HP*", "Dell Inc.") || !MatchPattern("latitude 54?0", "Latitude 54?0") {
		t.Error("motifs mal interprétés")
	}
}

func TestNextWindow(t *testing.T) {
	loc := time.UTC
	now := time.Date(2026, 12, 17, 23, 0, 0, 0, loc) // jeudi 23 h
	got := NextWindow([]int32{2, 4}, "22:00", now)   // mardi, jeudi
	want := time.Date(2026, 12, 22, 22, 0, 0, 0, loc)
	if !got.Equal(want) {
		t.Errorf("NextWindow = %v, attendu %v", got, want)
	}
}
