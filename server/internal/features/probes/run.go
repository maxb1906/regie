package probes

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gosnmp/gosnmp"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// Params : paramètres propres à chaque type de sonde.
type Params struct {
	ExpectStatus int     `json:"expect_status,omitempty"` // HTTP : code attendu (0 = 2xx ou 3xx)
	Keyword      string  `json:"keyword,omitempty"`       // HTTP : texte attendu dans la réponse
	Insecure     bool    `json:"insecure,omitempty"`      // HTTP : certificat non vérifié
	WarnDays     int     `json:"warn_days,omitempty"`     // TLS : échec si expiration dans moins de N jours
	IfIndex      int     `json:"if_index,omitempty"`      // SNMP : ifIndex de l'interface
	CredentialID string  `json:"credential_id,omitempty"` // SNMP : identifiant enregistré
	MaxPct       float64 `json:"max_pct,omitempty"`       // SNMP : échec au-delà de ce % de la vitesse
}

// Probe : définition utile à l'exécution.
type Probe struct {
	ID      string
	Kind    string
	Target  string
	Port    int
	Params  Params
	Timeout time.Duration
	State   map[string]float64 // compteurs SNMP précédents
}

// Result : résultat d'une vérification. Value : latence (ms), jours restants
// (TLS) ou % de débit (SNMP).
type Result struct {
	OK      bool
	Value   *float64
	Message string
	State   map[string]float64
}

func val(v float64) *float64 { return &v }

func ms(d time.Duration) *float64 { return val(float64(d.Microseconds()) / 1000) }

// snmpGetter : lecture SNMP (remplacée dans les tests).
type snmpGetter func(ctx context.Context, p Probe, oids []string) (map[string]uint64, error)

// Check exécute une sonde.
func Check(ctx context.Context, p Probe, snmp snmpGetter) Result {
	if p.Timeout <= 0 {
		p.Timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	switch p.Kind {
	case "tcp":
		return checkTCP(ctx, p)
	case "http":
		return checkHTTP(ctx, p)
	case "tls":
		return checkTLS(ctx, p)
	case "ping":
		return checkPing(ctx, p)
	case "snmp_if":
		return checkSNMP(ctx, p, snmp)
	}
	return Result{Message: "type de sonde inconnu"}
}

func short(err error) string {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "délai dépassé"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "délai dépassé"
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch {
		case errno == syscall.ECONNREFUSED || uintptr(errno) == 10061: // 10061 : WSAECONNREFUSED
			return "connexion refusée"
		case errno == syscall.EHOSTUNREACH || errno == syscall.ENETUNREACH || uintptr(errno) == 10065 || uintptr(errno) == 10051:
			return "hôte injoignable"
		}
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "nom introuvable"
	}
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i > 0 && len(s)-i < 80 {
		s = s[i+2:]
	}
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}

func checkTCP(ctx context.Context, p Probe) Result {
	start := time.Now()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(p.Target, strconv.Itoa(p.Port)))
	if err != nil {
		return Result{Message: fmt.Sprintf("port %d fermé ou injoignable : %s", p.Port, short(err))}
	}
	c.Close()
	lat := time.Since(start)
	return Result{OK: true, Value: ms(lat), Message: fmt.Sprintf("port %d ouvert (%d ms)", p.Port, lat.Milliseconds())}
}

func checkHTTP(ctx context.Context, p Probe) Result {
	u, err := url.Parse(p.Target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Result{Message: "adresse invalide (http:// ou https:// attendu)"}
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: p.Params.Insecure}, Proxy: nil, DisableKeepAlives: true} //nolint:gosec // option explicite de la sonde
	cl := &http.Client{Transport: tr, CheckRedirect: func(_ *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("trop de redirections")
		}
		return nil
	}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, p.Target, nil)
	req.Header.Set("User-Agent", "Regie-sonde")
	start := time.Now()
	res, err := cl.Do(req)
	if err != nil {
		return Result{Message: "pas de réponse : " + short(err)}
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	lat := time.Since(start)
	okStatus := res.StatusCode >= 200 && res.StatusCode < 400
	if p.Params.ExpectStatus > 0 {
		okStatus = res.StatusCode == p.Params.ExpectStatus
	}
	if !okStatus {
		return Result{Value: ms(lat), Message: fmt.Sprintf("HTTP %d inattendu", res.StatusCode)}
	}
	if k := p.Params.Keyword; k != "" && !bytes.Contains(body, []byte(k)) {
		return Result{Value: ms(lat), Message: fmt.Sprintf("HTTP %d, mais « %s » absent de la page", res.StatusCode, k)}
	}
	return Result{OK: true, Value: ms(lat), Message: fmt.Sprintf("HTTP %d en %d ms", res.StatusCode, lat.Milliseconds())}
}

