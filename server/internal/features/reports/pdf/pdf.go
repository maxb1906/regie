// Package pdf (1.5) : générateur PDF minimal pour les rapports de Régie. Pages
// A4 en portrait ou paysage, polices standard Helvetica (aucune police
// embarquée), texte en WinAnsi, titres, paragraphes, paires clé / valeur et
// tableaux paginés avec en-tête répété. Pied de page numéroté « page X / N ».
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"time"
)

const (
	a4W    = 595.28
	a4H    = 841.89
	margin = 40.0
	footer = 28.0
)

// Align : alignement d'une colonne.
type Align int

const (
	Left Align = iota
	Right
)

// Col : colonne de tableau ; Weight est une largeur relative.
type Col struct {
	Label  string
	Weight float64
	Align  Align
}

// Doc : document en cours de construction.
type Doc struct {
	Title     string
	Generated time.Time
	landscape bool
	compress  bool
	pages     []*bytes.Buffer
	cur       *bytes.Buffer
	y         float64 // distance au bord haut
}

// New crée un document ; landscape pour les tableaux larges.
func New(title, subtitle string, landscape bool, now time.Time) *Doc {
	d := &Doc{Title: title, Generated: now, landscape: landscape, compress: true}
	d.newPage()
	d.text(margin, d.y+18, 20, true, title)
	d.y += 28
	if subtitle != "" {
		d.text(margin, d.y+10, 10, false, subtitle)
		d.y += 14
	}
	d.text(margin, d.y+10, 8.5, false, "Généré par Régie le "+now.Format("02/01/2006 à 15:04"))
	d.y += 22
	return d
}

func (d *Doc) w() float64 {
	if d.landscape {
		return a4H
	}
	return a4W
}

func (d *Doc) h() float64 {
	if d.landscape {
		return a4W
	}
	return a4H
}

func (d *Doc) newPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
	d.y = margin
}

// room vérifie qu'il reste h points sur la page, sinon passe à la suivante.
func (d *Doc) room(h float64) bool {
	if d.y+h > d.h()-margin-footer {
		d.newPage()
		return false
	}
	return true
}

func esc(b []byte) string {
	var s strings.Builder
	for _, c := range b {
		switch c {
		case '\\', '(', ')':
			s.WriteByte('\\')
			s.WriteByte(c)
		default:
			s.WriteByte(c)
		}
	}
	return s.String()
}

// text écrit une ligne ; y = ligne de base mesurée depuis le haut.
func (d *Doc) text(x, y, size float64, bold bool, s string) {
	font := "F1"
	if bold {
		font = "F2"
	}
	fmt.Fprintf(d.cur, "BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET\n", font, size, x, d.h()-y, esc(Encode(s)))
}

func (d *Doc) rect(x, y, w, h float64, gray float64) {
	fmt.Fprintf(d.cur, "%.3f g %.2f %.2f %.2f %.2f re f 0 g\n", gray, x, d.h()-y-h, w, h)
}

func (d *Doc) line(x1, y1, x2, y2 float64) {
	fmt.Fprintf(d.cur, "0.75 G 0.5 w %.2f %.2f m %.2f %.2f l S 0 G\n", x1, d.h()-y1, x2, d.h()-y2)
}

// Wrap coupe un texte en lignes d'au plus maxW points.
func Wrap(s string, size float64, bold bool, maxW float64) []string {
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := ""
		for _, w := range words {
			try := w
			if line != "" {
				try = line + " " + w
			}
			if TextWidth(try, size, bold) <= maxW || line == "" {
				line = try
				for TextWidth(line, size, bold) > maxW && len([]rune(line)) > 1 { // mot plus long que la ligne
					r := []rune(line)
					cut := len(r) - 1
					for cut > 1 && TextWidth(string(r[:cut]), size, bold) > maxW {
						cut--
					}
					out = append(out, string(r[:cut]))
					line = string(r[cut:])
				}
				continue
			}
			out = append(out, line)
			line = w
		}
		out = append(out, line)
	}
	return out
}

