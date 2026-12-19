package ticketconfig

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// SimStep : étape jouée après la création.
type SimStep struct {
	Do     string         `json:"do"` // transition | agent_reply | requester_reply | assign | approve | reject | wait | tasks_done | children_closed
	Key    string         `json:"key,omitempty"`
	Hours  float64        `json:"hours,omitempty"`
	Fields map[string]any `json:"fields,omitempty"`
}

// SimInput : ticket fictif.
type SimInput struct {
	Type          string         `json:"type"`
	Variant       string         `json:"variant,omitempty"`
	Title         string         `json:"title"`
	Description   string         `json:"description,omitempty"`
	Impact        int            `json:"impact,omitempty"`
	Urgency       int            `json:"urgency,omitempty"`
	Priority      string         `json:"priority,omitempty"` // forcée
	Queue         string         `json:"queue,omitempty"`    // choisie à la main
	Category      string         `json:"category,omitempty"`
	Source        string         `json:"source,omitempty"`
	Requester     string         `json:"requester,omitempty"`
	RequesterName string         `json:"requester_name,omitempty"`
	Department    string         `json:"department,omitempty"`
	Site          string         `json:"site,omitempty"`
	Service       string         `json:"service,omitempty"`
	CI            string         `json:"ci,omitempty"`
	CIClass       string         `json:"ci_class,omitempty"`
	CICriticality string         `json:"ci_criticality,omitempty"`
	CatalogItem   string         `json:"catalog_item,omitempty"`
	Tags          []string       `json:"tags,omitempty"`
	Custom        map[string]any `json:"custom,omitempty"`
	Facts         Facts          `json:"facts,omitempty"` // autres champs (plans, gel…)
	At            *time.Time     `json:"at,omitempty"`
	Steps         []SimStep      `json:"steps,omitempty"`
}

// SimRule : règle examinée et son résultat.
type SimRule struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Matched bool     `json:"matched"`
	Reason  string   `json:"reason,omitempty"`
	Actions []string `json:"actions,omitempty"`
}

// SimFrame : état du ticket après une étape.
type SimFrame struct {
	Label       string    `json:"label"`
	At          time.Time `json:"at"`
	Status      string    `json:"status"`
	StatusLabel string    `json:"status_label"`
	Public      string    `json:"status_public"`
	Category    string    `json:"status_category"`
	Priority    string    `json:"priority"`
	Queue       string    `json:"queue"`
	Tags        []string  `json:"tags"`
	Clocks      []Clock   `json:"clocks"`
	Choices     []Choice  `json:"choices"`
	Requester   []Choice  `json:"requester_choices"`
	Approval    *Approval `json:"approval,omitempty"`
	Actions     []string  `json:"actions"` // effets de la transition et des seuils SLA
	Rules       []SimRule `json:"rules"`
	Error       string    `json:"error,omitempty"`
}

// SimResult : déroulé complet. Le simulateur n'écrit et n'exécute rien.
type SimResult struct {
	Ref          string     `json:"ref"`
	Workflow     string     `json:"workflow"`
	Routing      Routing    `json:"routing"`
	Priority     string     `json:"priority"`
	PriorityWhy  string     `json:"priority_reason"`
	Policy       string     `json:"policy"`
	PolicyWhy    string     `json:"policy_reason"`
	Fields       []SimField `json:"fields"`
	Frames       []SimFrame `json:"frames"`
	InvalidInput string     `json:"invalid_input,omitempty"`
}

// SimField : champ personnalisé du formulaire.
type SimField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Portal   string `json:"portal"`
	Shown    bool   `json:"shown"`
}

// Shift : priorité voisine, plus haute (« up ») ou plus basse (« down »).
func (c *Config) Shift(key, dir string) string {
	r := c.Rank(key)
	if dir == "up" {
		r--
	} else {
		r++
	}
	if l := c.LevelAt(r); l != nil && r > 0 {
		return l.Key
	}
	return key
}

