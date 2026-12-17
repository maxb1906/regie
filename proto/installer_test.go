package proto

import (
	"bytes"
	"testing"
)

func TestInstallerRoundTrip(t *testing.T) {
	exe := bytes.Repeat([]byte{0x4d, 0x5a, 0x90, 0x00}, 1000)
	var buf bytes.Buffer
	buf.Write(exe)
	in := InstallerConfig{Server: "https://regie.lan:8443", Token: "rg_abc", CAFingerprint: "00ff"}
	if err := AppendInstaller(&buf, in); err != nil {
		t.Fatal(err)
	}
	if got := InstallerTrailerSize(in); int64(buf.Len()) != int64(len(exe))+got {
		t.Fatalf("taille annoncée %d, écrite %d", got, buf.Len()-len(exe))
	}
	data := buf.Bytes()
	cfg, n, err := ReadInstaller(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil || *cfg != in {
		t.Fatalf("configuration lue %+v, attendue %+v", cfg, in)
	}
	if n != int64(len(exe)) {
		t.Fatalf("taille du binaire %d, attendue %d", n, len(exe))
	}
}

func TestInstallerAbsent(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 100)
	cfg, n, err := ReadInstaller(bytes.NewReader(data), int64(len(data)))
	if err != nil || cfg != nil || n != 100 {
		t.Fatalf("binaire sans configuration : cfg=%v n=%d err=%v", cfg, n, err)
	}
	cfg, n, err = ReadInstaller(bytes.NewReader(nil), 0)
	if err != nil || cfg != nil || n != 0 {
		t.Fatalf("fichier vide : cfg=%v n=%d err=%v", cfg, n, err)
	}
}

func TestInstallerCorrupted(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("binaire")
	if err := AppendInstaller(&buf, InstallerConfig{Server: "https://s", Token: "rg_x"}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	// Longueur annoncée plus grande que le fichier.
	bad := append([]byte(nil), data...)
	bad[len(bad)-len(installerMagic)-8] = 0xff
	bad[len(bad)-len(installerMagic)-1] = 0x7f
	if _, _, err := ReadInstaller(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Fatal("longueur invalide acceptée")
	}
	// JSON abîmé.
	bad = append([]byte(nil), data...)
	bad[len("binaire")] = '!'
	if _, _, err := ReadInstaller(bytes.NewReader(bad), int64(len(bad))); err == nil {
		t.Fatal("JSON invalide accepté")
	}
	// Champs obligatoires absents.
	buf.Reset()
	_ = AppendInstaller(&buf, InstallerConfig{Server: "https://s"})
	data = buf.Bytes()
	if _, _, err := ReadInstaller(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Fatal("configuration sans jeton acceptée")
	}
}
