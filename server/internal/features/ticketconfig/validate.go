package ticketconfig

import (
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
)

// Issue : erreur bloquante ou avertissement, avec l'élément concerné.
type Issue struct {
	Level   string `json:"level"` // error | warning
	Domain  string `json:"domain"`
	Key     string `json:"key,omitempty"`  // workflow
	Item    string `json:"item,omitempty"` // élément
	Message string `json:"message"`
}

// Refs : références externes existantes (nil = non vérifiées).
type Refs struct {
	Users, Roles, Scripts, Apps, Policies, Webhooks, Articles, Classes map[string]bool
}

type checker struct {
	c      *Config
	refs   *Refs
	domain string
	key    string
	out    []Issue
}

func (k *checker) err(item, format string, a ...any) {
	k.out = append(k.out, Issue{"error", k.domain, k.key, item, fmt.Sprintf(format, a...)})
}
func (k *checker) warn(item, format string, a ...any) {
	k.out = append(k.out, Issue{"warning", k.domain, k.key, item, fmt.Sprintf(format, a...)})
}

// HasErrors : au moins une erreur bloquante.
func HasErrors(l []Issue) bool {
	return slices.ContainsFunc(l, func(i Issue) bool { return i.Level == "error" })
}

// Validate contrôle toute la configuration : un document qui casse une référence
// d'un autre domaine est ainsi refusé avant publication.
func Validate(c *Config, refs *Refs) []Issue {
	if refs == nil {
		refs = &Refs{}
	}
	k := &checker{c: c, refs: refs, out: []Issue{}}
	at := func(domain, key string, fn func()) { k.domain, k.key = domain, key; fn() }
	at(DomPriorities, "", k.priorities)
	at(DomLists, "", k.lists)
	at(DomMessages, "", k.messages)
	at(DomQueues, "", k.queues)
	at(DomCategories, "", k.categories)
	at(DomSLA, "", k.sla)
	at(DomFields, "", k.fields)
	names := make([]string, 0, len(c.Workflows))
	for n := range c.Workflows {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		at(DomWorkflow, n, func() {
			if !keyRe.MatchString(n) {
				k.err("", "clé de workflow invalide : « %s »", n)
			}
			k.workflow(c.Workflows[n])
		})
	}
	at(DomTypes, "", k.types)
	at(DomRouting, "", k.routing)
	at(DomRules, "", k.rules)
	return k.out
}

var (
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,48}$`)
	prefixRe = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)
	colorRe  = regexp.MustCompile(`^(|ok|info|warn|bad|muted|#[0-9a-fA-F]{6})$`)
)

func (k *checker) items(what string, list []Item) {
	seen := map[string]*Item{}
	for i := range list {
		it := &list[i]
		switch {
		case !keyRe.MatchString(it.Key):
			k.err(it.Key, "%s : clé invalide « %s » (minuscules, chiffres et _)", what, it.Key)
		case seen[it.Key] != nil:
			k.err(it.Key, "%s : clé en double « %s »", what, it.Key)
		case strings.TrimSpace(it.Label) == "":
			k.err(it.Key, "%s « %s » : libellé obligatoire", what, it.Key)
		}
		seen[it.Key] = it
	}
	for i := range list {
		it := &list[i]
		if it.ReplacedBy == "" {
			continue
		}
		if r := seen[it.ReplacedBy]; r == nil || r.Archived || r.Key == it.Key {
			k.err(it.Key, "%s « %s » : remplaçant inconnu ou archivé", what, it.Label)
		}
	}
}

func itemsOf[T any](l []T, fn func(*T) Item) []Item {
	out := make([]Item, len(l))
	for i := range l {
		out[i] = fn(&l[i])
	}
	return out
}

func (k *checker) color(item, v string) {
	if !colorRe.MatchString(v) {
		k.err(item, "couleur invalide : « %s »", v)
	}
}

func (k *checker) typeRefs(item string, types []string) {
	for _, t := range types {
		if k.c.Type(t) == nil {
			k.err(item, "type de ticket inconnu : « %s »", t)
		}
	}
}

func (k *checker) queueRef(item, q string) {
	if q == "" {
		return
	}
	if x := k.c.Queue(q); x == nil {
		k.err(item, "file inconnue : « %s »", q)
	} else if x.Archived {
		k.warn(item, "la file « %s » est archivée", x.Label)
	}
}

func (k *checker) priorityRef(item, p string) {
	if p != "" && k.c.Live(p) == nil {
		k.err(item, "priorité inconnue ou archivée : « %s »", p)
	}
}

func (k *checker) calendarRef(item, cal string) {
	if cal == "" {
		return
	}
	for _, x := range k.c.SLA.Calendars {
		if x.Key == cal {
			return
		}
	}
	k.err(item, "calendrier inconnu : « %s »", cal)
}

func (k *checker) cond(item string, c *Cond) {
	if err := c.Check(k.c, 1); err != nil {
		k.err(item, "%s", err)
	}
}

func (k *checker) ext(item, what string, known map[string]bool, v string) {
	if known != nil && !known[v] {
		k.err(item, "%s introuvable sur cette instance : « %s »", what, v)
	}
}