// ActionLabel décrit une action pour le journal et le simulateur.
func (c *Config) ActionLabel(a *Action) string {
	val := Str(a.Value)
	queue := func(k string) string {
		if q := c.Queue(k); q != nil {
			return q.Label
		}
		return k
	}
	switch a.Kind {
	case "set_field":
		return c.FactLabel(a.Field) + " = " + val
	case "transition":
		return "Passer au statut « " + c.statusLabel(val) + " »"
	case "assign":
		switch val {
		case "actor":
			return "Assigner à la personne qui agit"
		case "lead":
			return "Assigner au responsable de la file"
		}
		return "Assigner à " + val
	case "unassign":
		return "Retirer l'assignation"
	case "queue":
		return "Placer dans la file « " + queue(a.Queue) + " »"
	case "priority":
		switch val {
		case "up":
			return "Augmenter la priorité"
		case "down":
			return "Baisser la priorité"
		}
		if l := c.Level(val); l != nil {
			val = l.Label
		}
		return "Priorité : " + val
	case "comment":
		return "Réponse au demandeur"
	case "note":
		return "Note interne"
	case "notify":
		what := a.Title
		if t := c.Template(a.Template); t != nil {
			what = t.Label
		}
		return "E-mail « " + what + " » à " + strings.Join(a.To, ", ")
	case "add_tag":
		return "Ajouter l'étiquette " + val
	case "remove_tag":
		return "Retirer l'étiquette " + val
	case "child_ticket":
		return "Créer le ticket enfant « " + a.Title + " »"
	case "task":
		return "Créer la tâche « " + a.Title + " »"
	case "linked_change":
		return "Créer le changement lié « " + a.Title + " »"
	case "link_kb":
		return "Lier l'article " + a.Ref
	case "run_script":
		return "Exécuter le script « " + a.Ref + " » sur la machine du ticket"
	case "deploy_app":
		return "Déployer « " + a.Ref + " » sur la machine du ticket"
	case "apply_config":
		return "Appliquer la configuration sur la machine du ticket"
	case "webhook":
		return "Appeler le webhook « " + a.Ref + " »"
	case "request_approval":
		return "Demander une approbation"
	case "ai_summary":
		return "Résumer le ticket avec l'assistant"
	}
	return a.Kind
}

func (c *Config) statusLabel(key string) string {
	for _, w := range c.Workflows {
		if s := w.Status(key); s != nil {
			return s.Label
		}
	}
	return key
}

// sim : ticket fictif en cours de simulation.
type sim struct {
	c      *Config
	typ    *TicketType
	w      *Workflow
	f      Facts
	now    time.Time
	clocks []Clock
	policy *Policy
	frame  *SimFrame
	runs   int
}

func (s *sim) str(k string) string { return Str(s.f[k]) }

func (s *sim) retarget() {
	s.policy, _ = s.c.PolicyFor(s.typ.Key, s.str("queue"))
	s.clocks = s.c.Retarget(s.clocks, s.policy, s.typ.Key, s.str("queue"), s.str("priority"), s.now)
}

func (s *sim) setStatus(to string) {
	from, next := s.w.Status(s.str("status")), s.w.Status(to)
	s.f["status"], s.f["status_category"] = to, next.Category
	s.clocks = s.c.Tick(s.clocks, ClockEvent{Kind: "status", From: from, Status: next, Agent: true}, s.now)
}

// apply reporte l'effet des actions simples ; les autres sont seulement décrites.
func (s *sim) apply(list []Action, depth int) []string {
	out := []string{}
	for i := range list {
		a := &list[i]
		label := s.c.ActionLabel(a)
		val := Str(a.Value)
		changed := ""
		switch a.Kind {
		case "set_field":
			s.f[a.Field], changed = a.Value, a.Field
		case "queue":
			s.f["queue"], changed = a.Queue, "queue"
			s.retarget()
		case "priority":
			if val == "up" || val == "down" {
				val = s.c.Shift(s.str("priority"), val)
			}
			s.f["priority"], changed = val, "priority"
			s.retarget()
		case "assign":
			s.f["assignee"], changed = val, "assignee"
		case "unassign":
			s.f["assignee"], changed = "", "assignee"
		case "add_tag":
			if t := List(s.f["tags"]); !slices.Contains(t, val) {
				s.f["tags"], changed = append(slices.Clone(t), val), "tags"
			}
		case "remove_tag":
			s.f["tags"], changed = slices.DeleteFunc(slices.Clone(List(s.f["tags"])), func(x string) bool { return x == val }), "tags"
		case "transition":
			t, err := s.w.PathTo(s.str("status"), val, s.f, Who{Admin: true})
			if err != nil {
				label += " — refusé : " + err.Error()
			} else {
				out = append(out, label)
				out = append(out, s.move(t, depth+1)...)
				continue
			}
		case "run_script", "deploy_app", "apply_config":
			label += " (non exécuté)"
		}
		out = append(out, label)
		if changed != "" {
			s.rules(Event{Name: "updated", Fields: []string{changed}}, depth+1)
		}
	}
	return out
}

