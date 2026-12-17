package vuln

import (
	"os"
	"testing"
)

// testdata/msrc-sample.json : extrait réel du document MSRC 2026-Nov (trois CVE).
func TestParseCVRF(t *testing.T) {
	f, err := os.Open("testdata/msrc-sample.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := ParseCVRF(f)
	if err != nil {
		t.Fatal(err)
	}
	byKB := map[string][]KBCVE{}
	for _, x := range got {
		byKB[x.KB] = append(byKB[x.KB], x)
	}
	// CVE-2026-100223 : KB5131291 et KB5131085 ; CVE-2026-102200 : KB5131085 et KB5131096.
	if len(byKB["5131085"]) != 2 || len(byKB["5131291"]) != 1 || len(byKB["5131096"]) != 1 {
		t.Fatalf("KB → CVE : %+v", byKB)
	}
	for _, x := range got {
		if x.CVE == "CVE-2026-100204" {
			t.Fatal("une CVE sans KB (Store, Azure Linux) ne doit pas produire de ligne")
		}
		if x.CVE == "CVE-2026-100223" && (x.Score != 7.8 || x.Severity != "high" || x.Title == "") {
			t.Fatalf("score ou gravité : %+v", x)
		}
	}
}

func TestMSRCSeverity(t *testing.T) {
	for in, want := range map[string]string{"Critical": "critical", "Important": "high", "Moderate": "medium", "Low": "low", "": ""} {
		if got := msrcSeverity(in); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}