// ---------- Domaines ----------

func (k *checker) priorities() {
	p := &k.c.Priorities
	k.items("Priorité", itemsOf(p.Levels, func(l *Priority) Item { return l.Item }))
	live := 0
	for _, l := range p.Levels {
		k.color(l.Key, l.Color)
		if strings.TrimSpace(l.Short) == "" || len(l.Short) > 8 {
			k.err(l.Key, "priorité « %s » : abréviation de 1 à 8 caractères", l.Label)
		}
		if !l.Archived {
			live++
		}
	}
	if live == 0 {
		k.err("", "il faut au moins un niveau de priorité en service")
	}
	levels := func(what string, l []Level, def int) []Level {
		var on []Level
		seen := map[int]bool{}
		for _, x := range l {
			if seen[x.Value] || x.Value < 1 || x.Value > 99 {
				k.err("", "%s : valeur invalide ou en double (%d)", what, x.Value)
			}
			seen[x.Value] = true
			if strings.TrimSpace(x.Label) == "" {
				k.err("", "%s : libellé obligatoire", what)
			}
			if !x.Archived {
				on = append(on, x)
			}
		}
		if len(on) == 0 {
			k.err("", "%s : il faut au moins un niveau", what)
		} else if !HasLevel(l, def) {
			k.err("", "%s : le niveau par défaut n'existe pas", what)
		}
		return on
	}
	imp, urg := levels("Impact", p.Impacts, p.DefaultImpact), levels("Urgence", p.Urgencies, p.DefaultUrgency)
	matrix := func(name string, m Matrix, full bool) {
		for _, i := range imp {
			for _, u := range urg {
				v, ok := m[Cell(i.Value, u.Value)]
				if !ok && !full {
					continue
				}
				if k.c.Live(v) == nil {
					k.err("", "%s : case « %s × %s » sans priorité valide", name, i.Label, u.Label)
				}
			}
		}
	}
	matrix("Matrice", p.Matrix, true)
	for t, m := range p.ByType {
		k.typeRefs("", []string{t})
		matrix("Matrice de « "+t+" »", m, false)
	}
	if k.c.Live(p.Fallback) == nil {
		k.err("", "priorité de repli inconnue")
	}
}

func (k *checker) lists() {
	l := &k.c.Lists
	k.items("Code de clôture", l.ClosureCodes)
	k.items("Source", l.Sources)
	k.items("Motif d'attente", l.HoldReasons)
	k.items("Motif de refus", l.RejectReasons)
	k.items("Étiquette", itemsOf(l.Tags, func(t *Tag) Item { return t.Item }))
	for _, t := range l.Tags {
		k.color(t.Key, t.Color)
	}
	for _, d := range []struct {
		n string
		v int
	}{{"Clôture automatique", l.Delays.AutoCloseDays}, {"Relance", l.Delays.RemindDays}, {"Abandon", l.Delays.GiveUpDays}, {"Réouverture", l.Delays.ReopenDays}} {
		if d.v < 0 || d.v > 365 {
			k.err("", "%s : entre 0 et 365 jours", d.n)
		}
	}
	if l.Delays.GiveUpDays > 0 && l.Delays.RemindDays == 0 {
		k.err("", "la clôture faute de réponse suit une relance : indiquez le délai de relance")
	}
	switch l.Kanban.Mode {
	case "category":
	case "workflow":
		if k.c.Workflows[l.Kanban.Workflow] == nil {
			k.err("", "Kanban : workflow inconnu « %s »", l.Kanban.Workflow)
		}
	default:
		k.err("", "Kanban : mode inconnu « %s »", l.Kanban.Mode)
	}
	if _, err := parseHHMM(l.Change.WindowStart); err != nil || l.Change.WindowMinutes < 5 || l.Change.WindowMinutes > 7*1440 {
		k.err("", "fenêtre de changement par défaut invalide")
	}
}

// coreTemplates : modèles utilisés par Régie ; ils se désactivent, sans se supprimer.
var coreTemplates = []string{"created_requester", "created_queue", "assigned", "reply", "requester_reply", "resolved", "rejected", "approval", "approval_done", "sla", "reminder"}

func (k *checker) messages() {
	m := &k.c.Messages
	k.items("Modèle", itemsOf(m.Templates, func(t *Template) Item { return t.Item }))
	k.items("Réponse type", itemsOf(m.Canned, func(t *Canned) Item { return t.Item }))
	for _, key := range coreTemplates {
		if k.c.Template(key) == nil {
			k.err(key, "le modèle « %s » est utilisé par Régie : désactivez-le au lieu de le supprimer", key)
		}
	}
	for _, t := range m.Templates {
		if strings.ContainsAny(t.Subject, "\r\n") || strings.TrimSpace(t.Subject) == "" {
			k.err(t.Key, "modèle « %s » : objet obligatoire, sur une ligne", t.Label)
		}
		if err := k.c.CheckTemplate(t.Subject + t.Body); err != nil {
			k.err(t.Key, "modèle « %s » : %s", t.Label, err)
		}
	}
	for _, t := range m.Canned {
		k.typeRefs(t.Key, t.Types)
		if err := k.c.CheckTemplate(t.Body); err != nil {
			k.err(t.Key, "réponse « %s » : %s", t.Label, err)
		}
	}
}

