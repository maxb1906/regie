package vuln

import (
	"strings"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2", "1.2.0", 0},
		{"4.10", "4.9", 1},
		{"24.001.20604", "24.001.20615", -1},
		{"133.0.3", "133.0", 1},
		{"1.0rc1", "1.0", -1},
		{"1.0", "1.0rc1", 1},
		{"2.47.1.windows.1", "2.47.1", 1},
		{"10.0.26100", "10.0.26100", 0},
		{"99999999999999999999.1", "99999999999999999999.2", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, attendu %d", c.a, c.b, got, c.want)
		}
	}
}

func TestMatchCPE(t *testing.T) {
	cases := []struct {
		m    CPEMatch
		v    string
		want bool
	}{
		{CPEMatch{Version: "*", EndExcl: "24.08"}, "24.07", true},
		{CPEMatch{Version: "*", EndExcl: "24.08"}, "24.08", false},
		{CPEMatch{Version: "*", EndIncl: "24.08"}, "24.08", true},
		{CPEMatch{Version: "*", StartIncl: "23.00", EndExcl: "24.08"}, "22.01", false},
		{CPEMatch{Version: "*", StartExcl: "23.00", EndExcl: "24.08"}, "23.00", false},
		{CPEMatch{Version: "*", StartExcl: "23.00", EndExcl: "24.08"}, "23.01", true},
		{CPEMatch{Version: "4.42"}, "4.42", true},
		{CPEMatch{Version: "4.42"}, "4.43", false},
		{CPEMatch{Version: "*"}, "4.43", false}, // aucune borne : écarté
		{CPEMatch{Version: "-"}, "4.43", false},
		{CPEMatch{Version: "*", EndExcl: "5"}, "", false},
	}
	for i, c := range cases {
		if got := MatchCPE(c.m, c.v); got != c.want {
			t.Errorf("cas %d : MatchCPE(%+v, %q) = %v", i, c.m, c.v, got)
		}
	}
}

func TestParseNVD(t *testing.T) {
	const page = `{"resultsPerPage":2,"startIndex":0,"totalResults":2,"vulnerabilities":[
	{"cve":{"id":"CVE-2024-11477","vulnStatus":"Analyzed","descriptions":[{"lang":"en","value":"7-Zip Zstandard integer underflow"}],
	 "metrics":{"cvssMetricV31":[{"type":"Secondary","cvssData":{"baseScore":7.8}}]},
	 "configurations":[{"nodes":[{"operator":"OR","negate":false,"cpeMatch":[
	   {"vulnerable":true,"criteria":"cpe:2.3:a:7-zip:7-zip:*:*:*:*:*:*:*:*","versionEndExcluding":"24.07"},
	   {"vulnerable":true,"criteria":"cpe:2.3:a:7-zip:7-zip:4.43:beta:*:*:*:*:*:*"},
	   {"vulnerable":true,"criteria":"cpe:2.3:a:other:7-zip:*:*:*:*:*:*:*:*","versionEndExcluding":"9"}]}]}]}},
	{"cve":{"id":"CVE-2000-0001","vulnStatus":"Rejected","descriptions":[],"metrics":{},"configurations":[]}}]}`
	got, total, err := parseNVD(strings.NewReader(page), "7-zip:7-zip")
	if err != nil || total != 2 {
		t.Fatal(err, total)
	}
	if len(got) != 1 || got[0].CVE != "CVE-2024-11477" || got[0].Score != 7.8 || len(got[0].Matches) != 1 || got[0].Matches[0].EndExcl != "24.07" {
		t.Fatalf("%+v", got)
	}
}

func TestMatchRule(t *testing.T) {
	rules := compileRules(DefaultCPERules)
	cases := map[string]string{
		"Mozilla Firefox (x64 fr)":     "mozilla:firefox",
		"Mozilla Firefox ESR (x64 fr)": "mozilla:firefox_esr",
		"7-Zip 24.08 (x64)":            "7-zip:7-zip",
		"Notepad++ (64-bit x64)":       "notepad-plus-plus:notepad\\+\\+",
		"Git":                          "git-scm:git",
		"GitHub Desktop":               "",
	}
	for name, want := range cases {
		r, ok := MatchRule(rules, name)
		if (want == "") == ok || r.CPE != want {
			t.Errorf("%q → %q (%v), attendu %q", name, r.CPE, ok, want)
		}
	}
}

func TestPriority(t *testing.T) {
	kev := Priority(CVEPriority{KEV: true, EPSS: 0.01, Score: 5})
	epss := Priority(CVEPriority{EPSS: 0.5, Score: 9.8})
	cvss := Priority(CVEPriority{EPSS: 0.02, Score: 10})
	unknown := Priority(CVEPriority{EPSS: -1, Score: -1})
	if !(kev > epss && epss > cvss && cvss > unknown) {
		t.Fatalf("ordre KEV > EPSS > CVSS non respecté : %d %d %d %d", kev, epss, cvss, unknown)
	}
}

func TestExceptionExpired(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	if !ExceptionActive(now.Add(time.Hour), now) {
		t.Fatal("exception à échéance future : active")
	}
	if ExceptionActive(now, now) || ExceptionActive(now.Add(-time.Hour), now) {
		t.Fatal("exception échue : la vulnérabilité doit réapparaître")
	}
}

func TestParseEPSS(t *testing.T) {
	const csv = "#model_version:v2026.06.15,score_date:2026-12-17T12:00:21Z\ncve,epss,percentile\nCVE-1999-0001,0.04753,0.92289\nCVE-2024-11477,0.31,0.97\nbad,line\n"
	got := map[string]float64{}
	if err := ParseEPSS(strings.NewReader(csv), func(c string, e, _ float64) error { got[c] = e; return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["CVE-2024-11477"] != 0.31 {
		t.Fatalf("%v", got)
	}
}
