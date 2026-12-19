package ticketconfig

import (
	"slices"

	"github.com/maxb1906/regie/server/internal/core"
)

// Reportable : type que le demandeur peut choisir dans « Signaler un problème ».
// Le type cible du portail l'est toujours ; les autres le sont sur option, car une
// demande passe d'ordinaire par le catalogue.
func (c *Config) Reportable(t *TicketType) bool {
	return t != nil && t.Active && !t.Archived && !t.Planned && (t.Key == c.Types.Integrations.Portal || t.Portal && t.PortalForm)
}

// PortalForm : partie de la configuration montrée au demandeur. Les libellés
// internes, les règles et les champs masqués n'en sortent pas.
func (c *Config) PortalForm() map[string]any {
	types := []map[string]any{}
	for _, t := range c.Types.Types {
		if c.Reportable(&t) {
			types = append(types, map[string]any{"key": t.Key, "label": t.Label, "description": t.Description})
		}
	}
	levels := func(list []Level) []map[string]any {
		out := []map[string]any{}
		for _, l := range list {
			if l.Archived {
				continue
			}
			label := l.Public
			if label == "" {
				label = l.Label
			}
			out = append(out, map[string]any{"value": l.Value, "label": label})
		}
		return out
	}
	cats := []map[string]any{}
	for _, k := range c.Categories.Categories {
		if k.Archived || !k.Portal {
			continue
		}
		label := k.Public
		if label == "" {
			label = k.Label
		}
		cats = append(cats, map[string]any{"key": k.Key, "label": label, "parent": k.Parent, "types": core.NonNil(k.Types)})
	}
	fields := []Field{}
	edit := map[string]bool{}
	for _, f := range c.Fields.Fields {
		// Les autres types demandent un choix dans des listes internes.
		if !f.Archived && f.Portal == "edit" && !slices.Contains([]string{"user", "contact", "file"}, f.Type) {
			fields = append(fields, f)
			edit[f.Key] = true
		}
	}
	sections := []Section{}
	for _, s := range c.Fields.Sections {
		s.Fields = slices.DeleteFunc(slices.Clone(s.Fields), func(k string) bool { return !edit[k] })
		if len(s.Fields) > 0 {
			sections = append(sections, s)
		}
	}
	return map[string]any{"types": types, "default_type": c.Types.Integrations.Portal, "impacts": levels(c.Priorities.Impacts),
		"urgencies": levels(c.Priorities.Urgencies), "default_urgency": c.Priorities.DefaultUrgency,
		"categories": cats, "fields": fields, "sections": sections}
}
