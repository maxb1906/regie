package probes

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestHTTPProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte("<html>Bienvenue sur Régie</html>"))
	}))
	defer srv.Close()
	ctx := context.Background()
	cases := []struct {
		name string
		p    Probe
		ok   bool
		msg  string
	}{
		{"2xx", Probe{Kind: "http", Target: srv.URL}, true, "HTTP 200"},
		{"mot-clé présent", Probe{Kind: "http", Target: srv.URL, Params: Params{Keyword: "Régie"}}, true, "HTTP 200"},
		{"mot-clé absent", Probe{Kind: "http", Target: srv.URL, Params: Params{Keyword: "Erreur"}}, false, "absent"},
		{"503", Probe{Kind: "http", Target: srv.URL + "/down"}, false, "HTTP 503"},
		{"503 attendu", Probe{Kind: "http", Target: srv.URL + "/down", Params: Params{ExpectStatus: 503}}, true, "HTTP 503"},
		{"adresse invalide", Probe{Kind: "http", Target: "ftp://x"}, false, "adresse invalide"},
	}
	for _, c := range cases {
		res := Check(ctx, c.p, nil)
		if res.OK != c.ok || !strings.Contains(res.Message, c.msg) {
			t.Errorf("%s : ok=%v msg=%q", c.name, res.OK, res.Message)
		}
	}
}

func TestTCPProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	res := Check(context.Background(), Probe{Kind: "tcp", Target: "127.0.0.1", Port: port}, nil)
	if !res.OK || res.Value == nil {
		t.Fatalf("port ouvert : %+v", res)
	}
	ln.Close()
	res = Check(context.Background(), Probe{Kind: "tcp", Target: "127.0.0.1", Port: port, Timeout: 2 * time.Second}, nil)
	if res.OK || !strings.Contains(res.Message, "port "+strconv.Itoa(port)) {
		t.Fatalf("port fermé : %+v", res)
	}
}

func TestTLSProbe(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host, portS, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	port, _ := strconv.Atoi(portS)
	_ = host
	// Le certificat de test vaut pour « example.com » et 127.0.0.1 ; on vise 127.0.0.1.
	p := Probe{Kind: "tls", Target: "127.0.0.1", Port: port, Params: Params{WarnDays: 14}}

	// Racine inconnue : chaîne non valide.
	res := Check(context.Background(), p, nil)
	if res.OK || !strings.Contains(res.Message, "non valide") {
		t.Fatalf("racine inconnue : %+v", res)
	}
	// Racine connue : valide, jours restants > 14.
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	tlsRoots = pool
	defer func() { tlsRoots = nil }()
	res = Check(context.Background(), p, nil)
	if !res.OK || res.Value == nil || *res.Value < 14 {
		t.Fatalf("certificat valide : %+v", res)
	}
	// Seuil plus long que la validité : alerte d'expiration.
	p.Params.WarnDays = 1000000
	res = Check(context.Background(), p, nil)
	if res.OK || !strings.Contains(res.Message, "expirant") {
		t.Fatalf("expiration proche : %+v", res)
	}
}

func TestThroughput(t *testing.T) {
	in, out, pct, ok := Throughput(1000, 2000, 1000+125_000_000, 2000+12_500_000, 10, 1000)
	if !ok || in != 100e6 || out != 10e6 || pct != 10 {
		t.Fatalf("in=%v out=%v pct=%v ok=%v", in, out, pct, ok)
	}
	if _, _, _, ok := Throughput(5000, 0, 10, 0, 10, 1000); ok {
		t.Fatal("compteur remis à zéro : relevé ignoré attendu")
	}
}

func TestSNMPProbe(t *testing.T) {
	counters := map[string]uint64{oidHCIn + "3": 0, oidHCOut + "3": 0, oidHiSpeed + "3": 100}
	get := func(_ context.Context, _ Probe, oids []string) (map[string]uint64, error) {
		out := map[string]uint64{}
		for _, o := range oids {
			out[o] = counters[o]
		}
		return out, nil
	}
	p := Probe{Kind: "snmp_if", Target: "10.0.0.1", Params: Params{IfIndex: 3, MaxPct: 80}}
	res := Check(context.Background(), p, get)
	if !res.OK || res.State == nil || res.Value != nil {
		t.Fatalf("premier relevé : %+v", res)
	}
	// 10 s plus tard, 90 Mb/s en entrée sur 100 Mb/s → 90 % > 80 %.
	res.State["t"] -= 10
	p.State = res.State
	counters[oidHCIn+"3"] = 90e6 / 8 * 10
	res = Check(context.Background(), p, get)
	if res.OK || res.Value == nil || *res.Value < 89 || *res.Value > 91 || !strings.Contains(res.Message, "débit élevé") {
		t.Fatalf("débit élevé : %+v %v", res, *res.Value)
	}
}