func (s *sim) move(t *Transition, depth int) []string {
	if t.Approval != nil {
		s.frame.Approval = t.Approval
		return []string{"Approbation demandée avant « " + s.c.statusLabel(t.To) + " »"}
	}
	s.setStatus(t.To)
	out := s.apply(t.Actions, depth)
	s.rules(Event{Name: "status_changed", Fields: []string{"status", "status_category"}}, depth)
	return out
}

func (s *sim) rules(ev Event, depth int) {
	for i := range s.c.Rules.Rules {
		r := &s.c.Rules.Rules[i]
		ok, why := r.Matches(ev, s.f)
		if !ok && (why == "déclencheur différent" || depth > 0) {
			continue
		}
		run := SimRule{Key: r.Key, Label: r.Label, Matched: ok, Reason: why}
		if ok && (depth >= MaxDepth || s.runs >= max(s.c.Rules.HourlyCap, 1)) {
			run.Matched, run.Reason = false, "garde-fou : chaîne ou plafond horaire atteint"
			s.frame.Rules = append(s.frame.Rules, run)
			return
		}
		at := len(s.frame.Rules)
		s.frame.Rules = append(s.frame.Rules, run)
		if ok {
			s.runs++
			s.frame.Rules[at].Actions = s.apply(r.Actions, depth)
			if r.Stop {
				s.skipped(ev, r.Label, i+1, depth)
				return
			}
		}
	}
}

// skipped liste les règles qui auraient répondu sans l'arrêt demandé par une autre.
func (s *sim) skipped(ev Event, by string, from, depth int) {
	if depth > 0 {
		return
	}
	for _, r := range s.c.Rules.Rules[from:] {
		if ok, _ := r.Matches(ev, s.f); ok {
			s.frame.Rules = append(s.frame.Rules, SimRule{Key: r.Key, Label: r.Label, Reason: "arrêt demandé par « " + by + " »"})
		}
	}
}

func (s *sim) close() {
	st := s.w.Status(s.str("status"))
	fr := s.frame
	fr.At, fr.Status, fr.StatusLabel, fr.Public, fr.Category = s.now, st.Key, st.Label, st.PublicLabel(), st.Category
	fr.Priority, fr.Queue, fr.Tags = s.str("priority"), s.str("queue"), append([]string{}, List(s.f["tags"])...)
	fr.Clocks = slices.Clone(s.clocks)
	for i := range fr.Clocks {
		if cn := s.c.Counter(fr.Clocks[i].Counter); cn != nil {
			fr.Clocks[i].Label = cn.Label
		}
	}
	fr.Choices = s.c.Choices(s.w, st.Key, s.f, Who{Admin: true, Write: true})
	fr.Requester = s.c.Choices(s.w, st.Key, s.f, Who{Requester: true})
	if fr.Approval == nil {
		fr.Approval = st.Approval
	}
}

// wait fait avancer l'horloge et joue les seuils SLA et délais franchis.
func (s *sim) wait(until time.Time) {
	entered := s.now
	s.now = until
	for i := range s.clocks {
		k := &s.clocks[i]
		pct := k.Fire(s.policy, until)
		if pct == 0 {
			continue
		}
		label := k.Counter
		if cn := s.c.Counter(k.Counter); cn != nil {
			label = cn.Label
		}
		s.frame.Actions = append(s.frame.Actions, fmt.Sprintf("SLA « %s » : %d %%", label, pct))
		s.frame.Actions = append(s.frame.Actions, s.apply(s.policy.ActionsAt(k.Counter, pct), 0)...)
		s.rules(Event{Name: "sla", Counter: k.Counter, Pct: pct}, 0)
	}
	hours := until.Sub(entered).Hours()
	if t := s.w.AutoFor(s.str("status"), "delay", s.f); t != nil && slices.ContainsFunc(t.Auto, func(a AutoTrigger) bool { return a.Event == "delay" && hours >= float64(a.Hours) }) {
		s.frame.Actions = append(s.frame.Actions, "Transition automatique « "+t.Label+" »")
		s.frame.Actions = append(s.frame.Actions, s.move(t, 0)...)
	}
	for i := range s.c.Rules.Rules {
		r := &s.c.Rules.Rules[i]
		if r.Trigger.Event != "delay" || hours < float64(r.Trigger.Hours) {
			continue
		}
		ok, why := r.Matches(Event{Name: "delay"}, s.f)
		at := len(s.frame.Rules)
		s.frame.Rules = append(s.frame.Rules, SimRule{Key: r.Key, Label: r.Label, Matched: ok, Reason: why})
		if ok {
			s.frame.Rules[at].Actions = s.apply(r.Actions, 0)
		}
	}
}

