package ticketconfig

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// Doc : document d'un domaine, prêt à être enregistré.
type Doc struct {
	Domain string `json:"domain"`
	Key    string `json:"key"`
	Doc    any    `json:"doc"`
}

// LegacyTarget : objectif SLA de la 1.5.
type LegacyTarget struct {
	Type             string
	Priority         int
	Respond, Resolve int
	Calendar         string // clé
}

// Legacy : réglages de la 1.5 repris dans la version 1 de la configuration.
type Legacy struct {
	Matrix          [3][3]int
	Categories      []string
	WarnPct         int
	AutoCloseDays   int
	CABUsers        []string
	Quorum          int
	EmergencyQuorum int
	Veto            bool
	Queues          []Queue
	DefaultQueue    string
	Calendars       []CalendarDef
	Targets         []LegacyTarget
}

func week(days []int, spans ...[2]string) map[string][][2]string {
	out := map[string][][2]string{}
	for _, d := range days {
		out[strconv.Itoa(d)] = spans
	}
	return out
}

// DefaultLegacy : réglages d'usine de la 1.5.
func DefaultLegacy() Legacy {
	l := Legacy{
		Matrix: [3][3]int{{1, 2, 3}, {2, 3, 4}, {3, 4, 4}}, WarnPct: 80, AutoCloseDays: 7, Quorum: 1, EmergencyQuorum: 1, Veto: true,
		Categories:   []string{"Matériel", "Logiciel", "Réseau", "Messagerie", "Impression", "Accès et comptes", "Sécurité", "Autre"},
		Queues:       []Queue{{Item: Item{Key: "support", Label: "Support"}, Description: "File par défaut"}},
		DefaultQueue: "support",
		Calendars: []CalendarDef{
			{Item: Item{Key: "heures_ouvrees", Label: "Heures ouvrées"}, Timezone: "Europe/Brussels", Belgian: true,
				Hours: week([]int{1, 2, 3, 4, 5}, [2]string{"08:30", "12:30"}, [2]string{"13:30", "17:00"})},
			{Item: Item{Key: "continu", Label: "24 h / 24, 7 j / 7"}, Timezone: "Europe/Brussels",
				Hours: week([]int{0, 1, 2, 3, 4, 5, 6}, [2]string{"00:00", "24:00"})},
		},
	}
	for _, t := range []LegacyTarget{{"incident", 1, 30, 240, "continu"}, {"incident", 2, 60, 480, ""}, {"incident", 3, 240, 1440, ""}, {"incident", 4, 480, 2400, ""},
		{"request", 1, 60, 960, ""}, {"request", 2, 240, 1440, ""}, {"request", 3, 480, 2400, ""}, {"request", 4, 960, 4800, ""}} {
		if t.Calendar == "" {
			t.Calendar = "heures_ouvrees"
		}
		l.Targets = append(l.Targets, t)
	}
	return l
}

var accents = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e", "î", "i", "ï", "i", "ô", "o", "ö", "o",
	"ù", "u", "û", "u", "ü", "u", "œ", "oe", "æ", "ae")

// Slug : clé technique tirée d'un libellé, unique parmi used (complété au passage).
func Slug(label string, used map[string]bool) string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.ToLower(strings.TrimSpace(label))) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	base := strings.Trim(b.String(), "_")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "_")
	}
	if base == "" || (base[0] >= '0' && base[0] <= '9') {
		base = strings.TrimRight("c_"+base, "_")
	}
	k := base
	for i := 2; used[k]; i++ {
		k = fmt.Sprintf("%s_%d", base, i)
	}
	if used != nil {
		used[k] = true
	}
	return k
}

// Preset : préréglage « ITIL Régie » — le comportement de la 1.5 — nourri des
// réglages existants. L'ordre est celui de Domains.
func Preset(l Legacy) []Doc {
	return []Doc{
		{DomPriorities, "", presetPriorities(l)},
		{DomLists, "", presetLists(l)},
		{DomMessages, "", presetMessages()},
		{DomQueues, "", &QueuesDoc{Queues: l.Queues, Default: l.DefaultQueue}},
		{DomCategories, "", presetCategories(l)},
		{DomSLA, "", presetSLA(l)},
		{DomFields, "", &FieldsDoc{Fields: []Field{}, Sections: []Section{}}},
		{DomWorkflow, "incident", workflowIR(false)},
		{DomWorkflow, "demande", workflowIR(true)},
		{DomWorkflow, "changement_normal", workflowChange("normal", l)},
		{DomWorkflow, "changement_standard", workflowChange("standard", l)},
		{DomWorkflow, "changement_urgent", workflowChange("emergency", l)},
		{DomTypes, "", presetTypes()},
		{DomRouting, "", &RoutingDoc{Rules: []RoutingRule{}}},
		{DomRules, "", &RulesDoc{Rules: []Rule{}, HourlyCap: 30}},
	}
}

