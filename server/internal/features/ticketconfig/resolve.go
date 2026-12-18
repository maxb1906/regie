package ticketconfig

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// ---------- Priorité ----------

// PriorityFor : priorité de la matrice (celle du type, sinon la commune).
func (c *Config) PriorityFor(typ string, impact, urgency int) string {
	p := &c.Priorities
	cell := Cell(impact, urgency)
	for _, m := range []Matrix{p.ByType[typ], p.Matrix} {
		if l := c.Live(m[cell]); l != nil {
			return l.Key
		}
	}
	if l := c.Live(p.Fallback); l != nil {
		return l.Key
	}
	if l := c.LevelAt(1); l != nil {
		return l.Key
	}
	return ""
}

// HasLevel : niveau d'impact ou d'urgence en service.
func HasLevel(list []Level, v int) bool {
	return slices.ContainsFunc(list, func(l Level) bool { return l.Value == v && !l.Archived })
}

// ---------- SLA ----------

// PolicyFor choisit la politique, du plus précis au plus général, et dit pourquoi.
func (c *Config) PolicyFor(typ, queue string) (*Policy, string) {
	live := func(p *Policy) bool { return p != nil && !p.Archived }
	if q := c.Queue(queue); q != nil && q.Policy != "" {
		if p := c.Policy(q.Policy); live(p) {
			return p, "politique propre à la file « " + q.Label + " »"
		}
	}
	find := func(byType, byQueue bool) *Policy {
		for i := range c.SLA.Policies {
			p := &c.SLA.Policies[i]
			if p.Archived || (len(p.Types) > 0) != byType || (len(p.Queues) > 0) != byQueue {
				continue
			}
			if (!byType || slices.Contains(p.Types, typ)) && (!byQueue || slices.Contains(p.Queues, queue)) && (byType || byQueue) {
				return p
			}
		}
		return nil
	}
	if p := find(true, true); p != nil {
		return p, "file et type"
	}
	if p := find(true, false); p != nil {
		return p, "type de ticket"
	}
	if p := find(false, true); p != nil {
		return p, "file"
	}
	for i := range c.SLA.Policies {
		if c.SLA.Policies[i].Default && !c.SLA.Policies[i].Archived {
			return &c.SLA.Policies[i], "politique par défaut"
		}
	}
	return nil, "aucune politique SLA pour ce type"
}

// Target : délai et calendrier d'un compteur. Le calendrier vient de l'objectif,
// sinon de la politique, de la file, du type, enfin du calendrier par défaut.
func (c *Config) Target(p *Policy, counter, typ, queue, priority string) (int, string) {
	minutes, cal := 0, ""
	for _, t := range p.Targets {
		if t.Counter == counter && t.Priority == priority {
			minutes, cal = t.Minutes, t.Calendar
		}
	}
	if cal == "" {
		cal = p.Calendar
	}
	if q := c.Queue(queue); cal == "" && q != nil {
		cal = q.Calendar
	}
	if t := c.Type(typ); cal == "" && t != nil {
		cal = t.Calendar
	}
	if cal == "" {
		cal = c.SLA.DefaultCalendar
	}
	return minutes, cal
}

// ---------- Routage ----------

