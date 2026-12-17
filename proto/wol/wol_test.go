package wol

import (
	"bytes"
	"testing"
)

func TestMagicPacket(t *testing.T) {
	for _, mac := range []string{"00:11:22:aa:bb:cc", "00-11-22-AA-BB-CC", "001122aabbcc"} {
		p, err := MagicPacket(mac)
		if err != nil {
			t.Fatalf("%s : %v", mac, err)
		}
		if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) {
			t.Fatalf("%s : en-tête %x", mac, p[:6])
		}
		want := []byte{0x00, 0x11, 0x22, 0xaa, 0xbb, 0xcc}
		for i := 0; i < 16; i++ {
			if !bytes.Equal(p[6+i*6:12+i*6], want) {
				t.Fatalf("%s : répétition %d", mac, i)
			}
		}
	}
	for _, bad := range []string{"", "00:11:22", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff", "zz:11:22:33:44:55"} {
		if _, err := MagicPacket(bad); err == nil {
			t.Errorf("%q accepté", bad)
		}
	}
}

func TestBroadcast(t *testing.T) {
	for _, c := range []struct {
		ip     string
		prefix int
		want   string
	}{{"192.168.1.42", 24, "192.168.1.255"}, {"10.1.2.3", 16, "10.1.255.255"}, {"172.16.5.9", 22, "172.16.7.255"}, {"fe80::1", 64, ""}, {"10.0.0.1", 32, ""}} {
		if got := Broadcast(c.ip, c.prefix); got != c.want {
			t.Errorf("%s/%d → %q, attendu %q", c.ip, c.prefix, got, c.want)
		}
	}
}
