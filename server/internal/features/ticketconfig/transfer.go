package ticketconfig

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"time"
)

// Format du fichier d'échange. La version augmente quand un document change de
// forme d'une manière que le décodage strict ne saurait lire.
const (
	PackageFormat  = "regie-ticketing"
	PackageVersion = 1
)

// PackageDoc : document exporté.
type PackageDoc struct {
	Domain string          `json:"domain"`
	Key    string          `json:"key,omitempty"`
	Doc    json.RawMessage `json:"doc"`
}

// Package : configuration exportée.
type Package struct {
	Format     string       `json:"format"`
	Version    int          `json:"version"`
	Regie      string       `json:"regie"`
	ExportedAt time.Time    `json:"exported_at"`
	Docs       []PackageDoc `json:"docs"`
}

// Export : paquet des domaines demandés (tous si la liste est vide).
func Export(c *Config, domains []string, version string, now time.Time) (*Package, error) {
	p := &Package{Format: PackageFormat, Version: PackageVersion, Regie: version, ExportedAt: now.UTC(), Docs: []PackageDoc{}}
	for _, d := range domains {
		if _, ok := FindDomain(d); !ok {
			return nil, fmt.Errorf("domaine inconnu : « %s »", d)
		}
	}
	for _, d := range Domains {
		if len(domains) > 0 && !slices.Contains(domains, d.Name) {
			continue
		}
		keys := []string{""}
		if d.Name == DomWorkflow {
			keys = keys[:0]
			for k := range c.Workflows {
				keys = append(keys, k)
			}
			sort.Strings(keys)
		}
		for _, k := range keys {
			raw, err := json.Marshal(c.Get(d.Name, k))
			if err != nil {
				return nil, err
			}
			p.Docs = append(p.Docs, PackageDoc{Domain: d.Name, Key: k, Doc: raw})
		}
	}
	return p, nil
}

// Unpack valide l'enveloppe et décode strictement chaque document.
func (p *Package) Unpack() ([]PublishItem, error) {
	if p.Format != PackageFormat {
		return nil, fmt.Errorf("ce fichier n'est pas une configuration de ticketing Régie")
	}
	if p.Version < 1 || p.Version > PackageVersion {
		return nil, fmt.Errorf("version de fichier non prise en charge : %d (version lue : %d)", p.Version, PackageVersion)
	}
	if len(p.Docs) == 0 || len(p.Docs) > 200 {
		return nil, fmt.Errorf("le fichier doit contenir de 1 à 200 documents")
	}
	out := []PublishItem{}
	seen := map[string]bool{}
	for _, d := range p.Docs {
		if (d.Domain == DomWorkflow) != (d.Key != "") || (d.Key != "" && !keyRe.MatchString(d.Key)) {
			return nil, fmt.Errorf("document « %s » : clé invalide « %s »", d.Domain, d.Key)
		}
		if id := DocKey(d.Domain, d.Key); seen[id] {
			return nil, fmt.Errorf("document « %s » présent deux fois", id)
		} else {
			seen[id] = true
		}
		doc, err := DecodeDoc(d.Domain, d.Doc)
		if err != nil {
			return nil, err
		}
		out = append(out, PublishItem{Domain: d.Domain, Key: d.Key, Doc: doc})
	}
	return out, nil
}

// RefKinds : références vers le reste de Régie, par nature.
var RefKinds = []Fact{{"user", "Compte"}, {"role", "Rôle"}, {"script", "Script"}, {"app", "Application"}, {"policy", "Politique de configuration"},
	{"webhook", "Webhook"}, {"article", "Article"}, {"class", "Classe de CI"}}

func (r *Refs) known(kind string) map[string]bool {
	switch kind {
	case "user":
		return r.Users
	case "role":
		return r.Roles
	case "script":
		return r.Scripts
	case "app":
		return r.Apps
	case "policy":
		return r.Policies
	case "webhook":
		return r.Webhooks
	case "article":
		return r.Articles
	case "class":
		return r.Classes
	}
	return nil
}

