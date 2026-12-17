package pdf

import "unicode"

// Encodage WinAnsi (Windows-1252) des polices standard Helvetica : couvre le
// français (accents, œ, €, guillemets typographiques). Un caractère absent
// devient « ? ».
var winAnsiExtra = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89,
	'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

func winAnsi(r rune) byte {
	switch {
	case r >= 0x20 && r <= 0x7E, r >= 0xA0 && r <= 0xFF:
		return byte(r)
	case r == ' ' || r == ' ' || r == '\t':
		return ' '
	case r == '‑' || r == '‐':
		return '-'
	}
	if b, ok := winAnsiExtra[r]; ok {
		return b
	}
	if unicode.IsSpace(r) {
		return ' '
	}
	return '?'
}

// Encode convertit une chaîne en octets WinAnsi.
func Encode(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		out = append(out, winAnsi(r))
	}
	return out
}

// Chasses (1/1000 em) des caractères ASCII 32 à 126, d'après les métriques
// AFM d'Adobe pour Helvetica et Helvetica-Bold.
var widthsRegular = [95]int{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

var widthsBold = [95]int{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
	975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
	333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
	611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
}

// base : lettre de base d'une lettre accentuée Latin-1 (même chasse en Helvetica).
var base = map[byte]byte{}

func init() {
	groups := map[byte]string{
		'A': "ÀÁÂÃÄÅ", 'a': "àáâãäå", 'C': "Ç", 'c': "ç", 'E': "ÈÉÊË", 'e': "èéêë", 'I': "ÌÍÎÏ", 'i': "ìíîï",
		'N': "Ñ", 'n': "ñ", 'O': "ÒÓÔÕÖØ", 'o': "òóôõöø", 'U': "ÙÚÛÜ", 'u': "ùúûü", 'Y': "ÝŸ", 'y': "ýÿ",
	}
	for b, s := range groups {
		for _, r := range s {
			base[winAnsi(r)] = b
		}
	}
}

// width : chasse d'un octet WinAnsi en 1/1000 em.
func width(c byte, bold bool) int {
	t := &widthsRegular
	if bold {
		t = &widthsBold
	}
	if c >= 32 && c <= 126 {
		return t[c-32]
	}
	if b, ok := base[c]; ok {
		return t[b-32]
	}
	switch c {
	case 0x9C: // œ
		return 944
	case 0x8C: // Œ
		return 1000
	case 0x85: // …
		return 1000
	case 0x96: // –
		return 556
	case 0x97: // —
		return 1000
	case 0x91, 0x92: // ‘ ’
		return 222
	case 0x93, 0x94, 0xAB, 0xBB: // “ ” « »
		return 333
	case 0xA0:
		return 278
	case 0xB0: // °
		return 400
	}
	return 556
}

// TextWidth : largeur d'un texte en points pour une taille donnée.
func TextWidth(s string, size float64, bold bool) float64 {
	w := 0
	for _, c := range Encode(s) {
		w += width(c, bold)
	}
	return float64(w) * size / 1000
}