func (k *checker) queues() {
	q := &k.c.Queues
	k.items("File", itemsOf(q.Queues, func(x *Queue) Item { return x.Item }))
	if d := k.c.Queue(q.Default); d == nil || d.Archived {
		k.err("", "choisissez une file par défaut en service")
	} else if len(d.Types) > 0 {
		k.warn(d.Key, "la file par défaut « %s » n'accepte que certains types : elle recevra quand même les autres", d.Label)
	}
	names := map[string]bool{}
	for _, x := range q.Queues {
		if n := strings.ToLower(strings.TrimSpace(x.Label)); names[n] {
			k.err(x.Key, "deux files portent le nom « %s »", x.Label)
		} else {
			names[n] = true
		}
		k.typeRefs(x.Key, x.Types)
		k.calendarRef(x.Key, x.Calendar)
		if x.Policy != "" && k.c.Policy(x.Policy) == nil {
			k.err(x.Key, "politique SLA inconnue : « %s »", x.Policy)
		}
		for _, a := range []string{x.Email, x.FromEmail} {
			if _, err := mail.ParseAddress(a); a != "" && err != nil {
				k.err(x.Key, "file « %s » : adresse invalide « %s »", x.Label, a)
			}
		}
		if x.Lead != "" {
			k.ext(x.Key, "responsable", k.refs.Users, x.Lead)
		}
		for _, m := range x.Members {
			switch m.Kind {
			case "user":
				k.ext(x.Key, "compte", k.refs.Users, m.Value)
			case "ldap_group":
				if strings.TrimSpace(m.Value) == "" {
					k.err(x.Key, "file « %s » : groupe LDAP vide", x.Label)
				}
			default:
				k.err(x.Key, "file « %s » : membre de type inconnu « %s »", x.Label, m.Kind)
			}
		}
	}
}

func (k *checker) categories() {
	l := k.c.Categories.Categories
	k.items("Catégorie", itemsOf(l, func(x *Category) Item { return x.Item }))
	for i := range l {
		x := &l[i]
		if x.Parent != "" {
			if p := k.c.Category(x.Parent); p == nil || p.Key != x.Parent {
				k.err(x.Key, "catégorie « %s » : parent inconnu", x.Label)
			} else if path := k.c.CategoryPath(x.Key); len(path) >= 20 {
				k.err(x.Key, "catégorie « %s » : boucle dans l'arbre", x.Label)
			}
		}
		k.typeRefs(x.Key, x.Types)
		k.queueRef(x.Key, x.Queue)
		k.priorityRef(x.Key, x.Priority)
		for _, a := range x.Articles {
			if k.refs.Articles != nil && !k.refs.Articles[a] {
				k.warn(x.Key, "article introuvable sur cette instance : %s", a)
			}
		}
	}
}

