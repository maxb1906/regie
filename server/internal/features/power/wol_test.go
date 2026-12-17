package power

import "testing"

func TestPlan(t *testing.T) {
	lan := Iface{MAC: "00:11:22:33:44:55", IPs: []string{"192.168.1.20"}, Prefixes: []int{24}}
	targets := []machine{
		{ID: "a", Hostname: "pc-a", Ifaces: []Iface{lan}},
		{ID: "b", Hostname: "pc-b", Ifaces: []Iface{{MAC: "", IPs: []string{"192.168.1.21"}, Prefixes: []int{24}}}},
		{ID: "c", Hostname: "pc-c", Ifaces: []Iface{{MAC: "aa:bb:cc:dd:ee:ff", IPs: []string{"10.0.5.3"}, Prefixes: []int{16}}}},
	}
	all := []machine{
		{ID: "r2", Hostname: "srv-z", Online: true, Ifaces: []Iface{{MAC: "00:00:00:00:00:01", IPs: []string{"192.168.1.200"}, Prefixes: []int{24}}}},
		{ID: "r1", Hostname: "srv-a", Online: true, Ifaces: []Iface{{MAC: "00:00:00:00:00:02", IPs: []string{"192.168.1.201"}, Prefixes: []int{24}}}},
		{ID: "off", Hostname: "srv-0", Online: false, Ifaces: []Iface{{IPs: []string{"10.0.9.9"}, Prefixes: []int{16}}}},
	}
	by, relays, noMAC := Plan(targets, all)
	if len(by["192.168.1.255"]) != 1 || by["192.168.1.255"][0].MAC != lan.MAC || len(by["10.0.255.255"]) != 1 {
		t.Fatalf("sous-réseaux : %+v", by)
	}
	if relays["192.168.1.255"].ID != "r1" {
		t.Fatalf("relais : %+v", relays)
	}
	if _, ok := relays["10.0.255.255"]; ok {
		t.Fatal("relais hors ligne choisi")
	}
	if len(noMAC) != 1 || noMAC[0] != "pc-b" {
		t.Fatalf("sans MAC : %v", noMAC)
	}
}