// Fit tronque un texte avec « … » pour tenir dans maxW points.
func Fit(s string, size float64, bold bool, maxW float64) string {
	s = strings.Join(strings.Fields(s), " ")
	if TextWidth(s, size, bold) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && TextWidth(string(r)+"…", size, bold) > maxW {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// Heading : titre de section.
func (d *Doc) Heading(s string) {
	d.room(40)
	d.y += 8
	d.text(margin, d.y+12, 13, true, s)
	d.y += 16
	d.line(margin, d.y, d.w()-margin, d.y)
	d.y += 8
}

// Para : paragraphe de texte.
func (d *Doc) Para(s string) {
	const size, lh = 10.0, 13.0
	for _, l := range Wrap(s, size, false, d.w()-2*margin) {
		d.room(lh)
		d.text(margin, d.y+size, size, false, l)
		d.y += lh
	}
	d.y += 4
}

// KV : paires libellé / valeur sur deux colonnes.
func (d *Doc) KV(pairs [][2]string) {
	const size, lh = 10.0, 14.0
	for _, p := range pairs {
		d.room(lh)
		d.text(margin, d.y+size, size, true, Fit(p[0], size, true, 180))
		d.text(margin+190, d.y+size, size, false, Fit(p[1], size, false, d.w()-2*margin-190))
		d.y += lh
	}
	d.y += 6
}

// Table : tableau ; une ligne par enregistrement, cellules tronquées, en-tête
// répété en haut de chaque page.
func (d *Doc) Table(cols []Col, rows [][]string) {
	const size, rh, pad = 8.5, 15.0, 4.0
	total := 0.0
	for _, c := range cols {
		total += c.Weight
	}
	avail := d.w() - 2*margin
	widths := make([]float64, len(cols))
	for i, c := range cols {
		widths[i] = avail * c.Weight / total
	}
	header := func() {
		d.rect(margin, d.y, avail, rh, 0.88)
		x := margin
		for i, c := range cols {
			d.cell(x, widths[i], c.Label, c.Align, true, size, pad)
			x += widths[i]
		}
		d.y += rh
	}
	d.room(rh * 3)
	header()
	if len(rows) == 0 {
		d.text(margin+pad, d.y+11, size, false, "Aucune donnée.")
		d.y += rh
	}
	for n, row := range rows {
		if !d.room(rh) {
			header()
		}
		if n%2 == 1 {
			d.rect(margin, d.y, avail, rh, 0.965)
		}
		x := margin
		for i := range cols {
			v := ""
			if i < len(row) {
				v = row[i]
			}
			d.cell(x, widths[i], v, cols[i].Align, false, size, pad)
			x += widths[i]
		}
		d.y += rh
	}
	d.y += 10
}

func (d *Doc) cell(x, w float64, s string, al Align, bold bool, size, pad float64) {
	s = Fit(s, size, bold, w-2*pad)
	tx := x + pad
	if al == Right {
		tx = x + w - pad - TextWidth(s, size, bold)
	}
	d.text(tx, d.y+10.5, size, bold, s)
}

// Bytes produit le fichier PDF.
func (d *Doc) Bytes() ([]byte, error) {
	var out bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")
	n := len(d.pages)
	// 1 catalogue, 2 arbre des pages, 3-4 polices, puis page + contenu par page.
	kids := make([]string, n)
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", n, strings.Join(kids, " ")))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	for i, p := range d.pages {
		cur := d.cur
		d.cur = p
		d.text(margin, d.h()-margin/2-4, 8, false, Fit(d.Title, 8, false, d.w()/2))
		pg := fmt.Sprintf("page %d / %d", i+1, n)
		d.text(d.w()-margin-TextWidth(pg, 8, false), d.h()-margin/2-4, 8, false, pg)
		d.cur = cur
		content := p.Bytes()
		filter := ""
		if d.compress {
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			if _, err := zw.Write(content); err != nil {
				return nil, err
			}
			if err := zw.Close(); err != nil {
				return nil, err
			}
			content = z.Bytes()
			filter = " /Filter /FlateDecode"
		}
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", d.w(), d.h(), 6+2*i))
		obj(fmt.Sprintf("<< /Length %d%s >>\nstream\n%s\nendstream", len(content), filter, content))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return out.Bytes(), nil
}