// WalkRefs visite les références externes d'un document et y reporte la valeur
// rendue par fn. Dans une liste, une valeur vide retire l'élément.
func WalkRefs(doc any, fn func(kind, name string) string) {
	one := func(kind string, p *string) {
		if *p != "" {
			*p = fn(kind, *p)
		}
	}
	list := func(kind string, l []string) []string {
		out := l[:0:0]
		for _, v := range l {
			if v = fn(kind, v); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	approval := func(a *Approval) {
		if a == nil {
			return
		}
		for i := range a.Steps {
			out := []Approver{}
			for _, ap := range a.Steps[i].Approvers {
				if ap.Kind == "user" || ap.Kind == "role" {
					if ap.Value = fn(ap.Kind, ap.Value); ap.Value == "" {
						continue
					}
				}
				out = append(out, ap)
			}
			a.Steps[i].Approvers = out
		}
	}
	switch d := doc.(type) {
	case *Workflow:
		for i := range d.Statuses {
			approval(d.Statuses[i].Approval)
		}
		for i := range d.Transitions {
			if r := d.Transitions[i].Roles; r != nil {
				r.Roles = list("role", r.Roles)
			}
			approval(d.Transitions[i].Approval)
		}
	case *QueuesDoc:
		for i := range d.Queues {
			q := &d.Queues[i]
			one("user", &q.Lead)
			members := []Member{}
			for _, m := range q.Members {
				if m.Kind == "user" {
					if m.Value = fn("user", m.Value); m.Value == "" {
						continue
					}
				}
				members = append(members, m)
			}
			q.Members = members
		}
	case *CategoriesDoc:
		for i := range d.Categories {
			d.Categories[i].Articles = list("article", d.Categories[i].Articles)
		}
	case *FieldsDoc:
		for i := range d.Fields {
			one("class", &d.Fields[i].CIClass)
		}
	}
	WalkActions(doc, func(a *Action) {
		approval(a.Approval)
		switch a.Kind {
		case "assign":
			if v := Str(a.Value); v != "" && v != "actor" && v != "lead" {
				a.Value = fn("user", v)
			}
		case "link_kb":
			one("article", &a.Ref)
		case "run_script":
			one("script", &a.Ref)
		case "deploy_app":
			one("app", &a.Ref)
		case "apply_config":
			one("policy", &a.Ref)
		case "webhook":
			one("webhook", &a.Ref)
		}
	})
}

// MissingRef : référence absente de cette installation.
type MissingRef struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// MissingRefs : références à faire correspondre avant l'import.
func MissingRefs(items []PublishItem, refs *Refs) []MissingRef {
	out := []MissingRef{}
	for _, it := range items {
		WalkRefs(it.Doc, func(kind, name string) string {
			if refs.known(kind)[name] {
				return name
			}
			i := slices.IndexFunc(out, func(m MissingRef) bool { return m.Kind == kind && m.Name == name })
			if i < 0 {
				out = append(out, MissingRef{Kind: kind, Name: name})
				i = len(out) - 1
			}
			out[i].Count++
			return name
		})
	}
	return out
}

// MapRefs applique une correspondance « nature → ancien nom → nouveau nom ».
// Un nouveau nom vide retire la référence.
func MapRefs(items []PublishItem, mapping map[string]map[string]string) {
	for _, it := range items {
		WalkRefs(it.Doc, func(kind, name string) string {
			if v, ok := mapping[kind][name]; ok {
				return v
			}
			return name
		})
	}
}

// KeepUsed complète un document importé ou réinitialisé : un élément absent mais
// qui a servi à des tickets est conservé, archivé, avec son remplaçant éventuel.
func KeepUsed(old, next *Config, domain string, used map[string]map[string]Count) {
	gone := func(kind string, i Item, has bool) bool { return !has && used[kind][i.Key].Total > 0 }
	archive := func(i *Item, has func(string) bool) {
		i.Archived = true
		if i.ReplacedBy != "" && !has(i.ReplacedBy) {
			i.ReplacedBy = ""
		}
	}
	items := func(kind string, dst *[]Item, src []Item) {
		for _, i := range src {
			has := func(k string) bool { return ItemLabel(*dst, k) != "" }
			if gone(kind, i, has(i.Key)) {
				archive(&i, has)
				*dst = append(*dst, i)
			}
		}
	}
	switch domain {
	case DomTypes:
		for _, t := range old.Types.Types {
			has := func(k string) bool { return next.Type(k) != nil }
			if gone("type", t.Item, has(t.Key)) {
				archive(&t.Item, has)
				t.Active = false
				next.Types.Types = append(next.Types.Types, t)
			}
		}
	case DomPriorities:
		for _, l := range old.Priorities.Levels {
			has := func(k string) bool { return next.Level(k) != nil }
			if gone("priority", l.Item, has(l.Key)) {
				archive(&l.Item, has)
				if l.ReplacedBy == "" {
					l.ReplacedBy = next.Priorities.Fallback
				}
				next.Priorities.Levels = append(next.Priorities.Levels, l)
			}
		}
	case DomQueues:
		for _, q := range old.Queues.Queues {
			has := func(k string) bool { return next.Queue(k) != nil }
			if gone("queue", q.Item, has(q.Key)) {
				archive(&q.Item, has)
				if q.ReplacedBy == "" {
					q.ReplacedBy = next.Queues.Default
				}
				q.Policy, q.Calendar, q.Types = "", "", nil
				next.Queues.Queues = append(next.Queues.Queues, q)
			}
		}
	case DomCategories:
		for _, c := range old.Categories.Categories {
			has := func(k string) bool {
				return slices.ContainsFunc(next.Categories.Categories, func(x Category) bool { return x.Key == k })
			}
			if gone("category", c.Item, has(c.Key)) {
				archive(&c.Item, has)
				if !has(c.Parent) {
					c.Parent = ""
				}
				c.Queue, c.Priority, c.Types = "", "", nil
				next.Categories.Categories = append(next.Categories.Categories, c)
			}
		}
	case DomFields:
		for _, f := range old.Fields.Fields {
			has := func(k string) bool { return next.Field(k) != nil }
			if gone("field", f.Item, has(f.Key)) {
				archive(&f.Item, has)
				f.Required, f.ShowIf, f.Types, f.Categories = false, nil, nil, nil
				next.Fields.Fields = append(next.Fields.Fields, f)
			}
		}
	case DomLists:
		n, o := &next.Lists, &old.Lists
		items("closure_code", &n.ClosureCodes, o.ClosureCodes)
		items("hold_reason", &n.HoldReasons, o.HoldReasons)
		items("reject_reason", &n.RejectReasons, o.RejectReasons)
		items("source", &n.Sources, o.Sources)
		for _, t := range o.Tags {
			has := func(k string) bool { return slices.ContainsFunc(n.Tags, func(x Tag) bool { return x.Key == k }) }
			if gone("tag", t.Item, has(t.Key)) {
				archive(&t.Item, has)
				n.Tags = append(n.Tags, t)
			}
		}
	}
}