// FromDocs assemble une configuration compilée.
func FromDocs(docs []Doc) *Config {
	c := &Config{Workflows: map[string]*Workflow{}, Meta: map[string]VersionMeta{}}
	for _, d := range docs {
		c.Set(d.Key, d.Doc)
	}
	return c.Compile()
}

func presetPriorities(l Legacy) *PrioritiesDoc {
	d := &PrioritiesDoc{
		Impacts: []Level{
			{Value: 1, Label: "Élevé", Help: "plusieurs services ou tout le monde", Public: "Toute l’organisation ou un service essentiel"},
			{Value: 2, Label: "Moyen", Help: "une équipe", Public: "Mon équipe ou plusieurs personnes"},
			{Value: 3, Label: "Faible", Help: "une personne", Public: "Moi seul"}},
		Urgencies: []Level{
			{Value: 1, Label: "Élevée", Help: "travail bloqué", Public: "Je ne peux plus travailler"},
			{Value: 2, Label: "Moyenne", Help: "travail gêné", Public: "Mon travail est ralenti"},
			{Value: 3, Label: "Faible", Help: "contournement possible", Public: "Je peux travailler autrement"}},
		DefaultImpact: 2, DefaultUrgency: 2, Fallback: "p3", Matrix: Matrix{},
		Levels: []Priority{
			{Item: Item{Key: "p1", Label: "P1 critique"}, Short: "P1", Color: "bad"},
			{Item: Item{Key: "p2", Label: "P2 haute"}, Short: "P2", Color: "warn"},
			{Item: Item{Key: "p3", Label: "P3 normale"}, Short: "P3", Color: "info"},
			{Item: Item{Key: "p4", Label: "P4 basse"}, Short: "P4", Color: "muted"}},
	}
	for i, row := range l.Matrix {
		for u, p := range row {
			if p < 1 || p > 4 {
				p = 3
			}
			d.Matrix[Cell(i+1, u+1)] = "p" + strconv.Itoa(p)
		}
	}
	return d
}

func presetLists(l Legacy) *ListsDoc {
	return &ListsDoc{
		ClosureCodes: []Item{{Key: "resolu", Label: "Résolu"}, {Key: "contourne", Label: "Contourné"}, {Key: "non_reproduit", Label: "Non reproduit"},
			{Key: "doublon", Label: "Doublon"}, {Key: "sans_suite", Label: "Sans suite"}},
		Tags: []Tag{},
		Sources: []Item{{Key: "console", Label: "Console"}, {Key: "portal", Label: "Portail"}, {Key: "alert", Label: "Supervision"}, {Key: "api", Label: "API"},
			{Key: "catalog", Label: "Catalogue"}, {Key: "updatepolicy", Label: "Politique de mise à jour"}, {Key: "rule", Label: "Règle"},
			{Key: "phone", Label: "Téléphone"}, {Key: "email", Label: "E-mail"}},
		HoldReasons:   []Item{{Key: "information", Label: "Information demandée"}, {Key: "fournisseur", Label: "Intervention d'un fournisseur"}, {Key: "materiel", Label: "Matériel commandé"}},
		RejectReasons: []Item{{Key: "hors_perimetre", Label: "Hors périmètre"}, {Key: "budget", Label: "Budget"}, {Key: "incomplet", Label: "Demande incomplète"}},
		Delays:        Delays{AutoCloseDays: l.AutoCloseDays},
		Kanban:        KanbanConf{Mode: "category"},
		Change:        ChangeConf{WindowStart: "22:00", WindowMinutes: 120},
	}
}

