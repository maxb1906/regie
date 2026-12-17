package pdf

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"testing"
	"time"
)

func TestPDFAccentsAndPaging(t *testing.T) {
	d := New("Rapport du parc", "Groupe : Bureaux", false, time.Date(2026, 12, 17, 9, 30, 0, 0, time.UTC))
	d.compress = false
	d.Heading("Réseau et œuvres — 20 €")
	var rows [][]string
	for i := 0; i < 200; i++ {
		rows = append(rows, []string{fmt.Sprintf("PC-%03d", i), "Windows 11 Professionnel", "Démarré"})
	}
	d.Table([]Col{{Label: "Machine", Weight: 2}, {Label: "Système", Weight: 3}, {Label: "État", Weight: 1, Align: Right}}, rows)
	b, err := d.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("%PDF-1.4\n")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatal("en-tête ou fin de fichier PDF absents")
	}
	// « Réseau » en WinAnsi : é = 0xE9 ; œ = 0x9C ; € = 0x80 ; — = 0x97.
	if !bytes.Contains(b, []byte("(R\xE9seau et \x9Cuvres \x97 20 \x80) Tj")) {
		t.Fatal("accents mal encodés")
	}
	pages := bytes.Count(b, []byte("/Type /Page "))
	if pages < 4 {
		t.Fatalf("200 lignes sur %d page(s)", pages)
	}
	if h := bytes.Count(b, []byte("(Syst\xE8me) Tj")); h != pages {
		t.Fatalf("en-tête du tableau sur %d pages sur %d", h, pages)
	}
	if !bytes.Contains(b, []byte(fmt.Sprintf("(page %d / %d) Tj", pages, pages))) {
		t.Fatal("pied de page numéroté absent")
	}
	// Table des renvois : chaque décalage pointe sur « N 0 obj ».
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(b)
	off, _ := strconv.Atoi(string(m[1]))
	if !bytes.HasPrefix(b[off:], []byte("xref\n")) {
		t.Fatal("startxref faux")
	}
	for i, e := range regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(b, -1) {
		o, _ := strconv.Atoi(string(e[1]))
		if !bytes.HasPrefix(b[o:], []byte(fmt.Sprintf("%d 0 obj", i+1))) {
			t.Fatalf("renvoi %d faux", i+1)
		}
	}
}

func TestEscapeParens(t *testing.T) {
	d := New("x", "", false, time.Now())
	d.compress = false
	d.Para(`a (b) \c`)
	b, _ := d.Bytes()
	if !bytes.Contains(b, []byte(`(a \(b\) \\c) Tj`)) {
		t.Fatal("parenthèses et barres obliques non échappées")
	}
}

func TestFitAndWrap(t *testing.T) {
	if s := Fit("Un texte bien trop long pour la colonne", 10, false, 60); !bytes.HasSuffix([]byte(s), []byte("…")) || TextWidth(s, 10, false) > 60 {
		t.Fatalf("Fit : %q", s)
	}
	for _, l := range Wrap("Supercalifragilisticexpialidocious et la suite", 10, false, 50) {
		if TextWidth(l, 10, false) > 50 {
			t.Fatalf("ligne trop large : %q", l)
		}
	}
}