func (s *sim) auto(event string) {
	if t := s.w.AutoFor(s.str("status"), event, s.f); t != nil {
		s.frame.Actions = append(s.frame.Actions, "Transition automatique « "+t.Label+" »")
		s.frame.Actions = append(s.frame.Actions, s.move(t, 0)...)
	}
}

func (s *sim) step(st SimStep) error {
	for k, v := range st.Fields {
		if s.c.KnownFact(k) && k != "status" && k != "status_category" && k != "type" {
			s.f[k] = v
		}
	}
	switch st.Do {
	case "transition":
		i := slices.IndexFunc(s.w.Transitions, func(t Transition) bool { return t.Key == st.Key && t.Applies(s.w, s.str("status")) })
		if i < 0 {
			return fmt.Errorf("la transition « %s » ne part pas du statut courant", st.Key)
		}
		t := &s.w.Transitions[i]
		s.frame.Label = t.Label
		if why := t.Unmet(s.f); why != "" {
			return fmt.Errorf("%s", why)
		}
		if m := t.Missing(s.f); len(m) > 0 {
			labels := []string{}
			for _, k := range m {
				labels = append(labels, s.c.FactLabel(k))
			}
			return fmt.Errorf("à compléter : %s", strings.Join(labels, ", "))
		}
		s.frame.Actions = append(s.frame.Actions, s.move(t, 0)...)
	case "agent_reply":
		s.frame.Label = "Réponse d'un technicien"
		s.clocks = s.c.Tick(s.clocks, ClockEvent{Kind: "first_reply", Agent: true}, s.now)
		s.rules(Event{Name: "commented", Kind: "public", By: "agent"}, 0)
	case "requester_reply":
		s.frame.Label = "Réponse du demandeur"
		s.auto("requester_reply")
		s.rules(Event{Name: "commented", Kind: "public", By: "requester"}, 0)
	case "assign":
		s.frame.Label = "Assignation"
		s.f["assignee"] = "technicien"
		s.clocks = s.c.Tick(s.clocks, ClockEvent{Kind: "assigned", Agent: true}, s.now)
		s.rules(Event{Name: "updated", Fields: []string{"assignee"}}, 0)
	case "approve", "reject":
		cur := s.w.Status(s.str("status"))
		word, event := "approved", "approval_approved"
		s.frame.Label = "Approbation accordée"
		if st.Do == "reject" {
			word, event, s.frame.Label = "rejected", "approval_rejected", "Approbation refusée"
		}
		if cur.Approval == nil {
			return fmt.Errorf("le statut « %s » n'attend aucune approbation", cur.Label)
		}
		s.f["approval_state"] = word
		to := cur.Approval.ApprovedTo
		if st.Do == "reject" {
			to = cur.Approval.RejectedTo
		}
		s.setStatus(to)
		s.rules(Event{Name: "status_changed", Fields: []string{"status", "status_category"}}, 0)
		s.rules(Event{Name: event}, 0)
	case "tasks_done", "children_closed":
		s.frame.Label = "Toutes les tâches sont faites"
		name := "tasks_done"
		s.f["open_tasks"] = 0
		if st.Do == "children_closed" {
			s.frame.Label, name = "Tous les tickets enfants sont clos", "child_closed"
			s.f["open_children"] = 0
		}
		s.auto(st.Do)
		s.rules(Event{Name: name}, 0)
	case "wait":
		h := min(max(st.Hours, 0), 24*365)
		s.frame.Label = fmt.Sprintf("%s h plus tard", Str(h))
		s.wait(s.now.Add(time.Duration(h * float64(time.Hour))))
	default:
		return fmt.Errorf("étape inconnue : « %s »", st.Do)
	}
	return nil
}

