package ticketconfig

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// Change : différence lisible entre deux versions d'un document.
type Change struct {
	Kind string `json:"kind"` // added | removed | changed | archived
	Path string `json:"path"` // « Types › Incident › Préfixe »
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

var fieldLabels = map[string]string{
	"types": "Types", "integrations": "Types cibles", "statuses": "Statuts", "transitions": "Transitions", "label": "Libellé",
	"plural": "Pluriel", "description": "Description", "prefix": "Préfixe", "format": "Format", "yearly_reset": "Remise à zéro annuelle", "icon": "Icône",
	"color": "Couleur", "workflow": "Workflow", "variants": "Variantes", "default_variant": "Variante par défaut", "active": "Actif", "portal": "Portail", "portal_form": "Proposé dans « Signaler un problème »",
	"planned": "Planifié", "calendar": "Calendrier", "public": "Libellé public", "category": "Catégorie", "purpose": "Rôle technique", "initial": "Initial",
	"final": "Final", "pause": "Pause SLA", "kanban": "Kanban", "approval": "Approbation", "from": "De", "to": "Vers", "menu": "Menu", "auto_only": "Automatique",
	"roles": "Rôles", "conditions": "Conditions", "unmet_message": "Message si non remplies", "hide_unmet": "Masquer si non remplies", "required": "Obligatoire",
	"actions": "Actions", "auto": "Événements", "impacts": "Impact", "urgencies": "Urgence", "levels": "Priorités", "matrix": "Matrice", "by_type": "Matrices par type",
	"fallback": "Priorité de repli", "calendars": "Calendriers", "counters": "Compteurs", "policies": "Politiques", "targets": "Objectifs", "thresholds": "Seuils",
	"warn_pct": "Seuil du voyant", "default_calendar": "Calendrier par défaut", "hours": "Horaires", "belgian_holidays": "Jours fériés belges",
	"extra_holidays": "Fermetures", "worked_holidays": "Fériés travaillés", "queues": "Files", "default": "Par défaut", "members": "Membres", "lead": "Responsable",
	"email": "E-mail", "from_email": "Expéditeur", "policy": "Politique SLA", "rules": "Règles", "when": "Conditions", "queue": "File", "priority": "Priorité",
	"tags": "Étiquettes", "categories": "Catégories", "parent": "Parent", "articles": "Articles", "fields": "Champs", "sections": "Sections", "options": "Options",
	"closure_codes": "Codes de clôture", "sources": "Sources", "hold_reasons": "Motifs d'attente", "reject_reasons": "Motifs de refus", "delays": "Délais",
	"change": "Changements", "templates": "Modèles d'e-mail", "canned": "Réponses types", "subject": "Objet", "body": "Texte", "enabled": "Active", "trigger": "Déclencheur",
	"hourly_cap": "Plafond horaire", "archived": "Archivé", "replaced_by": "Remplaçant", "short": "Abréviation",
}

func fieldLabel(k string) string {
	if l, ok := fieldLabels[k]; ok {
		return l
	}
	return k
}

func generic(doc any) any {
	raw, _ := json.Marshal(doc)
	var v any
	_ = json.Unmarshal(raw, &v)
	return v
}

// Diff compare deux documents. Les éléments d'une liste sont rapprochés par leur clé.
func Diff(old, cur any) []Change {
	out := []Change{}
	diff(&out, nil, generic(old), generic(cur))
	if len(out) > 500 {
		out = append(out[:500], Change{Kind: "changed", Path: fmt.Sprintf("… %d autre(s) différence(s)", len(out)-500)})
	}
	return out
}

func show(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "oui"
		}
		return "non"
	case string:
		if r := []rune(x); len(r) > 160 {
			return string(r[:160]) + "…"
		}
		return x
	case float64:
		return Str(x)
	}
	raw, _ := json.Marshal(v)
	return show(string(raw))
}

func nameOf(v any) (key, label string) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", ""
	}
	key, _ = m["key"].(string)
	if n, ok := m["value"].(float64); ok && key == "" {
		key = Str(n)
	}
	label, _ = m["label"].(string)
	if label == "" {
		label = key
	}
	return key, label
}

func keyed(l []any) bool {
	return !slices.ContainsFunc(l, func(x any) bool { k, _ := nameOf(x); return k == "" })
}

func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case float64:
		return x == 0
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func diff(out *[]Change, path []string, a, b any) {
	if reflect.DeepEqual(a, b) || (blank(a) && blank(b)) {
		return
	}
	at := func(p ...string) string { return strings.Join(append(slices.Clone(path), p...), " › ") }
	add := func(c Change) { *out = append(*out, c) }
	ma, okA := a.(map[string]any)
	mb, okB := b.(map[string]any)
	if okA && okB {
		keys := []string{}
		for k := range ma {
			keys = append(keys, k)
		}
		for k := range mb {
			if _, dup := ma[k]; !dup {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			switch {
			case k == "layout": // positions du graphe : sans effet sur le comportement
			case k == "archived" && !blank(mb[k]) && blank(ma[k]):
				add(Change{Kind: "archived", Path: at()})
			default:
				diff(out, append(slices.Clone(path), fieldLabel(k)), ma[k], mb[k])
			}
		}
		return
	}
	la, isA := a.([]any)
	lb, isB := b.([]any)
	if (isA || a == nil) && (isB || b == nil) && keyed(la) && keyed(lb) {
		find := func(l []any, key string) any {
			for _, x := range l {
				if k, _ := nameOf(x); k == key {
					return x
				}
			}
			return nil
		}
		var labels, orderA, orderB []string
		for _, x := range la {
			k, label := nameOf(x)
			if find(lb, k) == nil {
				add(Change{Kind: "removed", Path: at(label)})
				continue
			}
			orderA = append(orderA, k)
		}
		for _, x := range lb {
			k, label := nameOf(x)
			prev := find(la, k)
			if prev == nil {
				add(Change{Kind: "added", Path: at(label)})
				continue
			}
			orderB = append(orderB, k)
			labels = append(labels, label)
			diff(out, append(slices.Clone(path), label), prev, x)
		}
		if !slices.Equal(orderA, orderB) {
			add(Change{Kind: "changed", Path: at("Ordre"), To: strings.Join(labels, ", ")})
		}
		return
	}
	kind := "changed"
	if blank(a) {
		kind = "added"
	} else if blank(b) {
		kind = "removed"
	}
	add(Change{Kind: kind, Path: at(), From: show(a), To: show(b)})
}
