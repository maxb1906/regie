package agentgw

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/maxb1906/regie/proto"
)

func TestServeInstallerAppendsConfig(t *testing.T) {
	bin := bytes.Repeat([]byte("MZ"), 4096)
	p := filepath.Join(t.TempDir(), "regie-agent-windows-amd64.exe")
	if err := os.WriteFile(p, bin, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := proto.InstallerConfig{Server: "https://regie.lan:8443", Token: "rg_tok", CAFingerprint: "ff00"}
	rec := httptest.NewRecorder()
	if err := serveInstaller(rec, p, "windows", "amd64", cfg); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.Bytes()
	if cl, _ := strconv.Atoi(rec.Header().Get("Content-Length")); cl != len(body) {
		t.Fatalf("Content-Length %d, corps %d", cl, len(body))
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="regie-agent-setup-windows-amd64.exe"` {
		t.Fatalf("Content-Disposition : %q", cd)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("l'installeur contient un jeton : il ne doit pas être mis en cache")
	}
	got, n, err := proto.ReadInstaller(bytes.NewReader(body), int64(len(body)))
	if err != nil || got == nil || *got != cfg {
		t.Fatalf("configuration lue %v (err %v)", got, err)
	}
	if !bytes.Equal(body[:n], bin) {
		t.Fatal("binaire modifié")
	}

	rec = httptest.NewRecorder()
	if err := serveInstaller(rec, filepath.Join(t.TempDir(), "absent"), "linux", "amd64", cfg); err == nil {
		t.Fatal("binaire absent accepté")
	}
}
