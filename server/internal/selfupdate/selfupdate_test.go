package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.0", "1.1.0", 1},
		{"1.10.0", "1.9.3", 1},
		{"1.2.0", "1.2.0", 0},
		{"1.2.0-rc.1", "1.2.0", -1},
		{"1.2.0-rc.2", "1.2.0-rc.10", -1},
		{"1.2.0-beta", "1.2.0-alpha", 1},
		{"1.2.0-rc.1", "1.2.0-rc", 1},
		{"dev", "1.0.0", -1},
		{"1.0.0", "dev", 1},
		{"2.0.0", "10.0.0", -1},
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, attendu %d", c.a, c.b, got, c.want)
		}
	}
	for _, v := range []string{"v1.2.0", "1.2", "1.2.0;rm", ""} {
		if ValidVersion(v) {
			t.Errorf("%q ne devrait pas être valide", v)
		}
	}
}

// release fabrique une version signée avec une clé de test.
func release(t *testing.T, dir, version string, files map[string]string) ed25519.PrivateKey {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	old := trustedKey
	trustedKey = base64.StdEncoding.EncodeToString(pub)
	t.Cleanup(func() { trustedKey = old })
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(body))
	}
	_ = tw.Close()
	_ = gz.Close()
	arch := ArchiveName(version, runtime.GOARCH)
	if err := os.WriteFile(filepath.Join(dir, arch), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(buf.Bytes())
	sums := fmt.Sprintf("%s *%s\n", hex.EncodeToString(h[:]), arch)
	_ = os.WriteFile(filepath.Join(dir, SumsName(version)), []byte(sums), 0o644)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sums)))
	_ = os.WriteFile(filepath.Join(dir, SigName(version)), []byte(sig+"\n"), 0o644)
	return priv
}

func TestVerifyArchive(t *testing.T) {
	dir := t.TempDir()
	release(t, dir, "1.2.0", map[string]string{"regie-1.2.0-linux-x/bin/regie-server": "binaire"})
	read := func(n string) []byte { b, _ := os.ReadFile(filepath.Join(dir, n)); return b }
	arch := filepath.Join(dir, ArchiveName("1.2.0", runtime.GOARCH))
	if err := VerifyArchive("1.2.0", runtime.GOARCH, read(SumsName("1.2.0")), read(SigName("1.2.0")), arch); err != nil {
		t.Fatalf("version valide refusée : %v", err)
	}
	// SHA256SUMS modifié : signature invalide.
	bad := append([]byte{}, read(SumsName("1.2.0"))...)
	bad[0] ^= 1
	if err := VerifyArchive("1.2.0", runtime.GOARCH, bad, read(SigName("1.2.0")), arch); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("SHA256SUMS modifié accepté : %v", err)
	}
	// Archive modifiée : empreinte incorrecte.
	b := read(ArchiveName("1.2.0", runtime.GOARCH))
	b[len(b)-1] ^= 1
	_ = os.WriteFile(arch, b, 0o644)
	if err := VerifyArchive("1.2.0", runtime.GOARCH, read(SumsName("1.2.0")), read(SigName("1.2.0")), arch); err == nil || !strings.Contains(err.Error(), "empreinte") {
		t.Fatalf("archive modifiée acceptée : %v", err)
	}
	// Signature valide mais pour une autre version que celle demandée.
	if err := VerifyArchive("1.3.0", runtime.GOARCH, read(SumsName("1.2.0")), read(SigName("1.2.0")), arch); err == nil {
		t.Fatal("archive d'une autre version acceptée")
	}
}

func TestVerifyRejectsOtherKey(t *testing.T) {
	dir := t.TempDir()
	release(t, dir, "1.2.0", map[string]string{"a": "b"})
	trustedKey = PublisherKey // clé de l'éditeur réel : la signature de test ne doit pas passer
	sums, _ := os.ReadFile(filepath.Join(dir, SumsName("1.2.0")))
	sig, _ := os.ReadFile(filepath.Join(dir, SigName("1.2.0")))
	if VerifySums(sums, sig) == nil {
		t.Fatal("signature d'une autre clé acceptée")
	}
}

func TestExtractRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../evil", "/etc/evil", "a/../../evil"} {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: 1, Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte("x"))
		_ = tw.Close()
		_ = gz.Close()
		p := filepath.Join(t.TempDir(), "a.tar.gz")
		_ = os.WriteFile(p, buf.Bytes(), 0o644)
		if err := extract(p, t.TempDir()); err == nil {
			t.Errorf("chemin %q accepté", name)
		}
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "lien", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink})
	_ = tw.Close()
	_ = gz.Close()
	p := filepath.Join(t.TempDir(), "l.tar.gz")
	_ = os.WriteFile(p, buf.Bytes(), 0o644)
	if err := extract(p, t.TempDir()); err == nil {
		t.Error("lien symbolique accepté")
	}
}

func TestApplyRefusals(t *testing.T) {
	updates := t.TempDir()
	vdir := filepath.Join(updates, "1.2.0")
	_ = os.MkdirAll(vdir, 0o755)
	release(t, vdir, "1.2.0", map[string]string{"x": "y"})
	bin := filepath.Join(t.TempDir(), "bin", "regie-server")
	run := func(req Request, current string) (error, *Status) {
		_ = WriteJSON(filepath.Join(updates, RequestFile), req, 0o644)
		err := Apply(context.Background(), ApplyOptions{UpdatesDir: updates, Current: current, BinPath: bin, WorkParent: t.TempDir()})
		if _, e := os.Stat(filepath.Join(updates, RequestFile)); e == nil {
			t.Error("la demande n'a pas été retirée")
		}
		return err, ReadStatus(updates)
	}
	now := time.Now()
	if err, st := run(Request{Version: "1.2.0", Arch: runtime.GOARCH, RequestedAt: now}, "1.2.0"); err == nil || st.State != "failed" {
		t.Fatalf("réinstallation de la même version acceptée : %v", err)
	}
	if err, _ := run(Request{Version: "1.1.0", Arch: runtime.GOARCH, RequestedAt: now}, "1.2.0"); err == nil {
		t.Fatal("retour à une version plus ancienne accepté")
	}
	if err, _ := run(Request{Version: "1.2.0", Arch: "mips", RequestedAt: now}, "1.1.0"); err == nil {
		t.Fatal("autre architecture acceptée")
	}
	if err, _ := run(Request{Version: "1.2.0;reboot", Arch: runtime.GOARCH, RequestedAt: now}, "1.1.0"); err == nil {
		t.Fatal("version invalide acceptée")
	}
	// Archive remplacée après vérification par le serveur : refusée par le service root.
	_ = os.WriteFile(filepath.Join(vdir, ArchiveName("1.2.0", runtime.GOARCH)), []byte("substitution"), 0o644)
	err, st := run(Request{Version: "1.2.0", Arch: runtime.GOARCH, RequestedAt: now}, "1.1.0")
	if err == nil || !strings.Contains(st.Message, "empreinte") {
		t.Fatalf("archive substituée acceptée : %v", err)
	}
}