func presetCategories(l Legacy) *CategoriesDoc {
	used := map[string]bool{}
	d := &CategoriesDoc{Categories: []Category{}}
	for _, c := range l.Categories {
		if c = strings.TrimSpace(c); c != "" {
			d.Categories = append(d.Categories, Category{Item: Item{Key: Slug(c, used), Label: c}})
		}
	}
	return d
}

func presetSLA(l Legacy) *SLADoc {
	d := &SLADoc{WarnPct: l.WarnPct, Calendars: l.Calendars, Counters: []Counter{
		{Item: Item{Key: "premiere_reponse", Label: "Première réponse"}, Start: []string{"created"}, Stop: []string{"first_reply"}, Reopen: "keep"},
		{Item: Item{Key: "prise_en_charge", Label: "Prise en charge"}, Start: []string{"created"},
			Stop: []string{"first_reply", "assigned", "action", "agent_category:" + CatOpen}, Reopen: "keep", Builtin: "respond"},
		{Item: Item{Key: "resolution", Label: "Résolution"}, Start: []string{"created"},
			Stop: []string{"category:" + CatResolved, "category:" + CatClosed}, Reopen: "resume", Builtin: "resolve"}}}
	if len(l.Calendars) > 0 {
		d.DefaultCalendar = l.Calendars[0].Key
	}
	notify := func(to ...string) []Action { return []Action{{Kind: "notify", Template: "sla", To: to}} }
	for _, p := range []Policy{{Item: Item{Key: "incidents", Label: "Incidents"}, Types: []string{"incident"}}, {Item: Item{Key: "demandes", Label: "Demandes"}, Types: []string{"request"}}} {
		p.Targets = []Target{}
		for _, t := range l.Targets {
			if t.Type != p.Types[0] {
				continue
			}
			cal := t.Calendar
			if cal == d.DefaultCalendar {
				cal = ""
			}
			pk := "p" + strconv.Itoa(t.Priority)
			p.Targets = append(p.Targets, Target{Counter: "prise_en_charge", Priority: pk, Minutes: t.Respond, Calendar: cal},
				Target{Counter: "resolution", Priority: pk, Minutes: t.Resolve, Calendar: cal})
		}
		p.Thresholds = []Threshold{{Pct: l.WarnPct, Counters: []string{"resolution"}, Actions: notify("assignee_or_queue")},
			{Pct: 100, Counters: []string{"prise_en_charge", "resolution"}, Actions: notify("assignee_or_queue")}}
		d.Policies = append(d.Policies, p)
	}
	return d
}

func presetTypes() *TypesDoc {
	const format = "{PREFIXE}-{NNNNNN}"
	return &TypesDoc{
		Types: []TicketType{
			{Item: Item{Key: "incident", Label: "Incident"}, Plural: "Incidents", Description: "Quelque chose ne fonctionne plus.", Prefix: "INC", Format: format,
				Icon: "alert", Color: "bad", Workflow: "incident", Active: true, Portal: true},
			{Item: Item{Key: "request", Label: "Demande"}, Plural: "Demandes", Description: "Besoin d'un service, d'un accès ou d'un équipement.", Prefix: "DEM", Format: format,
				Icon: "ticket", Color: "info", Workflow: "demande", Active: true, Portal: true},
			{Item: Item{Key: "change", Label: "Changement"}, Plural: "Changements", Description: "Modification planifiée de l'infrastructure.", Prefix: "CHG", Format: format,
				Icon: "change", Color: "warn", Active: true, Planned: true, DefaultVariant: "normal", Variants: []Variant{
					{Key: "normal", Label: "Normal", Description: "Évalué par le CAB.", Color: "info", Workflow: "changement_normal"},
					{Key: "standard", Label: "Standard", Description: "Pré-approuvé, créé depuis un modèle.", Color: "ok", Workflow: "changement_standard", TemplateOnly: true},
					{Key: "emergency", Label: "Urgent", Description: "Évalué en urgence, permis pendant un gel.", Color: "bad", Workflow: "changement_urgent"}}},
		},
		Integrations: Integrations{Alert: "incident", Failure: "incident", Wave: "change", Fix: "change", Catalog: "request", Portal: "incident"},
	}
}

var noOpenTasks = &Cond{Field: "open_tasks", Op: "unset"}

