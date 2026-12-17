package selfupdate

import (
	"os"
	"regexp"
	"testing"
)

// L'installeur Proxmox vérifie lui-même la signature de l'éditeur avant de créer
// le conteneur : sa copie de la clé publique doit rester celle du serveur.
func TestProxmoxInstallerPublisherKey(t *testing.T) {
	b, err := os.ReadFile("../../../installer/proxmox/regie-lxc.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^PUBLISHER_KEY="([^"]+)"$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("PUBLISHER_KEY introuvable dans installer/proxmox/regie-lxc.sh")
	}
	if string(m[1]) != PublisherKey {
		t.Fatalf("PUBLISHER_KEY de regie-lxc.sh (%s) différente de selfupdate.PublisherKey (%s)", m[1], PublisherKey)
	}
}