func (k *checker) sla() {
	s := &k.c.SLA
	if s.WarnPct < 1 || s.WarnPct > 99 {
		k.err("", "le seuil du voyant SLA va de 1 à 99 %%")
	}
	k.items("Calendrier", itemsOf(s.Calendars, func(x *CalendarDef) Item { return x.Item }))
	for i := range s.Calendars {
		if cal, err := s.Calendars[i].Build(); err != nil {
			k.err(s.Calendars[i].Key, "calendrier « %s » : %s", s.Calendars[i].Label, err)
		} else if !cal.hasHours() {
			k.err(s.Calendars[i].Key, "calendrier « %s » : au moins une plage horaire", s.Calendars[i].Label)
		}
	}
	k.calendarRef("", s.DefaultCalendar)
	k.items("Compteur", itemsOf(s.Counters, func(x *Counter) Item { return x.Item }))
	builtin := map[string]string{}
	for _, cn := range s.Counters {
		if len(cn.Start) == 0 || len(cn.Stop) == 0 {
			k.err(cn.Key, "compteur « %s » : indiquez ce qui le démarre et ce qui l'arrête", cn.Label)
		}
		for _, t := range append(slices.Clone(cn.Start), cn.Stop...) {
			if !k.token(t) {
				k.err(cn.Key, "compteur « %s » : événement inconnu « %s »", cn.Label, t)
			}
		}
		if !slices.Contains([]string{"resume", "reset", "keep"}, cn.Reopen) {
			k.err(cn.Key, "compteur « %s » : choisissez ce que fait une réouverture", cn.Label)
		}
		if cn.Builtin != "" {
			if (cn.Builtin != "respond" && cn.Builtin != "resolve") || builtin[cn.Builtin] != "" {
				k.err(cn.Key, "compteur « %s » : rôle système invalide ou déjà pris", cn.Label)
			}
			builtin[cn.Builtin] = cn.Key
		}
	}
	if builtin["respond"] == "" || builtin["resolve"] == "" {
		k.err("", "les compteurs de prise en charge et de résolution alimentent les listes et les rapports : gardez-les")
	}
	k.items("Politique", itemsOf(s.Policies, func(x *Policy) Item { return x.Item }))
	defaults := 0
	for _, p := range s.Policies {
		if p.Default && !p.Archived {
			defaults++
		}
		if !p.Archived && !p.Default && len(p.Types) == 0 && len(p.Queues) == 0 &&
			!slices.ContainsFunc(k.c.Queues.Queues, func(q Queue) bool { return q.Policy == p.Key }) {
			k.warn(p.Key, "la politique « %s » ne s'applique à rien : choisissez des types, des files ou « par défaut »", p.Label)
		}
		k.typeRefs(p.Key, p.Types)
		for _, q := range p.Queues {
			k.queueRef(p.Key, q)
		}
		k.calendarRef(p.Key, p.Calendar)
		seen := map[string]bool{}
		for _, t := range p.Targets {
			if k.c.Counter(t.Counter) == nil {
				k.err(p.Key, "politique « %s » : compteur inconnu « %s »", p.Label, t.Counter)
			}
			if k.c.Level(t.Priority) == nil {
				k.err(p.Key, "politique « %s » : priorité inconnue « %s »", p.Label, t.Priority)
			}
			if id := t.Counter + "/" + t.Priority; seen[id] {
				k.err(p.Key, "politique « %s » : objectif en double (%s)", p.Label, id)
			} else {
				seen[id] = true
			}
			if t.Minutes < 0 || t.Minutes > 525600 {
				k.err(p.Key, "politique « %s » : délai invalide", p.Label)
			}
			k.calendarRef(p.Key, t.Calendar)
		}
		for _, l := range k.c.Priorities.Levels {
			a, _ := k.c.Target(&p, builtin["respond"], "", "", l.Key)
			b, _ := k.c.Target(&p, builtin["resolve"], "", "", l.Key)
			if a > 0 && b > 0 && b < a {
				k.err(p.Key, "politique « %s », %s : la résolution doit être au moins égale à la prise en charge", p.Label, l.Short)
			}
		}
		for _, t := range p.Thresholds {
			if t.Pct < 1 || t.Pct > 500 {
				k.err(p.Key, "politique « %s » : seuil entre 1 et 500 %%", p.Label)
			}
			for _, cn := range t.Counters {
				if k.c.Counter(cn) == nil {
					k.err(p.Key, "politique « %s » : compteur inconnu « %s »", p.Label, cn)
				}
			}
			k.actions(p.Key, t.Actions, nil)
		}
	}
	if defaults > 1 {
		k.err("", "une seule politique par défaut")
	}
}

func (k *checker) token(t string) bool {
	if slices.Contains([]string{"created", "first_reply", "assigned", "action"}, t) {
		return true
	}
	kind, v, _ := strings.Cut(t, ":")
	switch kind {
	case "category", "agent_category":
		return slices.Contains(StatusCategories, v)
	case "status":
		for _, w := range k.c.Workflows {
			if w.Status(v) != nil {
				return true
			}
		}
	}
	return false
}

func (k *checker) fields() {
	d := &k.c.Fields
	k.items("Champ", itemsOf(d.Fields, func(x *Field) Item { return x.Item }))
	for i := range d.Fields {
		f := &d.Fields[i]
		if !slices.Contains(FieldTypes, f.Type) {
			k.err(f.Key, "champ « %s » : type inconnu « %s »", f.Label, f.Type)
		}
		if (f.Type == "select" || f.Type == "multiselect") && len(f.Options) == 0 {
			k.err(f.Key, "champ « %s » : la liste doit proposer des options", f.Label)
		}
		if !slices.Contains([]string{"", "read", "edit"}, f.Portal) {
			k.err(f.Key, "champ « %s » : visibilité au portail inconnue", f.Label)
		}
		if f.CIClass != "" {
			k.ext(f.Key, "classe de CI", k.refs.Classes, f.CIClass)
		}
		k.typeRefs(f.Key, f.Types)
		for _, cat := range f.Categories {
			if x := k.c.Category(cat); x == nil || x.Key != cat {
				k.err(f.Key, "champ « %s » : catégorie inconnue « %s »", f.Label, cat)
			}
		}
		k.cond(f.Key, f.ShowIf)
		if f.Default != nil && !f.Archived {
			if _, err := f.Clean(f.Default); err != nil {
				k.err(f.Key, "champ « %s » : valeur par défaut invalide", f.Label)
			}
		}
	}
	seen := map[string]bool{}
	for _, s := range d.Sections {
		if !keyRe.MatchString(s.Key) || seen[s.Key] {
			k.err(s.Key, "section : clé invalide ou en double « %s »", s.Key)
		}
		seen[s.Key] = true
		if s.Columns < 0 || s.Columns > 3 {
			k.err(s.Key, "section « %s » : 1 à 3 colonnes", s.Label)
		}
		k.typeRefs(s.Key, s.Types)
		k.cond(s.Key, s.ShowIf)
		for _, f := range s.Fields {
			if k.c.Field(f) == nil {
				k.err(s.Key, "section « %s » : champ inconnu « %s »", s.Label, f)
			}
		}
	}
}