// workflowIR : incidents et demandes. Tout statut s'atteint depuis tout autre ;
// une demande en approbation ne peut qu'être refusée à la main.
func workflowIR(request bool) *Workflow {
	w := &Workflow{Label: "Incident", Description: "Prise en charge, attente, résolution et clôture.", Statuses: []Status{
		{Key: "new", Label: "Nouveau", Category: CatNew, Color: "info", Initial: true},
		{Key: "in_progress", Label: "En cours", Category: CatOpen, Color: "info"},
		{Key: "waiting_requester", Label: "Attente demandeur", Public: "En attente du demandeur", Category: CatWaiting, Color: "muted", Pause: []string{"*"}},
		{Key: "waiting_third", Label: "Attente tiers", Public: "En attente d'un tiers", Category: CatWaiting, Color: "muted", Pause: []string{"*"}},
		{Key: "resolved", Label: "Résolu", Category: CatResolved, Color: "ok"},
		{Key: "closed", Label: "Clos", Category: CatClosed, Color: "muted", Final: true},
		{Key: "rejected", Label: "Refusé", Category: CatClosed, Purpose: PurposeRejected, Color: "bad", Final: true},
	}}
	w.Layout = map[string]Point{"new": {0, 120}, "in_progress": {280, 120}, "waiting_requester": {280, 280}, "waiting_third": {560, 280},
		"resolved": {560, 120}, "closed": {840, 120}, "rejected": {840, 0}}
	if request {
		w.Label, w.Description = "Demande", "Approbation facultative selon l'élément du catalogue, puis traitement."
		w.Statuses = append(w.Statuses[:1:1], append([]Status{{Key: "pending_approval", Label: "En attente d'approbation", Category: CatWaiting, Purpose: PurposeApproval,
			Color: "warn", Pause: []string{"*"}, Approval: &Approval{ApprovedTo: "new", RejectedTo: "rejected", Steps: []ApprovalStep{
				{Label: "Approbation", Approvers: []Approver{{Kind: "catalog"}}, Rule: "one", Veto: true}}}}}, w.Statuses[1:]...)...)
		w.Layout["pending_approval"] = Point{280, 0}
	}
	open := []string{"new", "in_progress", "waiting_requester", "waiting_third"}
	resolve := func(t Transition) Transition {
		t.Required, t.Conditions, t.UnmetMessage = []string{"resolution"}, noOpenTasks, "Des tâches sont encore ouvertes"
		return t
	}
	w.Transitions = []Transition{
		{Key: "take", Label: "Prendre en charge", From: []string{"new"}, To: "in_progress"},
		{Key: "resume", Label: "Reprendre", From: []string{"waiting_requester", "waiting_third"}, To: "in_progress"},
		resolve(Transition{Key: "resolve", Label: "Résoudre", From: open, To: "resolved"}),
		{Key: "wait_requester", Label: "Attendre le demandeur", From: []string{"in_progress"}, To: "waiting_requester"},
		{Key: "wait_third", Label: "Attendre un tiers", From: []string{"in_progress"}, To: "waiting_third"},
		{Key: "close", Label: "Clore", From: []string{"resolved"}, To: "closed"},
		{Key: "reopen", Label: "Rouvrir", From: []string{"resolved", "closed", "rejected"}, To: "in_progress"},
		{Key: "confirm", Label: "Confirmer la résolution", From: []string{"resolved"}, To: "closed", Roles: &TransitionRoles{Requester: true}},
		{Key: "reply_assigned", Label: "Réponse du demandeur", From: []string{"waiting_requester", "resolved"}, To: "in_progress", AutoOnly: true,
			Conditions: &Cond{Field: "assignee", Op: "set"}, Auto: []AutoTrigger{{Event: "requester_reply"}}},
		{Key: "reply_unassigned", Label: "Réponse du demandeur", From: []string{"waiting_requester", "resolved"}, To: "new", AutoOnly: true,
			Conditions: &Cond{Field: "assignee", Op: "unset"}, Auto: []AutoTrigger{{Event: "requester_reply"}}},
	}
	for _, s := range w.Statuses {
		if s.Approval != nil {
			continue
		}
		t := Transition{Key: "to_" + s.Key, Label: s.Label, From: []string{"*"}, To: s.Key, Menu: true}
		if s.Key == "resolved" {
			t = resolve(t)
		}
		if s.Key == "rejected" && request {
			t.From = []string{"*", "pending_approval"}
		}
		w.Transitions = append(w.Transitions, t)
	}
	return w
}

