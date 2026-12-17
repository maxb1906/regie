package inventory

import (
	"slices"
	"testing"
)

func TestGatewayParsers(t *testing.T) {
	win := "IPv4 Table de routage\r\n===\r\nItinéraires actifs :\r\nDestination réseau    Masque réseau  Adr. passerelle   Adr. interface Métrique\r\n" +
		"          0.0.0.0          0.0.0.0      192.168.1.1    192.168.1.20     25\r\n===\r\n"
	if got := parseWindowsRoutes(win); !slices.Equal(got, []string{"192.168.1.1"}) {
		t.Errorf("windows : %v", got)
	}
	proc := "Iface\tDestination\tGateway \tFlags\nens18\t00000000\t0101A8C0\t0003\nens18\t0001A8C0\t00000000\t0001\n"
	if got := parseProcRoute(proc); !slices.Equal(got, []string{"192.168.1.1"}) {
		t.Errorf("linux : %v", got)
	}
	mac := "   route to: default\ndestination: default\n       mask: default\n    gateway: 10.0.0.254\n  interface: en0\n"
	if got := parseRouteGet(mac); !slices.Equal(got, []string{"10.0.0.254"}) {
		t.Errorf("macos : %v", got)
	}
}
