package ticketconfig

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Applies : le champ concerne-t-il ce ticket ? Une catégorie parente couvre ses
// sous-catégories.
func (f *Field) Applies(c *Config, typ, category string) bool {
	if f.Archived || (len(f.Types) > 0 && !slices.Contains(f.Types, typ)) {
		return false
	}
	if len(f.Categories) == 0 {
		return true
	}
	for _, k := range c.CategoryPath(category) {
		if slices.Contains(f.Categories, k) {
			return true
		}
	}
	return false
}

// Clean contrôle et normalise une valeur. Les références (compte, contact, CI,
// fichier) restent des identifiants : leur existence est vérifiée par l'appelant.
func (f *Field) Clean(v any) (any, error) {
	bad := func(what string) (any, error) { return nil, fmt.Errorf("« %s » : %s", f.Label, what) }
	if v == nil || v == "" {
		return nil, nil
	}
	switch f.Type {
	case "bool":
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return bad("oui ou non attendu")
	case "number":
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(Str(v)), ",", "."), 64)
		if err != nil || n != n || n > 1e15 || n < -1e15 {
			return bad("nombre attendu")
		}
		return n, nil
	case "multiselect":
		out := []string{}
		l, ok := v.([]any)
		if !ok {
			s, isStr := v.([]string)
			if !isStr {
				return bad("liste attendue")
			}
			for _, x := range s {
				l = append(l, x)
			}
		}
		for _, x := range l {
			s := Str(x)
			if !slices.Contains(f.Options, s) {
				return bad("valeur non proposée « " + s + " »")
			}
			if !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	}
	s, ok := v.(string)
	if !ok {
		return bad("texte attendu")
	}
	s = strings.TrimSpace(s)
	switch f.Type {
	case "select":
		if !slices.Contains(f.Options, s) {
			return bad("valeur non proposée « " + s + " »")
		}
	case "date":
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return bad("date attendue (AAAA-MM-JJ)")
		}
	case "text":
		if len(s) > 1000 || strings.ContainsAny(s, "\r\n") {
			return bad("une seule ligne, 1000 caractères au plus")
		}
	default:
		if len(s) > 10000 {
			return bad("texte trop long")
		}
	}
	return s, nil
}

// FieldError : champ refusé à la saisie.
type FieldError struct{ Msg string }

func (e *FieldError) Error() string { return e.Msg }

// CleanFields fusionne une saisie dans les valeurs d'un ticket. Seuls les champs
// applicables sont acceptés ; au portail, seuls ceux ouverts à la saisie : un
// champ masqué forcé par la requête est refusé. required contrôle les champs
// obligatoires visibles (création, modification de ces champs).
func (c *Config) CleanFields(typ, category string, cur, in map[string]any, portal, required bool, f Facts) (map[string]any, []string, error) {
	out := map[string]any{}
	for k, v := range cur {
		out[k] = v
	}
	changed := []string{}
	for k, v := range in {
		fl := c.Field(k)
		if fl == nil || !fl.Applies(c, typ, category) || (portal && fl.Portal != "edit") {
			return nil, nil, &FieldError{"Champ inconnu : " + k}
		}
		clean, err := fl.Clean(v)
		if err != nil {
			return nil, nil, &FieldError{err.Error()}
		}
		if Str(clean) == Str(out[k]) {
			continue
		}
		if clean == nil {
			delete(out, k)
		} else {
			out[k] = clean
		}
		changed = append(changed, k)
	}
	if required {
		facts := Facts{}
		for k, v := range f {
			facts[k] = v
		}
		for k, v := range out {
			facts["cf."+k] = v
		}
		for i := range c.Fields.Fields {
			fl := &c.Fields.Fields[i]
			if !fl.Required || !fl.Applies(c, typ, category) || !c.Shown(fl, typ, facts) || (portal && fl.Portal != "edit") {
				continue
			}
			if _, ok := out[fl.Key]; !ok {
				if fl.Default != nil {
					out[fl.Key], _ = fl.Clean(fl.Default)
					changed = append(changed, fl.Key)
					continue
				}
				if fl.Type == "bool" {
					continue
				}
				return nil, nil, &FieldError{"Champ obligatoire : " + fl.Label}
			}
		}
	}
	slices.Sort(changed)
	return out, changed, nil
}

// Shown : conditions d'affichage du champ et de sa section.
func (c *Config) Shown(fl *Field, typ string, f Facts) bool {
	if !fl.ShowIf.Match(f) {
		return false
	}
	for i := range c.Fields.Sections {
		s := &c.Fields.Sections[i]
		if slices.Contains(s.Fields, fl.Key) && (len(s.Types) == 0 || slices.Contains(s.Types, typ)) {
			return s.ShowIf.Match(f)
		}
	}
	return true
}

// Defaults : valeurs par défaut des champs applicables non saisis.
func (c *Config) Defaults(typ, category string, vals map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range vals {
		out[k] = v
	}
	for i := range c.Fields.Fields {
		fl := &c.Fields.Fields[i]
		if _, ok := out[fl.Key]; ok || fl.Default == nil || !fl.Applies(c, typ, category) {
			continue
		}
		if v, err := fl.Clean(fl.Default); err == nil && v != nil {
			out[fl.Key] = v
		}
	}
	return out
}
