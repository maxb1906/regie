package patch

import "testing"

func TestParseWingetTable(t *testing.T) {
	out := "   - \r\n" +
		"   - \r   \\ \rNom                         ID                       Version      Disponible   Source\r\n" +
		"------------------------------------------------------------------------------------\r\n" +
		"Mozilla Firefox (x64 fr)    Mozilla.Firefox          133.0        133.0.3      winget\r\n" +
		"7-Zip 24.08 (x64)           7zip.7zip                24.08        24.09        winget\r\n" +
		"Notepad++ (64-bit x64)      Notepad++.Notepad++      8.7.1        8.7.4        winget\r\n" +
		"3 mises à niveau disponibles.\r\n"
	got := parseWingetTable(out)
	if len(got) != 3 {
		t.Fatalf("%d lignes : %+v", len(got), got)
	}
	if got[0].ID != "winget:Mozilla.Firefox" || got[0].Version != "133.0.3" || got[0].Category != "thirdparty" {
		t.Errorf("ligne 1 : %+v", got[0])
	}
	if got[2].ID != "winget:Notepad++.Notepad++" {
		t.Errorf("ligne 3 : %+v", got[2])
	}
	if !safePkg.MatchString(got[2].ID) {
		t.Error("identifiant refusé par le contrôle de sécurité")
	}
}

func TestIsThirdParty(t *testing.T) {
	if !isThirdParty("brew-cask:firefox") || isThirdParty("KB5040442") || isThirdParty("openssl") {
		t.Error("classement incorrect")
	}
}
