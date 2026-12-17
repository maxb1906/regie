package audit

import (
	"testing"
	"time"
)

// Toute modification d'un champ d'une entrée doit changer son empreinte,
// et l'empreinte dépend de l'entrée précédente (chaînage).
func TestComputeHashCoversEveryField(t *testing.T) {
	ts := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	base := computeHash(Genesis, ts, "alice", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":1}`))
	variants := map[string]string{
		"précédent":  computeHash("ff"+Genesis[2:], ts, "alice", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":1}`)),
		"date":       computeHash(Genesis, ts.Add(time.Nanosecond), "alice", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":1}`)),
		"auteur":     computeHash(Genesis, ts, "bob", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":1}`)),
		"adresse":    computeHash(Genesis, ts, "alice", "10.0.0.2", "script.run", "PC-01", "m1", []byte(`{"a":1}`)),
		"action":     computeHash(Genesis, ts, "alice", "10.0.0.1", "script.save", "PC-01", "m1", []byte(`{"a":1}`)),
		"cible":      computeHash(Genesis, ts, "alice", "10.0.0.1", "script.run", "PC-02", "m1", []byte(`{"a":1}`)),
		"machine":    computeHash(Genesis, ts, "alice", "10.0.0.1", "script.run", "PC-01", "m2", []byte(`{"a":1}`)),
		"détail":     computeHash(Genesis, ts, "alice", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":2}`)),
		"séparateur": computeHash(Genesis, ts, "alice|10.0.0.1", "", "script.run", "PC-01", "m1", []byte(`{"a":1}`)),
	}
	for name, h := range variants {
		if h == base {
			t.Errorf("changer « %s » ne change pas l'empreinte", name)
		}
	}
	if computeHash(Genesis, ts.In(time.FixedZone("x", 3600)), "alice", "10.0.0.1", "script.run", "PC-01", "m1", []byte(`{"a":1}`)) != base {
		t.Error("l'empreinte ne doit pas dépendre du fuseau horaire de lecture")
	}
}
