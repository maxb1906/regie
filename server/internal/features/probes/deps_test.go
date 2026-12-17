package probes

import (
	"strings"
	"testing"
)

func TestSuppressed(t *testing.T) {
	if s := Decide(true, []Parent{{Kind: "probe", Name: "switch", Down: true}}); !s.Maintenance || s.MaskedBy != "" {
		t.Fatalf("maintenance prioritaire : %+v", s)
	}
	if s := Decide(false, []Parent{{Kind: "probe", Name: "switch", Down: false}}); s.Maintenance || s.MaskedBy != "" {
		t.Fatalf("parent en service : %+v", s)
	}
	s := Decide(false, []Parent{{Kind: "probe", Name: "switch-étage", Down: true}, {Kind: "machine", Name: "srv-01", Down: true}, {Kind: "machine", Name: "ok", Down: false}})
	if s.Maintenance || !strings.Contains(s.MaskedBy, "sonde switch-étage") || !strings.Contains(s.MaskedBy, "machine srv-01") || strings.Contains(s.MaskedBy, "ok") {
		t.Fatalf("parents en panne : %+v", s)
	}
}

func TestWouldCycle(t *testing.T) {
	edges := map[string][]string{"machine:a": {"probe:p"}, "probe:p": {"machine:b"}}
	if !WouldCycle(edges, "machine:b", "machine:a") {
		t.Fatal("b → a → p → b : boucle attendue")
	}
	if WouldCycle(edges, "machine:c", "machine:a") {
		t.Fatal("c → a : pas de boucle")
	}
}

func TestValidate(t *testing.T) {
	bad := []probeInput{
		{Name: "", Kind: "ping", Target: "x"},
		{Name: "a", Kind: "smtp", Target: "x"},
		{Name: "a", Kind: "tcp", Target: "x", Port: 0},
		{Name: "a", Kind: "http", Target: "intranet.local"},
		{Name: "a", Kind: "ping", Target: "10.0.0.1/24"},
		{Name: "a", Kind: "ping", Target: "x", IntervalSeconds: 10},
		{Name: "a", Kind: "snmp_if", Target: "x", Params: Params{IfIndex: 1}},
	}
	for i, in := range bad {
		if in.Validate() == nil {
			t.Errorf("cas %d accepté à tort : %+v", i, in)
		}
	}
	ok := probeInput{Name: " Site ", Kind: "tls", Target: "regie.example"}
	if err := ok.Validate(); err != nil || ok.Port != 443 || ok.Params.WarnDays != 14 || ok.IntervalSeconds != 60 || ok.FailuresToAlert != 3 || ok.Name != "Site" {
		t.Fatalf("valeurs par défaut : %v %+v", err, ok)
	}
}