func (k *checker) types() {
	d := &k.c.Types
	k.items("Type", itemsOf(d.Types, func(x *TicketType) Item { return x.Item }))
	used := map[string]string{}
	active := 0
	for i := range d.Types {
		t := &d.Types[i]
		k.color(t.Key, t.Color)
		if !prefixRe.MatchString(t.Prefix) {
			k.err(t.Key, "type « %s » : préfixe de 1 à 10 lettres ou chiffres", t.Label)
		}
		if err := CheckFormat(t); err != nil {
			k.err(t.Key, "%s", err)
		}
		if o := used[strings.ToUpper(t.Prefix)]; o != "" {
			k.err(t.Key, "les types « %s » et « %s » ont le même préfixe", o, t.Label)
		}
		used[strings.ToUpper(t.Prefix)] = t.Label
		if t.Active && !t.Archived {
			active++
		}
		k.calendarRef(t.Key, t.Calendar)
		wf := func(name string) {
			if k.c.Workflows[name] == nil {
				k.err(t.Key, "type « %s » : workflow inconnu ou jamais publié « %s »", t.Label, name)
			}
		}
		if len(t.Variants) == 0 {
			wf(t.Workflow)
			continue
		}
		seen := map[string]bool{}
		for _, v := range t.Variants {
			if !keyRe.MatchString(v.Key) || seen[v.Key] || strings.TrimSpace(v.Label) == "" {
				k.err(t.Key, "type « %s » : variante invalide « %s »", t.Label, v.Key)
			}
			seen[v.Key] = true
			wf(v.Workflow)
		}
		if v := t.Variant(t.DefaultVariant); v == nil || (t.DefaultVariant != "" && v.Key != t.DefaultVariant) {
			k.err(t.Key, "type « %s » : variante par défaut inconnue", t.Label)
		}
	}
	if active == 0 {
		k.err("", "il faut au moins un type actif")
	}
	in := d.Integrations
	for _, x := range []struct {
		n, v    string
		planned bool
	}{{"les alertes", in.Alert, false}, {"les échecs de mise à jour", in.Failure, false}, {"les vagues de mises à jour", in.Wave, true},
		{"les changements correctifs", in.Fix, true}, {"le catalogue", in.Catalog, false}, {"le portail", in.Portal, false}} {
		t := k.c.Type(x.v)
		if t == nil || !t.Active || t.Archived {
			k.err("", "choisissez un type actif pour %s", x.n)
		} else if x.planned && !t.Planned {
			k.err("", "le type cible pour %s doit être planifié", x.n)
		}
	}
	if t := k.c.Type(in.Portal); t != nil && !t.Portal {
		k.warn(t.Key, "les demandeurs ne verront pas les tickets « %s » qu'ils signalent au portail", t.Label)
	}
}

func (k *checker) routing() {
	seen := map[string]bool{}
	for _, r := range k.c.Routing.Rules {
		if !keyRe.MatchString(r.Key) || seen[r.Key] || strings.TrimSpace(r.Label) == "" {
			k.err(r.Key, "règle de routage : clé ou libellé invalide « %s »", r.Key)
		}
		seen[r.Key] = true
		if r.Queue == "" {
			k.err(r.Key, "règle « %s » : choisissez une file", r.Label)
		}
		k.queueRef(r.Key, r.Queue)
		k.priorityRef(r.Key, r.Priority)
		k.cond(r.Key, r.When)
		k.tags(r.Key, r.Tags)
	}
}

func (k *checker) tags(item string, tags []string) {
	for _, t := range tags {
		if !slices.ContainsFunc(k.c.Lists.Tags, func(x Tag) bool { return x.Key == t }) {
			k.err(item, "étiquette inconnue : « %s »", t)
		}
	}
}

// ---------- Approbations et actions ----------

func (k *checker) approval(item string, a *Approval, w *Workflow) {
	if a == nil {
		return
	}
	if len(a.Steps) == 0 {
		k.err(item, "approbation sans étape")
	}
	for i, s := range a.Steps {
		if len(s.Approvers) == 0 {
			k.err(item, "étape d'approbation %d : choisissez des approbateurs", i+1)
		}
		if !slices.Contains([]string{"one", "all", "quorum"}, s.Rule) || (s.Rule == "quorum" && (s.Quorum < 1 || s.Quorum > 20)) {
			k.err(item, "étape d'approbation %d : règle ou quorum invalide (1 à 20)", i+1)
		}
		if s.TimeoutHours < 0 || s.TimeoutHours > 8760 || (s.TimeoutHours > 0 && !slices.Contains([]string{"remind", "approve", "reject"}, s.OnTimeout)) {
			k.err(item, "étape d'approbation %d : expiration invalide", i+1)
		}
		for _, ap := range s.Approvers {
			switch ap.Kind {
			case "user":
				k.ext(item, "approbateur", k.refs.Users, ap.Value)
			case "role":
				k.ext(item, "rôle", k.refs.Roles, ap.Value)
			case "queue":
				k.queueRef(item, ap.Value)
			case "permission", "ldap_group":
				if strings.TrimSpace(ap.Value) == "" {
					k.err(item, "étape d'approbation %d : approbateur incomplet", i+1)
				}
			case "ci_owner", "catalog":
			default:
				k.err(item, "type d'approbateur inconnu : « %s »", ap.Kind)
			}
		}
	}
	if w != nil {
		for _, to := range []string{a.ApprovedTo, a.RejectedTo} {
			if w.Status(to) == nil {
				k.err(item, "approbation : statut d'issue inconnu « %s »", to)
			}
		}
	}
}

