package ticketconfig

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Cond : condition. Un groupe porte All (ET), Any (OU) ou Not ; une feuille
// compare un champ à une valeur. Une condition vide est toujours vraie.
type Cond struct {
	All   []Cond `json:"all,omitempty"`
	Any   []Cond `json:"any,omitempty"`
	Not   *Cond  `json:"not,omitempty"`
	Field string `json:"field,omitempty"`
	Op    string `json:"op,omitempty"`
	Value any    `json:"value,omitempty"`
}

// Ops : comparaisons.
var Ops = []string{"eq", "ne", "in", "nin", "contains", "not_contains", "set", "unset", "gt", "gte", "lt", "lte"}

// Facts : valeurs d'un ticket, par nom de champ. Une liste vaut pour chacun de
// ses éléments (étiquettes, classes de CI, catégorie et ses parents).
type Facts map[string]any

// Fact : champ standard utilisable dans les conditions.
type Fact struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// FactNames : champs standard. Les champs personnalisés s'écrivent « cf.<clé> ».
var FactNames = []Fact{
	{"type", "Type"}, {"variant", "Variante"}, {"status", "Statut"}, {"status_category", "Catégorie d'état"}, {"priority", "Priorité"},
	{"impact", "Impact"}, {"urgency", "Urgence"}, {"category", "Catégorie"}, {"queue", "File"}, {"assignee", "Assigné"},
	{"requester", "Demandeur (e-mail)"}, {"requester_name", "Demandeur (nom)"}, {"department", "Service du demandeur"}, {"source", "Source"},
	{"title", "Titre"}, {"description", "Description"}, {"text", "Titre ou description"}, {"tags", "Étiquettes"}, {"risk", "Risque"},
	{"resolution", "Résolution"}, {"closure_code", "Code de clôture"}, {"hold_reason", "Motif d'attente"}, {"reject_reason", "Motif de refus"},
	{"approval_state", "Approbation"}, {"catalog_item", "Élément du catalogue"}, {"ci", "CI"}, {"ci_class", "Classe de CI"},
	{"ci_criticality", "Criticité du CI"}, {"service", "Service métier"}, {"site", "Site"}, {"open_tasks", "Tâches ouvertes"},
	{"open_children", "Tickets enfants ouverts"}, {"window", "Fenêtre prévue"}, {"in_freeze", "Dans une période de gel"},
	{"freeze_override", "Dérogation au gel"}, {"impl_plan", "Plan de mise en œuvre"}, {"backout_plan", "Plan de retour arrière"},
	{"test_plan", "Plan de test"}, {"justification", "Justification"}, {"review", "Revue post-implémentation"}, {"review_result", "Résultat de revue"},
}

// FactLabel : libellé d'un champ.
func (c *Config) FactLabel(field string) string {
	if k, ok := strings.CutPrefix(field, "cf."); ok {
		if f := c.Field(k); f != nil {
			return f.Label
		}
		return k
	}
	for _, f := range FactNames {
		if f.Key == field {
			return f.Label
		}
	}
	return field
}

// KnownFact : le champ existe-t-il ?
func (c *Config) KnownFact(field string) bool {
	if k, ok := strings.CutPrefix(field, "cf."); ok {
		return c.Field(k) != nil
	}
	return slices.ContainsFunc(FactNames, func(f Fact) bool { return f.Key == field })
}

// Empty : condition sans contenu.
func (c *Cond) Empty() bool {
	return c == nil || (len(c.All) == 0 && len(c.Any) == 0 && c.Not == nil && c.Field == "")
}

// Str : valeur en texte.
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// List : valeur en liste de textes.
func List(v any) []string {
	switch x := v.(type) {
	case nil:
		return nil
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			out = append(out, Str(e))
		}
		return out
	}
	if s := Str(v); s != "" {
		return []string{s}
	}
	return nil
}

// IsSet : la valeur est-elle renseignée ? Une case non cochée et un zéro de
// comptage (tâches ouvertes) ne le sont pas.
func IsSet(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(x) != ""
	case bool:
		return x
	case int:
		return x != 0
	case []string:
		return len(x) > 0
	case []any:
		return len(x) > 0
	}
	return true
}

