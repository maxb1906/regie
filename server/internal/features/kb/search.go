package kb

import (
	"strings"
	"unicode"
)

// stopWords : mots français trop fréquents pour départager des articles.
var stopWords = map[string]bool{
	"les": true, "des": true, "une": true, "est": true, "pas": true, "plus": true, "que": true, "qui": true,
	"dans": true, "pour": true, "sur": true, "avec": true, "mon": true, "mes": true, "son": true, "ses": true,
	"elle": true, "ils": true, "nous": true, "vous": true, "par": true, "aux": true, "ce": true, "cette": true,
	"the": true, "and": true, "depuis": true, "rien": true, "fait": true, "faire": true, "marche": true,
}

// SearchQuery construit une requête to_tsquery('french', …) à partir d'un texte
// libre : mots de 3 lettres ou plus (lettres et chiffres seulement, donc aucun
// opérateur tsquery ne passe), sans mots vides, reliés par « | » pour suggérer
// des articles à partir d'une phrase entière ; le dernier mot est un préfixe
// (saisie en cours). Renvoie "" si aucun mot n'est utilisable.
func SearchQuery(text string, prefixLast bool) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	seen := map[string]bool{}
	var keep []string
	for _, w := range words {
		if len([]rune(w)) < 3 || stopWords[w] || seen[w] {
			continue
		}
		seen[w] = true
		keep = append(keep, w)
		if len(keep) == 12 {
			break
		}
	}
	if len(keep) == 0 {
		return ""
	}
	if prefixLast {
		keep[len(keep)-1] += ":*"
	}
	return strings.Join(keep, " | ")
}