// settable : champs modifiables par l'action « modifier un champ ».
var settable = []string{"title", "impact", "urgency", "category", "risk", "resolution", "closure_code", "hold_reason", "reject_reason", "justification", "impl_plan", "backout_plan", "test_plan", "freeze_override"}

func (k *checker) actions(item string, list []Action, w *Workflow) {
	for i, a := range list {
		at := fmt.Sprintf("action %d", i+1)
		if !slices.Contains(ActionKinds, a.Kind) {
			k.err(item, "%s : type inconnu « %s »", at, a.Kind)
			continue
		}
		need := func(v, what string) {
			if strings.TrimSpace(v) == "" {
				k.err(item, "%s : %s", at, what)
			}
		}
		if err := k.c.CheckTemplate(a.Title + a.Body); err != nil {
			k.err(item, "%s : %s", at, err)
		}
		val := Str(a.Value)
		switch a.Kind {
		case "set_field":
			if cf, ok := strings.CutPrefix(a.Field, "cf."); ok {
				if f := k.c.Field(cf); f == nil {
					k.err(item, "%s : champ inconnu « %s »", at, a.Field)
				} else if _, err := f.Clean(a.Value); err != nil && a.Value != nil {
					k.err(item, "%s : %s", at, err)
				}
			} else if !slices.Contains(settable, a.Field) {
				k.err(item, "%s : champ non modifiable « %s »", at, a.Field)
			}
		case "transition":
			need(val, "choisissez un statut")
			found := w.Status(val) != nil
			if w == nil {
				for _, x := range k.c.Workflows {
					found = found || x.Status(val) != nil
				}
			}
			if !found && val != "" {
				k.err(item, "%s : statut inconnu « %s »", at, val)
			}
		case "assign":
			need(val, "choisissez un compte")
			if val != "" && val != "actor" && val != "lead" {
				k.ext(item, "compte", k.refs.Users, val)
			}
		case "queue":
			need(a.Queue, "choisissez une file")
			k.queueRef(item, a.Queue)
		case "priority":
			if val != "up" && val != "down" {
				need(val, "choisissez une priorité")
				k.priorityRef(item, val)
			}
		case "comment", "note":
			need(a.Body, "message vide")
		case "notify":
			if a.Template != "" && k.c.Template(a.Template) == nil {
				k.err(item, "%s : modèle inconnu « %s »", at, a.Template)
			} else if a.Template == "" {
				need(a.Title, "modèle ou objet obligatoire")
			}
			if len(a.To) == 0 {
				k.err(item, "%s : aucun destinataire", at)
			}
			for _, to := range a.To {
				if slices.Contains(Recipients, to) {
					continue
				}
				if _, err := mail.ParseAddress(to); err != nil {
					k.err(item, "%s : destinataire invalide « %s »", at, to)
				}
			}
		case "add_tag", "remove_tag":
			need(val, "choisissez une étiquette")
			if val != "" {
				k.tags(item, []string{val})
			}
		case "child_ticket", "linked_change":
			typ := a.Type
			if a.Kind == "linked_change" && typ == "" {
				typ = k.c.Types.Integrations.Fix
			}
			need(a.Title, "titre obligatoire")
			if t := k.c.Type(typ); t == nil || !t.Active {
				k.err(item, "%s : type inconnu ou inactif « %s »", at, typ)
			} else if a.Variant != "" && (t.Variant(a.Variant) == nil || t.Variant(a.Variant).TemplateOnly) {
				k.err(item, "%s : variante inconnue « %s »", at, a.Variant)
			}
			k.queueRef(item, a.Queue)
		case "task":
			need(a.Title, "intitulé obligatoire")
			k.queueRef(item, a.Queue)
		case "link_kb":
			need(a.Ref, "choisissez un article")
			k.ext(item, "article", k.refs.Articles, a.Ref)
		case "run_script":
			need(a.Ref, "choisissez un script")
			k.ext(item, "script", k.refs.Scripts, a.Ref)
		case "deploy_app":
			need(a.Ref, "choisissez une application")
			k.ext(item, "application", k.refs.Apps, a.Ref)
		case "apply_config":
			if a.Ref != "" {
				k.ext(item, "politique de configuration", k.refs.Policies, a.Ref)
			}
		case "webhook":
			need(a.Ref, "choisissez un webhook")
			k.ext(item, "webhook", k.refs.Webhooks, a.Ref)
		case "request_approval":
			if a.Approval == nil {
				k.err(item, "%s : approbation à décrire", at)
			}
			k.approval(item, a.Approval, nil)
		}
	}
}

