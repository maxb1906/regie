package diskkeys

import (
	"strings"
	"testing"
)

func TestParseBitLocker(t *testing.T) {
	// Sortie du script de collecte : deux volumes, protecteur unique sur D: (objet, pas tableau).
	out := `[{"MountPoint":"C:","VolumeType":"OperatingSystem","VolumeStatus":"FullyEncrypted","EncryptionMethod":"XtsAes256","ProtectionStatus":"On","EncryptionPercentage":100,
	  "KeyProtector":[{"KeyProtectorId":"{1F2E3D4C-0000-1111-2222-333344445555}","RecoveryPassword":"123456-234567-345678-456789-567890-678901-789012-890123"},
	                  {"KeyProtectorId":"{AAAA}","RecoveryPassword":""}]},
	 {"MountPoint":"D:","VolumeType":"Data","VolumeStatus":"FullyDecrypted","EncryptionMethod":"None","ProtectionStatus":"Off","EncryptionPercentage":0,
	  "KeyProtector":{"KeyProtectorId":"{BBBB}","RecoveryPassword":"pas-un-mot-de-passe"}}]`
	vols, err := ParseBitLocker([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(vols) != 2 || vols[0].Mount != "C:" || vols[0].Method != "XtsAes256" || vols[0].Protection != "On" {
		t.Fatalf("%+v", vols)
	}
	if len(vols[0].Keys) != 1 || vols[0].Keys[0].ID != "1F2E3D4C-0000-1111-2222-333344445555" || !strings.HasPrefix(vols[0].Keys[0].Password, "123456-") {
		t.Fatalf("clé de C: : %+v", vols[0].Keys)
	}
	if len(vols[1].Keys) != 0 {
		t.Fatal("un protecteur sans mot de passe valide ne doit pas être retenu")
	}
	// Un seul volume : objet au lieu d'un tableau.
	one, err := ParseBitLocker([]byte(`{"MountPoint":"C:","VolumeStatus":"FullyDecrypted","KeyProtector":[]}`))
	if err != nil || len(one) != 1 || one[0].Status != "FullyDecrypted" {
		t.Fatalf("%v %+v", err, one)
	}
	if _, err := ParseBitLocker([]byte(`Get-BitLockerVolume : accès refusé`)); err == nil {
		t.Fatal("sortie non JSON : erreur attendue")
	}
}

func TestFileVault(t *testing.T) {
	plist := `<?xml version="1.0"?><plist version="1.0"><dict><key>EnabledDate</key><string>2026-12-17</string>
	<key>RecoveryKey</key>
	<string>ABCD-EFGH-IJKL-MNOP-QRST-UVWX</string></dict></plist>`
	if k := ParseFileVaultPlist([]byte(plist)); k != "ABCD-EFGH-IJKL-MNOP-QRST-UVWX" {
		t.Fatalf("clé : %q", k)
	}
	if s, p := ParseFdesetupStatus("FileVault is On.\n"); s != "On" || p != "On" {
		t.Fatal(s, p)
	}
	if s, _ := ParseFdesetupStatus("FileVault is Off.\nDeferred enablement appears to be active for user 'bob'.\n"); s != "Deferred" {
		t.Fatal(s)
	}
	if s, _ := ParseFdesetupStatus("FileVault is On.\nEncryption in progress: Percent completed = 42\n"); s != "EncryptionInProgress" {
		t.Fatal(s)
	}
}

func TestSummaryHidesKeys(t *testing.T) {
	out := `[{"MountPoint":"C:","VolumeStatus":"FullyEncrypted","KeyProtector":[{"KeyProtectorId":"{X}","RecoveryPassword":"123456-234567-345678-456789-567890-678901-789012-890123"}]}]`
	vols, _ := ParseBitLocker([]byte(out))
	if s := summaryOf(vols); strings.Contains(s, "123456") {
		t.Fatal("le résumé du job contient une clé")
	}
	if s := recoveryInText.ReplaceAllString("clé : 123456-234567-345678-456789-567890-678901-789012-890123", "••••••"); strings.Contains(s, "123456") {
		t.Fatal(s)
	}
}
