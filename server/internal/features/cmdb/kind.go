package cmdb

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Un CI n'affiche qu'un libellé (1.6.3) : son type s'il est précis (« NAS »,
// « Routeur »), sinon sa classe (« Serveur »). « autre » n'apprend rien de plus
// que la classe. KindLabel et KindSQL doivent donner le même résultat.

// KindLabel : libellé unique d'un CI. Miroir de kindLabel dans web/src/features/cmdb/kind.ts.
func KindLabel(classLabel, deviceType string) string {
	switch t := strings.TrimSpace(deviceType); t {
	case "", "autre":
		return classLabel
	case "fixe", "portable":
		return "PC " + t
	default:
		r, n := utf8.DecodeRuneInString(t)
		return string(unicode.ToUpper(r)) + t[n:]
	}
}

// KindSQL : la même règle en SQL, pour des alias de cmdb_classes et de cis.
// « écran » est écrit en toutes lettres : upper() dépend de la locale de la base.
func KindSQL(class, ci string) string {
	t := "btrim(" + ci + ".attrs->>'device_type')"
	return "(CASE coalesce(" + t + ",'') WHEN '' THEN " + class + ".label WHEN 'autre' THEN " + class + ".label" +
		" WHEN 'fixe' THEN 'PC fixe' WHEN 'portable' THEN 'PC portable' WHEN 'écran' THEN 'Écran'" +
		" ELSE upper(left(" + t + ",1)) || substr(" + t + ",2) END)"
}