// Recipients : destinataires symboliques d'une notification.
var Recipients = []string{"requester", "assignee", "queue", "assignee_or_queue", "lead", "approvers"}

// ---------- Workflows ----------

func (k *checker) workflow(w *Workflow) {
	if strings.TrimSpace(w.Label) == "" {
		k.err("", "nom du workflow obligatoire")
	}
	if len(w.Statuses) > 60 || len(w.Transitions) > 300 {
		k.err("", "workflow trop grand (60 statuts et 300 transitions au plus)")
		return
	}
	k.items("Statut", itemsOf(w.Statuses, func(s *Status) Item { return Item{Key: s.Key, Label: s.Label} }))
	initial, finals := "", map[string]bool{}
	for i := range w.Statuses {
		s := &w.Statuses[i]
		k.color(s.Key, s.Color)
		if !slices.Contains(StatusCategories, s.Category) {
			k.err(s.Key, "statut « %s » : choisissez une catégorie d'état", s.Label)
		}
		if !slices.Contains(Purposes, s.Purpose) {
			k.err(s.Key, "statut « %s » : rôle technique inconnu", s.Label)
		}
		if s.Initial {
			if initial != "" {
				k.err(s.Key, "un seul statut initial : « %s » ou « %s »", initial, s.Key)
			}
			initial = s.Key
		}
		if s.Final {
			finals[s.Key] = true
			if s.Category != CatClosed {
				k.err(s.Key, "le statut final « %s » doit être dans la catégorie Clos", s.Label)
			}
		}
		for _, p := range s.Pause {
			if p != "*" && k.c.Counter(p) == nil {
				k.err(s.Key, "statut « %s » : compteur inconnu « %s »", s.Label, p)
			}
		}
		k.approval(s.Key, s.Approval, w)
	}
	if initial == "" {
		k.err("", "choisissez le statut initial")
	}
	if len(finals) == 0 {
		k.err("", "il faut au moins un statut final")
	}
	seen := map[string]bool{}
	next := map[string][]string{}
	for i := range w.Transitions {
		t := &w.Transitions[i]
		if !keyRe.MatchString(t.Key) || seen[t.Key] {
			k.err(t.Key, "transition : clé invalide ou en double « %s »", t.Key)
		}
		seen[t.Key] = true
		if strings.TrimSpace(t.Label) == "" {
			k.err(t.Key, "transition « %s » : libellé obligatoire", t.Key)
		}
		if w.Status(t.To) == nil {
			k.err(t.Key, "transition « %s » : statut d'arrivée inconnu « %s »", t.Label, t.To)
		}
		if len(t.From) == 0 {
			k.err(t.Key, "transition « %s » : statut de départ obligatoire", t.Label)
		}
		for _, f := range t.From {
			if f != "*" && w.Status(f) == nil {
				k.err(t.Key, "transition « %s » : statut de départ inconnu « %s »", t.Label, f)
			}
		}
		for _, s := range w.Statuses {
			if t.Applies(w, s.Key) {
				next[s.Key] = append(next[s.Key], t.To)
			}
		}
		if t.Roles != nil {
			for _, r := range t.Roles.Roles {
				k.ext(t.Key, "rôle", k.refs.Roles, r)
			}
		}
		k.cond(t.Key, t.Conditions)
		for _, f := range t.Required {
			if !k.c.KnownFact(f) {
				k.err(t.Key, "transition « %s » : champ obligatoire inconnu « %s »", t.Label, f)
			}
		}
		k.actions(t.Key, t.Actions, w)
		k.approval(t.Key, t.Approval, nil)
		if t.Approval != nil && t.Approval.RejectedTo != "" && w.Status(t.Approval.RejectedTo) == nil {
			k.err(t.Key, "transition « %s » : statut de refus inconnu", t.Label)
		}
		if t.AutoOnly && len(t.Auto) == 0 {
			k.err(t.Key, "transition « %s » : automatique, mais sans événement", t.Label)
		}
		for _, a := range t.Auto {
			if !slices.Contains(AutoEvents, a.Event) || (a.Event == "delay" && (a.Hours < 1 || a.Hours > 8760)) {
				k.err(t.Key, "transition « %s » : événement automatique invalide", t.Label)
			}
		}
	}
	for _, s := range w.Statuses {
		if s.Approval != nil {
			next[s.Key] = append(next[s.Key], s.Approval.ApprovedTo, s.Approval.RejectedTo)
		}
	}
	for _, t := range w.Transitions {
		if t.Approval != nil && t.Approval.RejectedTo != "" {
			for _, s := range w.Statuses {
				if t.Applies(w, s.Key) {
					next[s.Key] = append(next[s.Key], t.Approval.RejectedTo)
				}
			}
		}
	}
	if initial == "" {
		return
	}
	// Le catalogue crée directement dans un statut dont il désigne les approbateurs.
	for _, s := range w.Statuses {
		if s.Approval != nil && slices.ContainsFunc(s.Approval.Steps, func(x ApprovalStep) bool {
			return slices.ContainsFunc(x.Approvers, func(a Approver) bool { return a.Kind == "catalog" })
		}) {
			next[initial] = append(next[initial], s.Key)
		}
	}
	reach := walk(initial, next)
	finalOK := false
	for _, s := range w.Statuses {
		if !reach[s.Key] {
			k.err(s.Key, "le statut « %s » n'est atteint par aucune transition", s.Label)
			continue
		}
		finalOK = finalOK || finals[s.Key]
		if !finals[s.Key] && len(next[s.Key]) == 0 {
			k.err(s.Key, "le statut « %s » est sans issue : ajoutez une transition ou marquez-le final", s.Label)
		} else if !finals[s.Key] {
			out := walk(s.Key, next)
			if !slices.ContainsFunc(w.Statuses, func(x Status) bool { return finals[x.Key] && out[x.Key] }) {
				k.warn(s.Key, "aucun statut final n'est atteignable depuis « %s »", s.Label)
			}
		}
	}
	if len(finals) > 0 && !finalOK {
		k.err("", "aucun statut final n'est atteignable depuis le statut initial")
	}
}