func checkTLS(ctx context.Context, p Probe) Result {
	port := p.Port
	if port == 0 {
		port = 443
	}
	host := p.Target
	d := tls.Dialer{Config: &tls.Config{ServerName: host, InsecureSkipVerify: true}} //nolint:gosec // la chaîne est vérifiée à la main ci-dessous
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return Result{Message: "connexion TLS impossible : " + short(err)}
	}
	defer c.Close()
	certs := c.(*tls.Conn).ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return Result{Message: "aucun certificat présenté"}
	}
	leaf := certs[0]
	days := time.Until(leaf.NotAfter).Hours() / 24
	inter := x509.NewCertPool()
	for _, c := range certs[1:] {
		inter.AddCert(c)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter, Roots: tlsRoots})
	warn := p.Params.WarnDays
	if warn <= 0 {
		warn = 14
	}
	exp := leaf.NotAfter.Local().Format("02/01/2006")
	switch {
	case days < 0:
		return Result{Value: val(days), Message: "certificat expiré le " + exp}
	case verr != nil:
		return Result{Value: val(days), Message: "certificat non valide : " + short(verr)}
	case days < float64(warn):
		return Result{Value: val(days), Message: fmt.Sprintf("certificat expirant dans %d jour(s) (%s)", int(days), exp)}
	}
	return Result{OK: true, Value: val(days), Message: fmt.Sprintf("certificat valide jusqu’au %s (%d jours)", exp, int(days))}
}

// tlsRoots : magasin de certificats racines (nil = système ; remplacé dans les tests).
var tlsRoots *x509.CertPool

// ---------- Ping ----------

func checkPing(ctx context.Context, p Probe) Result {
	ip, err := net.DefaultResolver.LookupIP(ctx, "ip4", p.Target)
	if err != nil || len(ip) == 0 {
		return Result{Message: "nom introuvable : " + p.Target}
	}
	if lat, err := icmpEcho(ctx, ip[0]); err == nil {
		return Result{OK: true, Value: ms(lat), Message: fmt.Sprintf("répond en %.1f ms", float64(lat.Microseconds())/1000)}
	} else if !errors.Is(err, errNoSocket) {
		return Result{Message: "ne répond pas (" + short(err) + ")"}
	}
	return pingCommand(ctx, ip[0].String())
}

var errNoSocket = errors.New("socket ICMP indisponible")

// icmpEcho : écho ICMP par socket « datagramme » (sans privilège si
// net.ipv4.ping_group_range le permet), sinon brut.
func icmpEcho(ctx context.Context, ip net.IP) (time.Duration, error) {
	var conn *icmp.PacketConn
	var err error
	network := "udp4"
	conn, err = icmp.ListenPacket(network, "0.0.0.0")
	if err != nil {
		network = "ip4:icmp"
		if conn, err = icmp.ListenPacket(network, "0.0.0.0"); err != nil {
			return 0, errNoSocket
		}
	}
	defer conn.Close()
	id := int(time.Now().UnixNano() & 0xffff)
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: 1, Data: []byte("regie-sonde")}}
	b, _ := msg.Marshal(nil)
	var dst net.Addr = &net.IPAddr{IP: ip}
	if network == "udp4" {
		dst = &net.UDPAddr{IP: ip}
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	start := time.Now()
	if _, err := conn.WriteTo(b, dst); err != nil {
		return 0, err
	}
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			return 0, err
		}
		rm, err := icmp.ParseMessage(1, buf[:n])
		if err != nil {
			continue
		}
		if rm.Type == ipv4.ICMPTypeEchoReply {
			return time.Since(start), nil
		}
	}
}

var pingTime = regexp.MustCompile(`(?i)(?:time|temps)[=<]\s*([\d.,]+)\s*ms`)

// pingCommand : repli sur la commande ping du système.
func pingCommand(ctx context.Context, ip string) Result {
	args := []string{"-c", "1", "-W", "3", ip}
	if runtime.GOOS == "windows" {
		args = []string{"-n", "1", "-w", "3000", ip}
	}
	out, err := exec.CommandContext(ctx, "ping", args...).CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return Result{Message: "ni socket ICMP ni commande ping disponible sur le serveur"}
	}
	m := pingTime.FindSubmatch(out)
	if err != nil || m == nil {
		return Result{Message: "ne répond pas"}
	}
	v, _ := strconv.ParseFloat(strings.ReplaceAll(string(m[1]), ",", "."), 64)
	return Result{OK: true, Value: val(v), Message: fmt.Sprintf("répond en %.1f ms", v)}
}