func num(v any) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(Str(v)), 64)
	return f, err == nil
}

// Match évalue la condition.
func (c *Cond) Match(f Facts) bool {
	if c.Empty() {
		return true
	}
	for i := range c.All {
		if !c.All[i].Match(f) {
			return false
		}
	}
	if len(c.Any) > 0 && !slices.ContainsFunc(c.Any, func(x Cond) bool { return x.Match(f) }) {
		return false
	}
	if c.Not != nil && c.Not.Match(f) {
		return false
	}
	if c.Field == "" {
		return true
	}
	have := f[c.Field]
	switch c.Op {
	case "set":
		return IsSet(have)
	case "unset":
		return !IsSet(have)
	case "eq", "in":
		return overlap(have, c.Value)
	case "ne", "nin":
		return !overlap(have, c.Value)
	case "contains":
		return contains(have, c.Value)
	case "not_contains":
		return !contains(have, c.Value)
	case "gt", "gte", "lt", "lte":
		return compare(have, c.Value, c.Op)
	}
	return false
}

// compare : nombres, sinon texte (dates AAAA-MM-JJ). Une valeur absente ne satisfait rien.
func compare(have, want any, op string) bool {
	cmp := 0
	a, ok1 := num(have)
	b, ok2 := num(want)
	if ok1 && ok2 {
		switch {
		case a < b:
			cmp = -1
		case a > b:
			cmp = 1
		}
	} else {
		sa, sb := Str(have), Str(want)
		if sa == "" || sb == "" {
			return false
		}
		cmp = strings.Compare(sa, sb)
	}
	switch op {
	case "gt":
		return cmp > 0
	case "gte":
		return cmp >= 0
	case "lt":
		return cmp < 0
	}
	return cmp <= 0
}

// overlap : une valeur commune. Un champ absent vaut « false » ou vide.
func overlap(have, want any) bool {
	h, w := List(have), List(want)
	if len(h) == 0 {
		return len(w) == 0 || slices.Contains(w, "false") || slices.Contains(w, "")
	}
	for _, a := range h {
		for _, b := range w {
			if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) {
				return true
			}
		}
	}
	return false
}

// contains : l'un des mots-clés apparaît dans la valeur.
func contains(have, want any) bool {
	for _, a := range List(have) {
		for _, b := range List(want) {
			if b = strings.TrimSpace(b); b != "" && strings.Contains(strings.ToLower(a), strings.ToLower(b)) {
				return true
			}
		}
	}
	return false
}

// Walk visite les feuilles de la condition.
func (c *Cond) Walk(fn func(*Cond)) {
	if c == nil {
		return
	}
	if c.Field != "" {
		fn(c)
	}
	for i := range c.All {
		c.All[i].Walk(fn)
	}
	for i := range c.Any {
		c.Any[i].Walk(fn)
	}
	c.Not.Walk(fn)
}

// Check valide la structure : profondeur, champs et comparaisons connus.
func (c *Cond) Check(cfg *Config, depth int) error { return c.CheckFields(cfg.KnownFact, depth) }

// CheckFields : même contrôle, sur une autre liste de champs (formulaires du catalogue).
func (c *Cond) CheckFields(known func(string) bool, depth int) error {
	if c.Empty() {
		return nil
	}
	if depth > 6 {
		return fmt.Errorf("conditions trop imbriquées (6 niveaux au plus)")
	}
	if c.Field != "" {
		if !known(c.Field) {
			return fmt.Errorf("champ inconnu dans une condition : « %s »", c.Field)
		}
		if !slices.Contains(Ops, c.Op) {
			return fmt.Errorf("comparaison inconnue : « %s »", c.Op)
		}
	}
	for i := range c.All {
		if err := c.All[i].CheckFields(known, depth+1); err != nil {
			return err
		}
	}
	for i := range c.Any {
		if err := c.Any[i].CheckFields(known, depth+1); err != nil {
			return err
		}
	}
	return c.Not.CheckFields(known, depth+1)
}