func walk(from string, next map[string][]string) map[string]bool {
	seen := map[string]bool{from: true}
	todo := []string{from}
	for len(todo) > 0 {
		s := todo[0]
		todo = todo[1:]
		for _, n := range next[s] {
			if !seen[n] {
				seen[n] = true
				todo = append(todo, n)
			}
		}
	}
	return seen
}

// ---------- Règles ----------

func (k *checker) rules() {
	d := &k.c.Rules
	if d.HourlyCap < 1 || d.HourlyCap > 500 {
		k.err("", "plafond d'exécutions par ticket et par heure : entre 1 et 500")
	}
	seen := map[string]bool{}
	for i := range d.Rules {
		r := &d.Rules[i]
		if !keyRe.MatchString(r.Key) || seen[r.Key] || strings.TrimSpace(r.Label) == "" {
			k.err(r.Key, "règle : clé ou libellé invalide « %s »", r.Key)
		}
		seen[r.Key] = true
		k.typeRefs(r.Key, r.Types)
		k.cond(r.Key, r.When)
		t := r.Trigger
		switch {
		case !slices.Contains(TriggerEvents, t.Event):
			k.err(r.Key, "règle « %s » : déclencheur inconnu « %s »", r.Label, t.Event)
		case t.Event == "field_changed" && !k.c.KnownFact(t.Field):
			k.err(r.Key, "règle « %s » : champ surveillé inconnu « %s »", r.Label, t.Field)
		case t.Event == "delay" && (t.Hours < 1 || t.Hours > 8760 || !slices.Contains([]string{"update", "status", "requester_reply", "agent_reply", "created"}, t.Since)):
			k.err(r.Key, "règle « %s » : délai de 1 à 8760 heures, depuis un événement connu", r.Label)
		case t.Event == "sla" && t.Counter != "" && k.c.Counter(t.Counter) == nil:
			k.err(r.Key, "règle « %s » : compteur inconnu « %s »", r.Label, t.Counter)
		}
		if t.Event == "sla" && t.Pct > 0 && t.Pct != 100 && !slices.ContainsFunc(k.c.SLA.Policies, func(p Policy) bool {
			return slices.ContainsFunc(p.Thresholds, func(x Threshold) bool { return x.Pct == t.Pct })
		}) {
			k.warn(r.Key, "règle « %s » : aucune politique SLA ne surveille le seuil de %d %%", r.Label, t.Pct)
		}
		if len(r.Actions) == 0 {
			k.err(r.Key, "règle « %s » : aucune action", r.Label)
		}
		k.actions(r.Key, r.Actions, nil)
		if r.Enabled && r.loops() {
			k.warn(r.Key, "la règle « %s » peut se redéclencher elle-même : la chaîne sera coupée après %d exécutions", r.Label, MaxDepth)
		}
	}
}

// MaxDepth : enchaînements de règles permis à partir d'un même événement.
const MaxDepth = 5

// loops : une action de la règle produit-elle son propre déclencheur ?
func (r *Rule) loops() bool {
	for _, a := range r.Actions {
		switch r.Trigger.Event {
		case "updated":
			if slices.Contains([]string{"set_field", "transition", "assign", "unassign", "queue", "priority", "add_tag", "remove_tag"}, a.Kind) {
				return true
			}
		case "field_changed":
			field := map[string]string{"set_field": a.Field, "assign": "assignee", "unassign": "assignee", "queue": "queue", "priority": "priority",
				"add_tag": "tags", "remove_tag": "tags", "transition": "status"}[a.Kind]
			if field == r.Trigger.Field {
				return true
			}
		case "status_changed":
			if a.Kind == "transition" {
				return true
			}
		case "commented":
			if (a.Kind == "comment" && r.Trigger.Kind != "internal") || (a.Kind == "note" && r.Trigger.Kind != "public") {
				return true
			}
		case "created":
			if a.Kind == "child_ticket" && (len(r.Types) == 0 || slices.Contains(r.Types, a.Type)) {
				return true
			}
		}
	}
	return false
}