// ---------- Débit SNMP d'interface ----------

const (
	oidHCIn    = ".1.3.6.1.2.1.31.1.1.1.6."  // ifHCInOctets
	oidHCOut   = ".1.3.6.1.2.1.31.1.1.1.10." // ifHCOutOctets
	oidHiSpeed = ".1.3.6.1.2.1.31.1.1.1.15." // ifHighSpeed (Mb/s)
)

// Throughput : débit (bit/s) entre deux relevés de compteurs 64 bits, et % de la vitesse.
func Throughput(prevIn, prevOut, in, out uint64, seconds float64, speedMbps uint64) (inBps, outBps, pct float64, ok bool) {
	if seconds <= 0 || in < prevIn || out < prevOut { // redémarrage ou remise à zéro
		return 0, 0, 0, false
	}
	inBps = float64(in-prevIn) * 8 / seconds
	outBps = float64(out-prevOut) * 8 / seconds
	if speedMbps > 0 {
		pct = max(inBps, outBps) / (float64(speedMbps) * 1e6) * 100
	}
	return inBps, outBps, pct, true
}

func human(bps float64) string {
	switch {
	case bps >= 1e9:
		return fmt.Sprintf("%.2f Gb/s", bps/1e9)
	case bps >= 1e6:
		return fmt.Sprintf("%.1f Mb/s", bps/1e6)
	case bps >= 1e3:
		return fmt.Sprintf("%.0f kb/s", bps/1e3)
	}
	return fmt.Sprintf("%.0f b/s", bps)
}

func checkSNMP(ctx context.Context, p Probe, get snmpGetter) Result {
	if get == nil || p.Params.IfIndex <= 0 {
		return Result{Message: "interface SNMP non précisée"}
	}
	idx := strconv.Itoa(p.Params.IfIndex)
	v, err := get(ctx, p, []string{oidHCIn + idx, oidHCOut + idx, oidHiSpeed + idx})
	if err != nil {
		return Result{Message: "SNMP sans réponse : " + short(err)}
	}
	now := float64(time.Now().UnixNano()) / 1e9
	in, out, speed := v[oidHCIn+idx], v[oidHCOut+idx], v[oidHiSpeed+idx]
	st := map[string]float64{"in": float64(in), "out": float64(out), "t": now}
	prev := p.State
	if prev == nil || prev["t"] == 0 {
		return Result{OK: true, State: st, Message: "premier relevé des compteurs"}
	}
	inBps, outBps, pct, ok := Throughput(uint64(prev["in"]), uint64(prev["out"]), in, out, now-prev["t"], speed)
	if !ok {
		return Result{OK: true, State: st, Message: "compteurs remis à zéro, nouveau relevé"}
	}
	msg := fmt.Sprintf("entrée %s, sortie %s (%.0f %% de %d Mb/s)", human(inBps), human(outBps), pct, speed)
	if p.Params.MaxPct > 0 && pct > p.Params.MaxPct {
		return Result{Value: val(pct), State: st, Message: "débit élevé : " + msg}
	}
	return Result{OK: true, Value: val(pct), State: st, Message: msg}
}

// snmpGet : lecture réelle par gosnmp.
func snmpGet(newClient func(target string) (*gosnmp.GoSNMP, error)) snmpGetter {
	return func(ctx context.Context, p Probe, oids []string) (map[string]uint64, error) {
		g, err := newClient(p.Target)
		if err != nil {
			return nil, err
		}
		g.Context = ctx
		if dl, ok := ctx.Deadline(); ok {
			g.Timeout = time.Until(dl)
		}
		if err := g.Connect(); err != nil {
			return nil, err
		}
		defer g.Conn.Close()
		res, err := g.Get(oids)
		if err != nil {
			return nil, err
		}
		out := map[string]uint64{}
		for _, v := range res.Variables {
			if v.Type == gosnmp.NoSuchObject || v.Type == gosnmp.NoSuchInstance {
				return nil, fmt.Errorf("compteur %s absent (ifIndex ?)", v.Name)
			}
			out[v.Name] = gosnmp.ToBigInt(v.Value).Uint64()
		}
		return out, nil
	}
}
