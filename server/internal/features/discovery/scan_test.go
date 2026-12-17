package discovery

import "testing"

// Un poste Windows au pare-feu par défaut ne répond ni en TCP ni au ping,
// mais répond toujours en ARP : il doit être découvert.
func TestARPOnlyHosts(t *testing.T) {
	hosts := []string{"192.168.1.10", "192.168.1.11", "192.168.1.12"}
	found := []Host{{IP: "192.168.1.10", Alive: true}}
	arp := map[string]string{
		"192.168.1.10": "aa:aa:aa:aa:aa:aa", // déjà trouvé en TCP
		"192.168.1.11": "bb:bb:bb:bb:bb:bb", // silencieux, vu en ARP seulement
		"10.0.0.1":     "cc:cc:cc:cc:cc:cc", // hors de la plage scannée
	}
	got := ARPOnly(hosts, found, arp)
	if len(got) != 1 || got[0].IP != "192.168.1.11" || got[0].MAC != "bb:bb:bb:bb:bb:bb" || !got[0].Alive {
		t.Fatalf("hôtes ARP seuls : %+v", got)
	}
}
