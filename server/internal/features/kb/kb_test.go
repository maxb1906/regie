package kb

import "testing"

func TestSearchQuery(t *testing.T) {
	cases := map[string]string{
		"L'imprimante du 2e étage n'imprime plus": "imprimante | étage | imprime",
		"VPN & ! :* ) refuse":                     "vpn | refuse",
		"le la de":                                "",
		"Outlook outlook OUTLOOK":                 "outlook",
	}
	for in, want := range cases {
		if got := SearchQuery(in, false); got != want {
			t.Errorf("SearchQuery(%q) = %q, attendu %q", in, got, want)
		}
	}
	if got := SearchQuery("mot de pass", true); got != "mot | pass:*" {
		t.Errorf("préfixe : %q", got)
	}
}

func TestFromTicket(t *testing.T) {
	a := articleFromTicket(ticketSource{Ref: "INC-000042", Title: "Outlook ne démarre plus", Description: "Écran blanc au lancement", Resolution: "Profil Outlook recréé", Category: "Messagerie", Type: "incident"})
	if a.Title != "Outlook ne démarre plus" || a.Symptoms != "Écran blanc au lancement" || a.Category != "Messagerie" {
		t.Fatalf("préremplissage : %+v", a)
	}
	if a.Body != "Profil Outlook recréé\n\n_Rédigé à partir du ticket INC-000042._" {
		t.Fatalf("corps : %q", a.Body)
	}
	if a.Status != "draft" || a.Public || a.Kind != "article" {
		t.Fatalf("un article tiré d'un ticket naît brouillon et interne : %+v", a)
	}
}

func TestExcerpt(t *testing.T) {
	got := excerpt("## Solution\n\n1. Ouvrir **le capot**\n- voir [la doc](https://a.be) et `ipconfig`", 200)
	if got != "Solution Ouvrir le capot voir la doc et ipconfig" {
		t.Fatalf("extrait : %q", got)
	}
}
