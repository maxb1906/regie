package oemupdate

import "testing"

func TestParseDCUReport(t *testing.T) {
	report := `<?xml version="1.0" encoding="utf-8"?>
<updates>
  <update>
    <name>Dell Latitude 5440 System BIOS</name>
    <version>1.12.1</version>
    <date>2024-05-14</date>
    <urgency>Urgent</urgency>
    <type>BIOS</type>
    <category>BIOS</category>
    <file>https://downloads.dell.com/FOLDER/Latitude_5440_1.12.1.exe</file>
    <bytes>45321480</bytes>
  </update>
  <update>
    <name>Intel UHD Graphics Driver</name>
    <version>31.0.101.4502</version>
    <urgency>Recommended</urgency>
    <type>Driver</type>
    <category>Video</category>
  </update>
</updates>`
	got, err := ParseDCUReport([]byte(report))
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Name != "Dell Latitude 5440 System BIOS" || got[0].Version != "1.12.1" || got[0].Category != "BIOS" || got[0].Urgency != "Urgent" {
		t.Errorf("BIOS : %+v", got[0])
	}
	if got[1].Category != "Driver · Video" {
		t.Errorf("pilote : %+v", got[1])
	}
	if empty, err := ParseDCUReport([]byte(`<updates/>`)); err != nil || len(empty) != 0 {
		t.Errorf("rapport vide : %v %v", empty, err)
	}
}

func TestParseHPIAReport(t *testing.T) {
	report := "\uFEFF" + `{"HPIA":{"Recommendations":[{"TargetComponent":"BIOS","Name":"HP EliteBook 840 G9 BIOS","RecommendationValue":"Critical",
		"ReferenceVersion":"01.17.00","Solution":{"Softpaq":{"Name":"HP Notebook System BIOS Update","Version":"01.17.00","Id":"sp150000"}}}]}}`
	got, err := ParseHPIAReport([]byte(report))
	if err != nil || len(got) != 1 || got[0].Name != "HP Notebook System BIOS Update" || got[0].Category != "BIOS" || got[0].Urgency != "Critical" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestVendorOf(t *testing.T) {
	for in, want := range map[string]string{"Dell Inc.": "dell", "HP": "hp", "Hewlett-Packard": "hp", "LENOVO": "lenovo", "Microsoft Corporation": "", "HPE": ""} {
		if got := VendorOf(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}