// Routing : résultat du routage.
type Routing struct {
	Queue    string   `json:"queue"`
	Priority string   `json:"priority,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Reason   string   `json:"reason"`
	Rule     string   `json:"rule,omitempty"`
}

// Accepts : la file prend-elle ce type de ticket ?
func (q *Queue) Accepts(typ string) bool {
	return q != nil && !q.Archived && (len(q.Types) == 0 || slices.Contains(q.Types, typ))
}

// Route : première règle qui correspond, sinon la file de la catégorie, sinon la
// file par défaut.
func (c *Config) Route(f Facts) Routing {
	typ := Str(f["type"])
	for i := range c.Routing.Rules {
		r := &c.Routing.Rules[i]
		if !r.Enabled || !c.Queue(r.Queue).Accepts(typ) || !r.When.Match(f) {
			continue
		}
		return Routing{Queue: r.Queue, Priority: r.Priority, Tags: r.Tags, Rule: r.Key, Reason: "règle de routage « " + r.Label + " »"}
	}
	for _, k := range List(f["category"]) {
		if cat := c.Category(k); cat != nil && c.Queue(cat.Queue).Accepts(typ) {
			return Routing{Queue: cat.Queue, Reason: "catégorie « " + cat.Label + " »"}
		}
	}
	if q := c.Queue(c.Queues.Default); q != nil && !q.Archived {
		return Routing{Queue: q.Key, Reason: "file par défaut"}
	}
	for _, q := range c.Queues.Queues {
		if !q.Archived {
			return Routing{Queue: q.Key, Reason: "première file"}
		}
	}
	return Routing{Reason: "aucune file"}
}

// ---------- Numérotation ----------

var digits = regexp.MustCompile(`\{N+\}`)

// CheckFormat : le format de numéro doit contenir un seul bloc {N…}.
func CheckFormat(t *TicketType) error {
	if len(digits.FindAllString(t.Format, -1)) != 1 {
		return fmt.Errorf("le format de « %s » doit contenir un bloc {NNNNNN}", t.Label)
	}
	rest := digits.ReplaceAllString(t.Format, "")
	for _, v := range []string{"{PREFIXE}", "{AAAA}", "{MM}"} {
		rest = strings.ReplaceAll(rest, v, "")
	}
	if strings.ContainsAny(rest, "{} \t\n/?#%") {
		return fmt.Errorf("le format de « %s » contient un élément inconnu : %s", t.Label, rest)
	}
	if t.YearlyReset && !strings.Contains(t.Format, "{AAAA}") {
		return fmt.Errorf("la remise à zéro annuelle de « %s » demande {AAAA} dans le format", t.Label)
	}
	return nil
}

// FormatRef compose une référence (majuscules).
func FormatRef(t *TicketType, n int64, now time.Time) string {
	s := strings.NewReplacer("{PREFIXE}", t.Prefix, "{AAAA}", now.Format("2006"), "{MM}", now.Format("01")).Replace(t.Format)
	s = digits.ReplaceAllStringFunc(s, func(m string) string { return fmt.Sprintf("%0*d", len(m)-2, n) })
	return strings.ToUpper(s)
}

// CounterScope : compteur de numéros du type (par année s'il est remis à zéro).
func CounterScope(t *TicketType, now time.Time) string {
	if t.YearlyReset {
		return t.Key + ":" + now.Format("2006")
	}
	return t.Key
}

// ---------- Transitions ----------

// Who : qui regarde le ticket.
type Who struct {
	Admin       bool
	Write       bool // tickets.write
	Role        string
	Assignee    bool
	QueueMember bool
	Approver    bool
	Requester   bool // depuis le portail
}

// Applies : la transition part-elle de ce statut ?
func (t *Transition) Applies(w *Workflow, status string) bool {
	if t.To == status {
		return false
	}
	if slices.Contains(t.From, status) {
		return true
	}
	s := w.Status(status)
	return slices.Contains(t.From, "*") && (s == nil || s.Approval == nil)
}

// Permits : la personne a-t-elle le droit de déclencher la transition ?
func (t *Transition) Permits(who Who) bool {
	if who.Requester {
		return t.Roles != nil && t.Roles.Requester
	}
	if who.Admin {
		return t.Roles.Empty() || !t.Roles.onlyRequester()
	}
	if t.Roles.Empty() {
		return who.Write
	}
	r := t.Roles
	return slices.Contains(r.Roles, who.Role) || (r.Assignee && who.Assignee) || (r.QueueMembers && who.QueueMember) || (r.Approvers && who.Approver)
}

func (r *TransitionRoles) onlyRequester() bool {
	return r.Requester && len(r.Roles) == 0 && !r.Assignee && !r.QueueMembers && !r.Approvers
}

// Choice : transition proposée sur un ticket.
type Choice struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	To       string   `json:"to"`
	ToLabel  string   `json:"to_label"`
	Category string   `json:"category"`
	Menu     bool     `json:"menu"`
	Allowed  bool     `json:"allowed"`
	Reason   string   `json:"reason,omitempty"`
	Required []string `json:"required"`
	Approval bool     `json:"approval,omitempty"`
}

// Unmet : raison pour laquelle les conditions refusent la transition ("" = remplies).
func (t *Transition) Unmet(f Facts) string {
	if t.Conditions.Match(f) {
		return ""
	}
	if t.UnmetMessage != "" {
		return t.UnmetMessage
	}
	return "Les conditions de « " + t.Label + " » ne sont pas remplies"
}

// Missing : champs obligatoires non renseignés.
func (t *Transition) Missing(f Facts) []string {
	out := []string{}
	for _, k := range t.Required {
		if !IsSet(f[k]) {
			out = append(out, k)
		}
	}
	return out
}

// Choices : transitions manuelles offertes depuis un statut. Celles dont les
// conditions ne sont pas remplies sont grisées avec la raison, ou masquées.
func (c *Config) Choices(w *Workflow, status string, f Facts, who Who) []Choice {
	out := []Choice{}
	if w == nil {
		return out
	}
	for i := range w.Transitions {
		t := &w.Transitions[i]
		if t.AutoOnly || !t.Applies(w, status) || !t.Permits(who) {
			continue
		}
		ch := Choice{Key: t.Key, Label: t.Label, To: t.To, Menu: t.Menu, Allowed: true, Required: append([]string{}, t.Required...), Approval: t.Approval != nil}
		if s := w.Status(t.To); s != nil {
			ch.ToLabel, ch.Category = s.Label, s.Category
			if who.Requester {
				ch.ToLabel = s.PublicLabel()
			}
		}
		if why := t.Unmet(f); why != "" {
			if t.HideUnmet {
				continue
			}
			ch.Allowed, ch.Reason = false, why
		}
		out = append(out, ch)
	}
	return out
}

// PathTo : transition à emprunter pour atteindre un statut. Une transition
// bloquée n'est rendue, avec sa raison, que si aucune autre ne convient.
func (w *Workflow) PathTo(from, to string, f Facts, who Who) (*Transition, error) {
	var blocked error
	for i := range w.Transitions {
		t := &w.Transitions[i]
		if t.To != to || t.AutoOnly || !t.Applies(w, from) {
			continue
		}
		if !t.Permits(who) {
			if blocked == nil {
				blocked = fmt.Errorf("vous n'avez pas le droit de déclencher « %s »", t.Label)
			}
			continue
		}
		if why := t.Unmet(f); why != "" {
			blocked = fmt.Errorf("%s", why)
			continue
		}
		return t, nil
	}
	if blocked != nil {
		return nil, blocked
	}
	label := func(k string) string {
		if s := w.Status(k); s != nil {
			return s.Label
		}
		return k
	}
	return nil, fmt.Errorf("aucune transition de « %s » vers « %s »", label(from), label(to))
}

// AutoFor : transitions déclenchées par un événement depuis ce statut.
func (w *Workflow) AutoFor(status, event string, f Facts) *Transition {
	if w == nil {
		return nil
	}
	for i := range w.Transitions {
		t := &w.Transitions[i]
		if t.Applies(w, status) && slices.ContainsFunc(t.Auto, func(a AutoTrigger) bool { return a.Event == event }) && t.Conditions.Match(f) && len(t.Missing(f)) == 0 {
			return t
		}
	}
	return nil
}

// ---------- Approbations ----------

// Outcome : issue d'une étape (« » = en cours).
func (s *ApprovalStep) Outcome(yes, no, pending int) string {
	total := yes + no + pending
	need := 1
	switch s.Rule {
	case "all":
		need = total
	case "quorum":
		need = min(max(s.Quorum, 1), total)
	}
	switch {
	case no > 0 && s.Veto:
		return "rejected"
	case yes >= need && total > 0:
		return "approved"
	case pending == 0 || yes+pending < need:
		return "rejected"
	}
	return ""
}

// ---------- Règles ----------

// Event : événement soumis au moteur de règles.
type Event struct {
	Name    string   `json:"name"`
	Fields  []string `json:"fields,omitempty"` // champs modifiés
	Kind    string   `json:"kind,omitempty"`   // commentaire : public | internal
	By      string   `json:"by,omitempty"`     // commentaire : requester | agent
	Counter string   `json:"counter,omitempty"`
	Pct     int      `json:"pct,omitempty"`
}

// Hits : le déclencheur correspond-il à l'événement ?
func (t *Trigger) Hits(ev Event) bool {
	switch t.Event {
	case "field_changed":
		return (ev.Name == "updated" || ev.Name == "status_changed") && slices.Contains(ev.Fields, t.Field)
	case "commented":
		return ev.Name == "commented" && (t.Kind == "" || t.Kind == ev.Kind) && (t.By == "" || t.By == ev.By)
	case "sla":
		return ev.Name == "sla" && (t.Counter == "" || t.Counter == ev.Counter) && (t.Pct == 0 || t.Pct == ev.Pct)
	case "updated":
		return ev.Name == "updated" || ev.Name == "status_changed"
	}
	return t.Event == ev.Name
}

// Matches : la règle s'applique-t-elle ? Le motif sert au journal et au simulateur.
func (r *Rule) Matches(ev Event, f Facts) (bool, string) {
	switch {
	case !r.Enabled:
		return false, "règle désactivée"
	case len(r.Types) > 0 && !slices.Contains(r.Types, Str(f["type"])):
		return false, "type non concerné"
	case !r.Trigger.Hits(ev):
		return false, "déclencheur différent"
	case !r.When.Match(f):
		return false, "conditions non remplies"
	}
	return true, ""
}

// ---------- Messages ----------

var placeholder = regexp.MustCompile(`\{\{\s*([a-z0-9_.]+)\s*\}\}`)

// TemplateVars : variables des modèles.
var TemplateVars = []Fact{
	{"ticket.ref", "Référence"}, {"ticket.title", "Titre"}, {"ticket.description", "Description"}, {"ticket.type", "Type"}, {"ticket.type_min", "Type en minuscules"},
	{"ticket.status", "Statut"}, {"ticket.priority", "Priorité (P1…)"}, {"ticket.priority_label", "Priorité en toutes lettres"}, {"ticket.category", "Catégorie"},
	{"ticket.queue", "File"}, {"ticket.assignee", "Assigné"}, {"ticket.requester", "Demandeur"}, {"ticket.creator", "Créé par"},
	{"ticket.resolution", "Résolution"}, {"ticket.window", "Fenêtre et risque (changement)"}, {"ticket.url", "Lien console"}, {"ticket.portal_url", "Lien portail"},
	{"message", "Message ou événement"},
}

// Render remplace les variables ; une variable inconnue devient vide.
func Render(tpl string, vars map[string]string) string {
	return strings.TrimSpace(placeholder.ReplaceAllStringFunc(tpl, func(m string) string {
		return vars[placeholder.FindStringSubmatch(m)[1]]
	}))
}

// CheckTemplate refuse une variable inconnue.
func (c *Config) CheckTemplate(tpl string) error {
	for _, m := range placeholder.FindAllStringSubmatch(tpl, -1) {
		k := m[1]
		if cf, ok := strings.CutPrefix(k, "cf."); ok && c.Field(cf) != nil {
			continue
		}
		if !slices.ContainsFunc(TemplateVars, func(f Fact) bool { return f.Key == k }) {
			return fmt.Errorf("variable inconnue : {{%s}}", k)
		}
	}
	return nil
}
