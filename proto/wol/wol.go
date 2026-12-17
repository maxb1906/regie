// Package wol : paquet magique Wake-on-LAN, partagé par le serveur et l'agent.
package wol

import (
	"bytes"
	"errors"
	"net"
	"time"
)

// ParseMAC accepte 00:11:22:33:44:55, 00-11-22-33-44-55 et 001122334455.
func ParseMAC(s string) (net.HardwareAddr, error) {
	if len(s) == 12 {
		s = s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:12]
	}
	hw, err := net.ParseMAC(s)
	if err != nil || len(hw) != 6 {
		return nil, errors.New("adresse MAC invalide")
	}
	if bytes.Equal(hw, make([]byte, 6)) || bytes.Equal(hw, bytes.Repeat([]byte{0xff}, 6)) {
		return nil, errors.New("adresse MAC invalide")
	}
	return hw, nil
}

// MagicPacket : 6 octets 0xFF puis 16 fois l'adresse MAC (102 octets).
func MagicPacket(mac string) ([]byte, error) {
	hw, err := ParseMAC(mac)
	if err != nil {
		return nil, err
	}
	p := bytes.Repeat([]byte{0xff}, 6)
	for i := 0; i < 16; i++ {
		p = append(p, hw...)
	}
	return p, nil
}

// Broadcast : adresse de diffusion IPv4 du sous-réseau ip/prefix ("" si invalide).
func Broadcast(ip string, prefix int) string {
	a := net.ParseIP(ip).To4()
	if a == nil || prefix < 8 || prefix > 30 {
		return ""
	}
	mask := net.CIDRMask(prefix, 32)
	b := make(net.IP, 4)
	for i := range a {
		b[i] = a[i] | ^mask[i]
	}
	return b.String()
}

// Send envoie le paquet magique en UDP (port 9) à la diffusion générale et,
// si elle est connue, à la diffusion du sous-réseau. Renvoie le nombre d'envois réussis.
func Send(mac, broadcast string) (int, error) {
	p, err := MagicPacket(mac)
	if err != nil {
		return 0, err
	}
	dests := []string{"255.255.255.255"}
	if broadcast != "" && broadcast != "255.255.255.255" {
		dests = append(dests, broadcast)
	}
	sent := 0
	var last error
	for _, d := range dests {
		for _, port := range []string{"9", "7"} {
			c, err := net.DialTimeout("udp4", net.JoinHostPort(d, port), 2*time.Second)
			if err != nil {
				last = err
				continue
			}
			if _, err := c.Write(p); err == nil {
				sent++
			} else {
				last = err
			}
			c.Close()
		}
	}
	if sent == 0 {
		return 0, last
	}
	return sent, nil
}
