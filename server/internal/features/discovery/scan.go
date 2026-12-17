package discovery

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Ports sondés : identification du type d'appareil.
var probePorts = []int{22, 80, 135, 139, 443, 445, 515, 548, 631, 3389, 5000, 5985, 5986, 8080, 9100}

// Host : résultat du sondage d'une adresse.
type Host struct {
	IP        string
	Alive     bool
	OpenPorts []int
	Hostname  string
	NetBIOS   string
	MAC       string
}

// Hosts énumère les adresses d'un CIDR (sans réseau ni broadcast en IPv4). Limite : /20.
func Hosts(cidr string) ([]netip.Addr, error) {
	pfx, err := netip.ParsePrefix(strings.TrimSpace(cidr))
	if err != nil {
		// Adresse seule acceptée.
		a, err2 := netip.ParseAddr(strings.TrimSpace(cidr))
		if err2 != nil {
			return nil, fmt.Errorf("plage invalide : %w", err)
		}
		return []netip.Addr{a}, nil
	}
	if !pfx.Addr().Is4() {
		return nil, errors.New("seul l'IPv4 est pris en charge")
	}
	if pfx.Bits() < 20 {
		return nil, errors.New("plage trop large : /20 (4096 adresses) au maximum")
	}
	pfx = pfx.Masked()
	var out []netip.Addr
	for a := pfx.Addr(); pfx.Contains(a); a = a.Next() {
		out = append(out, a)
	}
	if pfx.Bits() <= 30 && len(out) > 2 {
		out = out[1 : len(out)-1]
	}
	return out, nil
}

// Probe sonde une adresse : connexions TCP (un refus prouve aussi que l'hôte répond),
// puis ping système en dernier recours, DNS inverse et nom NetBIOS.
func Probe(ctx context.Context, ip string) Host {
	h := Host{IP: ip}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, p := range probePorts {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			d := net.Dialer{Timeout: 800 * time.Millisecond}
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, fmt.Sprint(p)))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				c.Close()
				h.Alive = true
				h.OpenPorts = append(h.OpenPorts, p)
			} else if errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(err.Error(), "refused") {
				h.Alive = true
			}
		}(p)
	}
	wg.Wait()
	slices.Sort(h.OpenPorts)
	if !h.Alive {
		h.Alive = ping(ctx, ip)
	}
	if !h.Alive {
		return h
	}
	Identify(ctx, &h)
	return h
}

// ARPOnly : adresses de la plage absentes des hôtes trouvés mais présentes dans
// la table ARP. Un poste dont le pare-feu ignore TCP et ICMP (Windows par
// défaut) répond toujours aux requêtes ARP que déclenchent les sondes, s'il
// est sur le même segment que le serveur.
func ARPOnly(hosts []string, found []Host, arp map[string]string) []Host {
	seen := make(map[string]bool, len(found))
	for _, h := range found {
		seen[h.IP] = true
	}
	var out []Host
	for _, ip := range hosts {
		if mac, ok := arp[ip]; ok && !seen[ip] {
			out = append(out, Host{IP: ip, Alive: true, MAC: mac})
		}
	}
	return out
}

// Identify complète un hôte vivant : DNS inverse, nom NetBIOS.
func Identify(ctx context.Context, h *Host) {
	ip := h.IP
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	if names, err := net.DefaultResolver.LookupAddr(rctx, ip); err == nil && len(names) > 0 {
		h.Hostname = strings.TrimSuffix(names[0], ".")
	}
	cancel()
	if slices.Contains(h.OpenPorts, 139) || slices.Contains(h.OpenPorts, 445) {
		h.NetBIOS = netbiosName(ip)
	}
}

func ping(ctx context.Context, ip string) bool {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.CommandContext(pctx, "ping", "-n", "1", "-w", "800", ip)
	case "darwin":
		cmd = exec.CommandContext(pctx, "ping", "-c", "1", "-t", "1", ip)
	default:
		cmd = exec.CommandContext(pctx, "ping", "-c", "1", "-W", "1", ip)
	}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	// Windows renvoie 0 même pour « Impossible de joindre l'hôte ».
	return runtime.GOOS != "windows" || strings.Contains(strings.ToUpper(string(out)), "TTL=")
}