// workflowChange : les trois variantes du changement.
func workflowChange(variant string, l Legacy) *Workflow {
	st := map[string]Status{
		"draft":       {Key: "draft", Label: "Brouillon", Category: CatNew, Color: "muted", Initial: true},
		"assessment":  {Key: "assessment", Label: "Évaluation CAB", Public: "En évaluation (CAB)", Category: CatWaiting, Purpose: PurposeApproval, Color: "warn"},
		"approved":    {Key: "approved", Label: "Approuvé", Category: CatOpen, Purpose: PurposeApproved, Color: "ok"},
		"in_progress": {Key: "in_progress", Label: "En cours", Category: CatOpen, Purpose: PurposeImplementation, Color: "info"},
		"review":      {Key: "review", Label: "Revue", Public: "Revue post-implémentation", Category: CatOpen, Purpose: PurposeReview, Color: "info"},
		"closed":      {Key: "closed", Label: "Clos", Category: CatClosed, Color: "muted", Final: true},
		"rejected":    {Key: "rejected", Label: "Refusé", Category: CatClosed, Purpose: PurposeRejected, Color: "bad", Final: true},
		"cancelled":   {Key: "cancelled", Label: "Annulé", Category: CatClosed, Purpose: PurposeCancelled, Color: "muted", Final: true},
	}
	start := Transition{Key: "start", Label: "Démarrer la mise en œuvre", From: []string{"approved"}, To: "in_progress"}
	toReview := Transition{Key: "to_review", Label: "Passer en revue", From: []string{"in_progress"}, To: "review"}
	back := Transition{Key: "back", Label: "Reprendre", From: []string{"review"}, To: "in_progress"}
	if variant == "standard" {
		ap := st["approved"]
		ap.Initial = true
		return &Workflow{Label: "Changement standard", Description: "Pré-approuvé : aucune décision du CAB.",
			Statuses: []Status{ap, st["in_progress"], st["review"], st["closed"], st["cancelled"]},
			Transitions: []Transition{start,
				{Key: "close", Label: "Clore", From: []string{"in_progress", "review"}, To: "closed"},
				toReview, back,
				{Key: "cancel", Label: "Annuler", From: []string{"approved"}, To: "cancelled"},
				{Key: "to_closed", Label: "Clos", From: []string{"*"}, To: "closed", Menu: true},
				{Key: "to_cancelled", Label: "Annulé", From: []string{"*"}, To: "cancelled", Menu: true}},
			Layout: map[string]Point{"approved": {0, 100}, "in_progress": {280, 100}, "review": {560, 0}, "closed": {840, 100}, "cancelled": {560, 220}}}
	}
	approvers := []Approver{{Kind: "permission", Value: "changes.approve"}}
	if len(l.CABUsers) > 0 {
		approvers = nil
		for _, u := range l.CABUsers {
			approvers = append(approvers, Approver{Kind: "user", Value: u})
		}
	}
	quorum, label, desc := l.Quorum, "Changement normal", "Soumis au CAB, hors période de gel."
	submit := Transition{Key: "submit", Label: "Soumettre au CAB", From: []string{"draft", "rejected"}, To: "assessment",
		Required: []string{"impl_plan", "backout_plan", "window", "ci"}}
	if variant == "emergency" {
		quorum, label, desc = l.EmergencyQuorum, "Changement urgent", "Soumis au CAB d'urgence, permis pendant une période de gel."
	} else {
		submit.Conditions = &Cond{Any: []Cond{{Field: "in_freeze", Op: "unset"}, {Field: "freeze_override", Op: "set"}}}
		submit.UnmetMessage = "La fenêtre tombe dans une période de gel : déplacez-la, passez en urgence ou cochez la dérogation"
	}
	as := st["assessment"]
	as.Approval = &Approval{ApprovedTo: "approved", RejectedTo: "rejected", Steps: []ApprovalStep{
		{Label: "CAB", Approvers: approvers, Rule: "quorum", Quorum: quorum, Veto: l.Veto}}}
	return &Workflow{Label: label, Description: desc,
		Statuses: []Status{st["draft"], as, st["approved"], st["in_progress"], st["review"], st["closed"], st["rejected"], st["cancelled"]},
		Transitions: []Transition{submit, start, toReview,
			{Key: "close", Label: "Clore", From: []string{"review"}, To: "closed", Required: []string{"review", "review_result"}},
			back,
			{Key: "close_rejected", Label: "Clore", From: []string{"rejected"}, To: "closed"},
			{Key: "cancel", Label: "Annuler", From: []string{"draft", "approved"}, To: "cancelled"},
			{Key: "to_draft", Label: "Brouillon", From: []string{"*", "assessment"}, To: "draft", Menu: true},
			{Key: "to_rejected", Label: "Refusé", From: []string{"approved"}, To: "rejected", Menu: true},
			{Key: "to_cancelled", Label: "Annulé", From: []string{"*", "assessment"}, To: "cancelled", Menu: true}},
		Layout: map[string]Point{"draft": {0, 120}, "assessment": {280, 120}, "approved": {560, 120}, "in_progress": {840, 120}, "review": {1120, 120},
			"closed": {1400, 120}, "rejected": {560, 280}, "cancelled": {560, 0}}}
}

