package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/maxb1906/regie/proto"
)

func TestCopyBinaryStripsInstaller(t *testing.T) {
	dir := t.TempDir()
	exe := bytes.Repeat([]byte("MZ-binaire-"), 500)
	var withCfg bytes.Buffer
	withCfg.Write(exe)
	if err := proto.AppendInstaller(&withCfg, proto.InstallerConfig{Server: "https://s:8443", Token: "rg_secret"}); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "setup.exe")
	if err := os.WriteFile(src, withCfg.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "installe", "regie-agent.exe")
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := copyBinary(src, dst); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if !bytes.Equal(got, exe) {
		t.Fatalf("binaire installé : %d octets, attendu %d (configuration non retirée ?)", len(got), len(exe))
	}
	if bytes.Contains(got, []byte("rg_secret")) {
		t.Fatal("le jeton est resté dans le binaire installé")
	}

	// Binaire sans configuration : copié tel quel.
	plain := filepath.Join(dir, "plain.exe")
	_ = os.WriteFile(plain, exe, 0o755)
	if err := copyBinary(plain, dst); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(dst)
	if !bytes.Equal(got, exe) {
		t.Fatal("binaire sans configuration modifié à la copie")
	}
}

func TestEmbeddedConfig(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	b.WriteString("binaire")
	want := proto.InstallerConfig{Server: "https://s:8443", Token: "rg_x", CAFingerprint: "ab"}
	_ = proto.AppendInstaller(&b, want)
	p := filepath.Join(dir, "a.exe")
	_ = os.WriteFile(p, b.Bytes(), 0o755)
	cfg, err := embeddedConfig(p)
	if err != nil || cfg == nil || *cfg != want {
		t.Fatalf("cfg=%v err=%v", cfg, err)
	}
	_ = os.WriteFile(p, []byte("binaire"), 0o755)
	if cfg, err := embeddedConfig(p); cfg != nil || err != nil {
		t.Fatalf("binaire nu : cfg=%v err=%v", cfg, err)
	}
}
