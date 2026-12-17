package patch

import (
	"testing"
	"time"
)

func ptr(s string) *string { return &s }

func TestDecidePriority(t *testing.T) {
	list := []approval{
		{Scope: "category", Value: "security", Decision: "approved"},
		{Scope: "category", Value: "driver", Decision: "declined"},
		{Scope: "patch", Value: "KB1", Decision: "declined"},
		{Scope: "patch", Value: "KB2", GroupID: ptr("g1"), Decision: "approved"},
		{Scope: "category", Value: "security", GroupID: ptr("g2"), Decision: "declined"},
	}
	cases := []struct {
		patch, cat, group, want string
	}{
		{"KB9", "security", "", "approved"},   // catégorie globale
		{"KB1", "security", "", "declined"},   // patch global prime sur catégorie
		{"KB2", "driver", "g1", "approved"},   // patch de groupe prime sur tout
		{"KB2", "driver", "g3", "declined"},   // autre groupe : catégorie globale
		{"KB9", "security", "g2", "declined"}, // catégorie de groupe prime sur globale
		{"KB9", "feature", "", ""},            // non décidé
	}
	for _, c := range cases {
		if got := Decide(list, c.patch, c.cat, c.group); got != c.want {
			t.Errorf("Decide(%s,%s,%s) = %q, attendu %q", c.patch, c.cat, c.group, got, c.want)
		}
	}
}

func TestWindowDue(t *testing.T) {
	loc := time.Local
	mon := time.Date(2026, 12, 14, 22, 3, 0, 0, loc) // lundi
	mw := window{Enabled: true, Days: []int32{1}, StartTime: "22:00"}
	if !WindowDue(mw, mon) {
		t.Fatal("la fenêtre devrait démarrer")
	}
	if WindowDue(mw, mon.Add(-10*time.Minute)) {
		t.Fatal("trop tôt")
	}
	if WindowDue(mw, mon.Add(20*time.Minute)) {
		t.Fatal("trop tard")
	}
	last := mon.Add(-time.Minute)
	mw.LastRun = &last
	if WindowDue(mw, mon) {
		t.Fatal("déjà lancée")
	}
	mw.LastRun = nil
	if WindowDue(mw, mon.AddDate(0, 0, 1)) {
		t.Fatal("mardi non autorisé")
	}
	mw.Enabled = false
	if WindowDue(mw, mon) {
		t.Fatal("désactivée")
	}
}