func presetMessages() *MessagesDoc {
	t := func(key, label, subject, body string) Template {
		return Template{Item: Item{Key: key, Label: label}, Subject: subject, Body: body}
	}
	return &MessagesDoc{Canned: []Canned{}, Templates: []Template{
		t("created_requester", "Accusé de réception (demandeur)", "[{{ticket.ref}}] Votre {{ticket.type_min}} est enregistré(e) : {{ticket.title}}",
			"Bonjour,\n\nNous avons bien reçu votre {{ticket.type_min}} « {{ticket.title}} ». Référence : {{ticket.ref}}.\nVous pouvez suivre son avancement et y répondre depuis le portail."),
		t("created_queue", "Nouveau ticket (file)", "[{{ticket.ref}}] Nouveau ticket {{ticket.priority}} : {{ticket.title}}",
			"{{ticket.type}} créé par {{ticket.creator}}.\nDemandeur : {{ticket.requester}}\nPriorité : {{ticket.priority}}\n\n{{ticket.description}}"),
		t("assigned", "Ticket assigné (technicien)", "[{{ticket.ref}}] Ticket assigné : {{ticket.title}}",
			"Le ticket {{ticket.ref}} ({{ticket.priority}}) vous est assigné.\nDemandeur : {{ticket.requester}}\n\n{{ticket.description}}"),
		t("reply", "Réponse d'un technicien (demandeur)", "[{{ticket.ref}}] Nouvelle réponse : {{ticket.title}}",
			"Bonjour,\n\nUn technicien a répondu à votre ticket :\n\n{{message}}"),
		t("requester_reply", "Réponse du demandeur (assigné)", "[{{ticket.ref}}] Réponse du demandeur : {{ticket.title}}", "{{message}}"),
		t("resolved", "Ticket résolu (demandeur)", "[{{ticket.ref}}] Ticket résolu : {{ticket.title}}",
			"Bonjour,\n\nVotre ticket est résolu.\n\nRésolution : {{ticket.resolution}}\n\nSi le problème persiste, répondez depuis le portail : le ticket sera rouvert."),
		t("rejected", "Demande refusée (demandeur)", "[{{ticket.ref}}] Demande refusée : {{ticket.title}}",
			"Bonjour,\n\nVotre demande n'a pas été approuvée."),
		t("approval", "Décision attendue (approbateurs)", "[{{ticket.ref}}] {{ticket.type}} à approuver : {{ticket.title}}",
			"{{ticket.ref}} attend votre décision : {{ticket.title}}\nDemandeur : {{ticket.requester}}\n\n{{ticket.description}}\n\n{{ticket.window}}"),
		t("approval_done", "Décision rendue (assigné)", "[{{ticket.ref}}] {{message}}", "{{message}} : {{ticket.title}}"),
		t("sla", "Délai SLA (assigné ou file)", "[{{ticket.ref}}] SLA : {{message}}", "{{message}} — {{ticket.title}} ({{ticket.priority}})"),
		t("reminder", "Relance du demandeur", "[{{ticket.ref}}] Nous attendons votre réponse : {{ticket.title}}",
			"Bonjour,\n\nVotre ticket « {{ticket.title}} » attend une réponse de votre part. Sans nouvelles, il sera clos automatiquement."),
	}}
}
