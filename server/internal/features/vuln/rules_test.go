package vuln

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestEcosystem(t *testing.T) {
	for _, c := range []struct{ name, ver, want string }{
		{"Debian GNU/Linux 13 (trixie)", "13", "Debian:13"},
		{"Debian GNU/Linux 12 (bookworm)", "12", "Debian:12"},
		{"Debian GNU/Linux trixie/sid", "", ""},
		{"Ubuntu 24.04.1 LTS", "24.04", "Ubuntu:24.04:LTS"},
		{"Ubuntu 24.10", "24.10", "Ubuntu:24.10"},
		{"Rocky Linux 9.4 (Blue Onyx)", "9.4", "Rocky Linux:9"},
		{"AlmaLinux 9.4 (Seafoam Ocelot)", "9.4", "AlmaLinux:9"},
		{"Arch Linux", "", ""},
		{"Fedora Linux 40", "40", ""},
	} {
		if got := Ecosystem(c.name, c.ver); got != c.want {
			t.Errorf("Ecosystem(%q,%q) = %q, attendu %q", c.name, c.ver, got, c.want)
		}
	}
}

func TestCVSS3(t *testing.T) {
	for v, want := range map[string]float64{
		"CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:H/I:H/A:H": 8.1, // CVE-2024-6387
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H": 9.8,
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:C/C:H/I:H/A:H": 10,
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:R/S:C/C:L/I:L/A:N": 6.1,
		"CVSS:3.0/AV:L/AC:L/PR:L/UI:N/S:U/C:H/I:N/A:N": 5.5,
		"CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:C/C:H/I:N/A:N": 6.8,
		"CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:N/I:N/A:N": 0,
	} {
		got, ok := CVSS3(v)
		if !ok || got != want {
			t.Errorf("CVSS3(%s) = %v,%v ; attendu %v", v, got, ok, want)
		}
	}
	for _, bad := range []string{"", "CVSS:2.0/AV:N", "CVSS:3.1/AV:X/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", "CVSS:4.0/AV:N/AC:L/AT:N/PR:H/UI:N/VC:L/VI:L/VA:N/SC:N/SI:N/SA:N"} {
		if _, ok := CVSS3(bad); ok {
			t.Errorf("CVSS3(%q) aurait dû échouer", bad)
		}
	}
}

func TestScoreLevels(t *testing.T) {
	if s, l := Score([]Severity{{"CVSS_V3", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H"}}); s != 9.8 || l != "critical" {
		t.Errorf("CVSS v3 : %v %q", s, l)
	}
	if s, l := Score([]Severity{{"Ubuntu", "medium"}}); s != -1 || l != "medium" {
		t.Errorf("priorité Ubuntu : %v %q", s, l)
	}
	if s, l := Score(nil); s != -1 || l != "" {
		t.Errorf("sans sévérité : %v %q", s, l)
	}
}

// Forme réelle d'une fiche Debian (DEBIAN-CVE-2024-6387, osv.dev).
const debianRecord = `{
  "id": "DEBIAN-CVE-2024-6387", "modified": "2026-12-01T00:00:00Z",
  "details": "A security regression in OpenSSH's server (sshd).\nSecond line.",
  "upstream": ["CVE-2024-6387"],
  "severity": [{"type": "CVSS_V3", "score": "CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:H/I:H/A:H"}],
  "affected": [
    {"package": {"name": "openssh", "ecosystem": "Debian:12"}, "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "0"}, {"fixed": "1:9.2p1-2+deb12u3"}]}]},
    {"package": {"name": "openssh", "ecosystem": "Debian:13"}, "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "0"}, {"fixed": "1:9.7p1-7"}]}]},
    {"package": {"name": "openssh", "ecosystem": "Debian:14"}, "ranges": [{"type": "ECOSYSTEM", "events": [{"introduced": "0"}]}]}
  ]
}`

func TestRecord(t *testing.T) {
	var r Record
	if err := json.Unmarshal([]byte(debianRecord), &r); err != nil {
		t.Fatal(err)
	}
	if got := r.CVEs(); !reflect.DeepEqual(got, []string{"CVE-2024-6387"}) {
		t.Errorf("CVEs = %v", got)
	}
	if f, _ := r.Fixed("Debian:12", "openssh"); f != "1:9.2p1-2+deb12u3" {
		t.Errorf("Debian:12 fixed = %q", f)
	}
	if f, _ := r.Fixed("Debian:13", "openssh"); f != "1:9.7p1-7" {
		t.Errorf("Debian:13 fixed = %q", f)
	}
	if f, _ := r.Fixed("Debian:14", "openssh"); f != "" {
		t.Errorf("Debian:14 sans correctif, obtenu %q", f)
	}
	if f, _ := r.Fixed("Debian:13", "openssl"); f != "" {
		t.Errorf("autre paquet : %q", f)
	}
	if r.Title() != "A security regression in OpenSSH's server (sshd)." {
		t.Errorf("Title = %q", r.Title())
	}
	if got := (Record{Details: "Issue summary: Calling the OpenSSL API function.\nImpact summary: x"}).Title(); got != "Calling the OpenSSL API function." {
		t.Errorf("préfixe OpenSSL : %q", got)
	}
	if (Record{ID: "DSA-5724-1"}).CVEs()[0] != "DSA-5724-1" {
		t.Error("une fiche sans CVE garde son identifiant")
	}
	multi := Record{ID: "DSA-1", Aliases: []string{"CVE-2024-2000", "CVE-2024-10000", "CVE-2024-2000"}}
	if got := multi.CVEs(); !reflect.DeepEqual(got, []string{"CVE-2024-10000", "CVE-2024-2000"}) {
		t.Errorf("alias : %v", got)
	}
	plain := Record{Affected: r.Affected}
	plain.Affected[0].Package.Ecosystem = "Debian"
	if f, _ := plain.Fixed("Debian:12", "openssh"); f != "1:9.2p1-2+deb12u3" {
		t.Errorf("écosystème sans version : %q", f)
	}
}

func TestMachinePackages(t *testing.T) {
	inv := `{"os":{"family":"linux","name":"Debian GNU/Linux 13 (trixie)","version":"13"},"software":[
		{"name":"openssh-server","version":"1:9.7p1-6","source":"dpkg","source_name":"openssh","source_version":"1:9.7p1-6"},
		{"name":"openssh-client","version":"1:9.7p1-6","source":"dpkg","source_name":"openssh","source_version":"1:9.7p1-6"},
		{"name":"bash","version":"5.2.37-1","source":"dpkg"},
		{"name":"firefox","version":"130","source":"snap"}]}`
	got := MachinePackages(json.RawMessage(inv))
	want := []PackageKey{{"Debian:13", "openssh", "1:9.7p1-6"}, {"Debian:13", "bash", "5.2.37-1"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MachinePackages = %v", got)
	}
	if MachinePackages(json.RawMessage(`{"os":{"family":"windows","name":"Windows 11","version":"10.0"}}`)) != nil {
		t.Error("Windows ne doit rien donner")
	}
	if MachinePackages(json.RawMessage(`pas du json`)) != nil {
		t.Error("inventaire illisible")
	}
}