// netbiosName : requête NBSTAT (UDP 137) et lecture du nom de machine.
func netbiosName(ip string) string {
	conn, err := net.DialTimeout("udp", net.JoinHostPort(ip, "137"), time.Second)
	if err != nil {
		return ""
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	// En-tête : ID, flags 0, 1 question ; nom « * » encodé (CKAAAA…), type NBSTAT (0x21), classe IN.
	q := []byte{0x13, 0x37, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0x20, 'C', 'K'}
	for i := 0; i < 30; i++ {
		q = append(q, 'A')
	}
	q = append(q, 0, 0, 0x21, 0, 1)
	if _, err := conn.Write(q); err != nil {
		return ""
	}
	buf := make([]byte, 1024)
	n, err := conn.Read(buf)
	if err != nil || n < 57 {
		return ""
	}
	// Réponse : en-tête (12) + nom (34) + type/classe/TTL (8) + longueur (2) = 56, puis nombre de noms.
	count := int(buf[56])
	off := 57
	for i := 0; i < count && off+18 <= n; i++ {
		name := strings.TrimSpace(string(buf[off : off+15]))
		suffix := buf[off+15]
		flags := binary.BigEndian.Uint16(buf[off+16 : off+18])
		if suffix == 0x00 && flags&0x8000 == 0 { // nom unique de station
			return name
		}
		off += 18
	}
	return ""
}

var arpLine = regexp.MustCompile(`(\d+\.\d+\.\d+\.\d+)\D+?(([0-9a-fA-F]{1,2}[:-]){5}[0-9a-fA-F]{1,2})`)

// ARPTable lit la table ARP du serveur (adresses MAC du même segment).
func ARPTable() map[string]string {
	out := map[string]string{}
	if runtime.GOOS == "linux" {
		f, err := os.Open("/proc/net/arp")
		if err == nil {
			defer f.Close()
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				fl := strings.Fields(sc.Text())
				if len(fl) >= 4 && fl[3] != "00:00:00:00:00:00" && strings.Count(fl[3], ":") == 5 {
					out[fl[0]] = strings.ToLower(fl[3])
				}
			}
			return out
		}
	}
	b, err := exec.Command("arp", "-a").Output()
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		if m := arpLine.FindStringSubmatch(l); m != nil {
			mac := strings.ToLower(strings.ReplaceAll(m[2], "-", ":"))
			if mac != "ff:ff:ff:ff:ff:ff" {
				out[m[1]] = mac
			}
		}
	}
	return out
}

// GuessType déduit le type d'appareil et l'OS probable.
func GuessType(ports []int, sysDescr string) (deviceType, osGuess string) {
	has := func(p int) bool { return slices.Contains(ports, p) }
	d := strings.ToLower(sysDescr)
	switch {
	case strings.Contains(d, "qnap") || strings.Contains(d, "synology") || strings.Contains(d, "truenas"):
		return "nas", sysDescrShort(sysDescr)
	case has(9100) || has(515) || (has(631) && !has(22)) || strings.Contains(d, "printer") || strings.Contains(d, "jetdirect"):
		return "printer", sysDescrShort(sysDescr)
	case has(3389) || has(135) || has(5985) || (has(445) && !has(22)):
		return "windows", "Windows"
	case has(548):
		return "macos", "macOS"
	case strings.Contains(d, "cisco") || strings.Contains(d, "switch") || strings.Contains(d, "routeros") || strings.Contains(d, "procurve") || strings.Contains(d, "tp-link"):
		return "network", sysDescrShort(sysDescr)
	case has(22):
		if strings.Contains(d, "linux") || d == "" {
			return "linux", "Linux / Unix"
		}
		return "linux", sysDescrShort(sysDescr)
	case sysDescr != "":
		return "network", sysDescrShort(sysDescr)
	}
	return "unknown", ""
}

func sysDescrShort(s string) string {
	s = strings.TrimSpace(strings.Split(s, "\n")[0])
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}