// Simulate déroule un ticket fictif sur une configuration.
func Simulate(c *Config, in SimInput, now time.Time) (*SimResult, error) {
	if in.At != nil {
		now = *in.At
	}
	typ := c.Type(in.Type)
	if typ == nil {
		return nil, fmt.Errorf("type inconnu : « %s »", in.Type)
	}
	w := c.Workflows[typ.WorkflowKey(in.Variant)]
	if w == nil || w.Initial() == nil {
		return nil, fmt.Errorf("le type « %s » n'a pas de workflow utilisable", typ.Label)
	}
	if len(in.Steps) > 50 {
		return nil, fmt.Errorf("50 étapes au plus")
	}
	if in.Impact == 0 {
		in.Impact = c.Priorities.DefaultImpact
	}
	if in.Urgency == 0 {
		in.Urgency = c.Priorities.DefaultUrgency
	}
	if in.Source == "" {
		in.Source = "console"
	}
	if in.Variant == "" {
		in.Variant = typ.DefaultVariant
	}
	start := w.Initial()
	f := Facts{}
	for k, v := range in.Facts {
		if c.KnownFact(k) {
			f[k] = v
		}
	}
	maps.Copy(f, Facts{"type": typ.Key, "variant": in.Variant, "title": in.Title, "description": in.Description, "text": in.Title + "\n" + in.Description,
		"impact": in.Impact, "urgency": in.Urgency, "category": c.CategoryPath(in.Category), "source": in.Source, "requester": in.Requester,
		"requester_name": in.RequesterName, "department": in.Department, "site": in.Site, "service": in.Service, "ci": in.CI, "ci_class": in.CIClass,
		"ci_criticality": in.CICriticality, "catalog_item": in.CatalogItem, "tags": slices.Clone(in.Tags), "status": start.Key, "status_category": start.Category})
	res := &SimResult{Ref: FormatRef(typ, 1, now), Workflow: w.Label, Fields: []SimField{}, Frames: []SimFrame{}}

	custom, _, err := c.CleanFields(typ.Key, in.Category, nil, c.Defaults(typ.Key, in.Category, in.Custom), false, true, f)
	if err != nil {
		res.InvalidInput = err.Error()
		custom = in.Custom
	}
	for k, v := range custom {
		f["cf."+k] = v
	}
	for i := range c.Fields.Fields {
		fl := &c.Fields.Fields[i]
		if !fl.Archived && fl.Applies(c, typ.Key, in.Category) {
			res.Fields = append(res.Fields, SimField{Key: fl.Key, Label: fl.Label, Required: fl.Required, Portal: fl.Portal, Shown: c.Shown(fl, typ.Key, f)})
		}
	}

	res.Priority, res.PriorityWhy = c.PriorityFor(typ.Key, in.Impact, in.Urgency), "matrice impact × urgence"
	if cat := c.Category(in.Category); cat != nil && c.Live(cat.Priority) != nil {
		res.Priority, res.PriorityWhy = c.Live(cat.Priority).Key, "catégorie « "+cat.Label+" »"
	}
	f["priority"] = res.Priority
	res.Routing = c.Route(f)
	if in.Queue != "" {
		res.Routing = Routing{Queue: in.Queue, Reason: "file choisie à la main"}
	}
	if l := c.Live(res.Routing.Priority); l != nil {
		res.Priority, res.PriorityWhy = l.Key, res.Routing.Reason
	}
	if l := c.Live(in.Priority); l != nil {
		res.Priority, res.PriorityWhy = l.Key, "priorité forcée"
	}
	f["priority"], f["queue"] = res.Priority, res.Routing.Queue
	for _, t := range res.Routing.Tags {
		if l := List(f["tags"]); !slices.Contains(l, t) {
			f["tags"] = append(slices.Clone(l), t)
		}
	}

	s := &sim{c: c, typ: typ, w: w, f: f, now: now}
	p, why := c.PolicyFor(typ.Key, res.Routing.Queue)
	res.PolicyWhy = why
	if p != nil {
		res.Policy = p.Label
	}
	s.frame = &SimFrame{Label: "Création", Actions: []string{}, Rules: []SimRule{}}
	s.retarget()
	s.clocks = c.Tick(s.clocks, ClockEvent{Kind: "created", Status: start}, now)
	s.rules(Event{Name: "created"}, 0)
	s.close()
	res.Frames = append(res.Frames, *s.frame)
	for _, st := range in.Steps {
		s.frame = &SimFrame{Label: st.Do, Actions: []string{}, Rules: []SimRule{}}
		err := s.step(st)
		s.close()
		if err != nil {
			s.frame.Error = err.Error()
		}
		res.Frames = append(res.Frames, *s.frame)
		if err != nil {
			break
		}
	}
	return res, nil
}
