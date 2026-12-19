// Package ticketconfig (1.6) : configuration versionnée du ticketing.
//
// Chaque domaine (types, workflows, priorités, SLA, files, routage, champs,
// règles, listes…) est un document JSON. Les domaines qui changent le
// comportement passent par un brouillon puis une publication ; les listes
// simples s'appliquent aussitôt. Toutes les versions publiées sont conservées.
//
// Le paquet contient aussi les fonctions pures partagées par l'exécution
// (features/tickets) et le simulateur : conditions, routage, priorité, horloges
// SLA, transitions permises, règles déclenchées.
package ticketconfig

import (
	"strconv"
)

// Catégories d'état : le reste de Régie ne raisonne que sur elles.
const (
	CatNew      = "new"
	CatOpen     = "open"
	CatWaiting  = "waiting"
	CatResolved = "resolved"
	CatClosed   = "closed"
)

// StatusCategories : catégories dans l'ordre du cycle de vie.
var StatusCategories = []string{CatNew, CatOpen, CatWaiting, CatResolved, CatClosed}

// OpenCategory : le ticket demande-t-il encore une action ?
func OpenCategory(c string) bool { return c != CatResolved && c != CatClosed }

// Rôles techniques facultatifs d'un statut : repères pour les intégrations
// (politique de mise à jour, CAB) sans dépendre du nom du statut.
const (
	PurposeApproval       = "approval"
	PurposeApproved       = "approved"
	PurposeImplementation = "implementation"
	PurposeReview         = "review"
	PurposeRejected       = "rejected"
	PurposeCancelled      = "cancelled"
)

// Purposes : rôles techniques connus.
var Purposes = []string{"", PurposeApproval, PurposeApproved, PurposeImplementation, PurposeReview, PurposeRejected, PurposeCancelled}

// Item : élément paramétrable. La clé est stable, le libellé libre.
type Item struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Archived   bool   `json:"archived,omitempty"`
	ReplacedBy string `json:"replaced_by,omitempty"`
}

// ---------- Types ----------

// Variant : variante d'un type, avec son propre workflow (ex. changement urgent).
type Variant struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Color       string `json:"color,omitempty"`
	Workflow    string `json:"workflow"`
	// TemplateOnly : créée seulement à partir d'un modèle (changement standard).
	TemplateOnly bool `json:"template_only,omitempty"`
}

// TicketType : type de ticket.
type TicketType struct {
	Item
	Plural      string `json:"plural,omitempty"`
	Description string `json:"description,omitempty"`
	Prefix      string `json:"prefix"`
	// Format : {PREFIXE}, {AAAA}, {MM} et un bloc {N…} dont la longueur fixe le nombre de chiffres.
	Format      string `json:"format"`
	YearlyReset bool   `json:"yearly_reset,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Color       string `json:"color,omitempty"`
	Workflow    string `json:"workflow,omitempty"`
	// Variants remplace Workflow quand il n'est pas vide ; Default désigne celle proposée d'office.
	Variants       []Variant `json:"variants,omitempty"`
	DefaultVariant string    `json:"default_variant,omitempty"`
	Active         bool      `json:"active"`
	// Portal : le demandeur voit ses tickets de ce type. PortalForm : il peut aussi
	// le choisir dans « Signaler un problème ».
	Portal     bool `json:"portal,omitempty"`
	PortalForm bool `json:"portal_form,omitempty"`
	// Planned : ticket planifié (plan, fenêtre, calendrier des changements, analyse d'impact).
	Planned  bool   `json:"planned,omitempty"`
	Calendar string `json:"calendar,omitempty"`
}

// Integrations : type cible des fonctions qui créent des tickets.
type Integrations struct {
	Alert   string `json:"alert"`   // supervision → incident
	Failure string `json:"failure"` // échec de mise à jour → incident
	Wave    string `json:"wave"`    // vague de mises à jour → changement
	Fix     string `json:"fix"`     // changement correctif d'un ticket
	Catalog string `json:"catalog"` // catalogue → demande
	Portal  string `json:"portal"`  // « Signaler un problème » → incident
}

// TypesDoc : types de tickets.
type TypesDoc struct {
	Types        []TicketType `json:"types"`
	Integrations Integrations `json:"integrations"`
}

// ---------- Workflows ----------

// Point : position d'un statut dans le graphe.
type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Workflow : statuts et transitions.
type Workflow struct {
	Label       string           `json:"label"`
	Description string           `json:"description,omitempty"`
	Statuses    []Status         `json:"statuses"`
	Transitions []Transition     `json:"transitions"`
	Layout      map[string]Point `json:"layout,omitempty"`
}

// Status : statut libre rattaché à une catégorie d'état.
type Status struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Public   string `json:"public,omitempty"` // libellé du portail (vide = libellé)
	Category string `json:"category"`
	Purpose  string `json:"purpose,omitempty"`
	Color    string `json:"color,omitempty"`
	Initial  bool   `json:"initial,omitempty"`
	Final    bool   `json:"final,omitempty"`
	// Pause : compteurs SLA suspendus dans ce statut (« * » = tous).
	Pause    []string  `json:"pause,omitempty"`
	Kanban   string    `json:"kanban,omitempty"` // colonne du tableau (vide = libellé du statut)
	Approval *Approval `json:"approval,omitempty"`
}

// PublicLabel : libellé montré au demandeur.
func (s *Status) PublicLabel() string {
	if s.Public != "" {
		return s.Public
	}
	return s.Label
}

// TransitionRoles : qui peut déclencher la transition. Vide = tout compte ayant tickets.write.
type TransitionRoles struct {
	Roles        []string `json:"roles,omitempty"`
	Assignee     bool     `json:"assignee,omitempty"`
	QueueMembers bool     `json:"queue_members,omitempty"`
	Approvers    bool     `json:"approvers,omitempty"`
	Requester    bool     `json:"requester,omitempty"`
}

// Empty : aucune restriction.
func (r *TransitionRoles) Empty() bool {
	return r == nil || (len(r.Roles) == 0 && !r.Assignee && !r.QueueMembers && !r.Approvers && !r.Requester)
}

// AutoTrigger : événement qui déclenche la transition sans bouton.
type AutoTrigger struct {
	Event string `json:"event"`
	Hours int    `json:"hours,omitempty"` // delay : heures passées dans le statut
}

// AutoEvents : événements d'une transition automatique.
var AutoEvents = []string{"requester_reply", "children_closed", "tasks_done", "approval_approved", "approval_rejected", "delay"}

// Transition : passage d'un ou plusieurs statuts vers un autre.
type Transition struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	From  []string `json:"from"` // « * » = tout statut, sauf ceux en approbation
	To    string   `json:"to"`
	// Menu : proposée dans « Autres statuts » plutôt qu'en bouton.
	Menu         bool             `json:"menu,omitempty"`
	AutoOnly     bool             `json:"auto_only,omitempty"`
	Roles        *TransitionRoles `json:"roles,omitempty"`
	Conditions   *Cond            `json:"conditions,omitempty"`
	UnmetMessage string           `json:"unmet_message,omitempty"`
	HideUnmet    bool             `json:"hide_unmet,omitempty"`
	Required     []string         `json:"required,omitempty"`
	Actions      []Action         `json:"actions,omitempty"`
	Approval     *Approval        `json:"approval,omitempty"`
	Auto         []AutoTrigger    `json:"auto,omitempty"`
}

// Approver : approbateur désigné de façon portable.
type Approver struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
}

// ApproverKinds : façons de désigner un approbateur.
var ApproverKinds = []string{"user", "role", "permission", "ldap_group", "queue", "ci_owner", "catalog"}

// ApprovalStep : étape d'approbation.
type ApprovalStep struct {
	Label        string     `json:"label"`
	Approvers    []Approver `json:"approvers"`
	Rule         string     `json:"rule"` // one | all | quorum
	Quorum       int        `json:"quorum,omitempty"`
	Veto         bool       `json:"veto,omitempty"` // un refus suffit
	TimeoutHours int        `json:"timeout_hours,omitempty"`
	OnTimeout    string     `json:"on_timeout,omitempty"` // remind | approve | reject
}

// Approval : étapes en séquence et issues.
type Approval struct {
	Steps      []ApprovalStep `json:"steps"`
	ApprovedTo string         `json:"approved_to,omitempty"`
	RejectedTo string         `json:"rejected_to,omitempty"`
}

// ---------- Actions et règles ----------

// Action : effet commun aux transitions, aux règles et aux seuils SLA.
type Action struct {
	Kind     string    `json:"kind"`
	Field    string    `json:"field,omitempty"`
	Value    any       `json:"value,omitempty"`
	Template string    `json:"template,omitempty"` // modèle de message
	To       []string  `json:"to,omitempty"`       // requester | assignee | queue | lead | approvers | adresse
	Title    string    `json:"title,omitempty"`
	Body     string    `json:"body,omitempty"`
	Type     string    `json:"type,omitempty"`
	Variant  string    `json:"variant,omitempty"`
	Queue    string    `json:"queue,omitempty"`
	Ref      string    `json:"ref,omitempty"` // nom du script, de l'application, de la politique, du webhook, référence d'article
	Approval *Approval `json:"approval,omitempty"`
}

// ActionKinds : catalogue d'actions.
var ActionKinds = []string{"set_field", "transition", "assign", "unassign", "queue", "priority", "comment", "note", "notify", "add_tag", "remove_tag",
	"child_ticket", "task", "linked_change", "link_kb", "run_script", "deploy_app", "apply_config", "webhook", "request_approval", "ai_summary"}

// MachineActions : actions sur le parc et droit exigé de la personne qui a publié.
var MachineActions = map[string]string{"run_script": "scripts.run", "deploy_app": "catalog.deploy", "apply_config": "config.apply"}

// Trigger : déclencheur d'une règle.
type Trigger struct {
	Event   string `json:"event"`
	Field   string `json:"field,omitempty"`   // field_changed
	Kind    string `json:"kind,omitempty"`    // commented : public | internal
	By      string `json:"by,omitempty"`      // commented : requester | agent
	Since   string `json:"since,omitempty"`   // delay : update | status | requester_reply | agent_reply | created
	Hours   int    `json:"hours,omitempty"`   // delay
	Counter string `json:"counter,omitempty"` // sla
	Pct     int    `json:"pct,omitempty"`     // sla
}

// TriggerEvents : déclencheurs proposés.
var TriggerEvents = []string{"created", "updated", "field_changed", "status_changed", "commented", "delay", "sla", "approval_approved", "approval_rejected", "child_closed", "tasks_done"}

// Rule : « quand … si … alors … ».
type Rule struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Enabled bool     `json:"enabled"`
	Types   []string `json:"types,omitempty"`
	Trigger Trigger  `json:"trigger"`
	When    *Cond    `json:"when,omitempty"`
	Actions []Action `json:"actions"`
	Stop    bool     `json:"stop,omitempty"`
}

// RulesDoc : règles d'automatisation, dans leur ordre d'exécution.
type RulesDoc struct {
	Rules []Rule `json:"rules"`
	// HourlyCap : exécutions permises par ticket et par heure.
	HourlyCap int `json:"hourly_cap"`
}

// ---------- Priorités ----------

// Level : niveau d'impact ou d'urgence.
type Level struct {
	Value    int    `json:"value"` // identifiant stable, utilisé par l'API
	Label    string `json:"label"`
	Help     string `json:"help,omitempty"`   // aide à la saisie (console)
	Public   string `json:"public,omitempty"` // formulation du portail
	Archived bool   `json:"archived,omitempty"`
}

// Priority : niveau de priorité. L'ordre de la liste donne le rang (1 = la plus haute).
type Priority struct {
	Item
	Short string `json:"short"` // P1
	Color string `json:"color,omitempty"`
	Icon  string `json:"icon,omitempty"`
}

// Matrix : « impact:urgence » → clé de priorité.
type Matrix map[string]string

// Cell : clé d'une case de la matrice.
func Cell(impact, urgency int) string { return strconv.Itoa(impact) + ":" + strconv.Itoa(urgency) }

// PrioritiesDoc : impact, urgence, matrices, niveaux.
type PrioritiesDoc struct {
	Impacts        []Level           `json:"impacts"`
	Urgencies      []Level           `json:"urgencies"`
	DefaultImpact  int               `json:"default_impact"`
	DefaultUrgency int               `json:"default_urgency"`
	Levels         []Priority        `json:"levels"`
	Matrix         Matrix            `json:"matrix"`
	ByType         map[string]Matrix `json:"by_type,omitempty"`
	Fallback       string            `json:"fallback"` // priorité hors matrice
}

// ---------- SLA ----------

// CalendarDef : calendrier ouvré.
type CalendarDef struct {
	Item
	Timezone string                 `json:"timezone"`
	Hours    map[string][][2]string `json:"hours"` // "1" → [["08:30","12:30"]] ; 0 = dimanche
	Belgian  bool                   `json:"belgian_holidays"`
	// Worked : jours fériés belges travaillés malgré tout (AAAA-MM-JJ).
	Worked []string `json:"worked_holidays,omitempty"`
	Extra  []string `json:"extra_holidays,omitempty"`
}

// Counter : compteur SLA.
type Counter struct {
	Item
	Start  []string `json:"start"`  // created | status:<clé> | category:<catégorie>
	Stop   []string `json:"stop"`   // first_reply | assigned | status:<clé> | category:<catégorie>
	Reopen string   `json:"reopen"` // resume | reset | keep
	// Builtin : compteur projeté sur les échéances de la liste et des rapports (respond, resolve).
	Builtin string `json:"builtin,omitempty"`
}

// Target : délai d'un compteur pour une priorité.
type Target struct {
	Counter  string `json:"counter"`
	Priority string `json:"priority"`
	Minutes  int    `json:"minutes"`
	Calendar string `json:"calendar,omitempty"`
}

// Threshold : actions à l'approche ou au dépassement.
type Threshold struct {
	Pct      int      `json:"pct"`
	Counters []string `json:"counters,omitempty"` // vide = tous
	Actions  []Action `json:"actions"`
}

// Policy : politique SLA.
type Policy struct {
	Item
	Types      []string    `json:"types,omitempty"`
	Queues     []string    `json:"queues,omitempty"`
	Default    bool        `json:"default,omitempty"`
	Calendar   string      `json:"calendar,omitempty"`
	Targets    []Target    `json:"targets"`
	Thresholds []Threshold `json:"thresholds,omitempty"`
}

// SLADoc : calendriers, compteurs, politiques.
type SLADoc struct {
	WarnPct         int           `json:"warn_pct"` // seuil du voyant « SLA proche »
	DefaultCalendar string        `json:"default_calendar"`
	Calendars       []CalendarDef `json:"calendars"`
	Counters        []Counter     `json:"counters"`
	Policies        []Policy      `json:"policies"`
}

// ---------- Files et routage ----------

// Member : membre d'une file.
type Member struct {
	Kind  string `json:"kind"` // user | ldap_group
	Value string `json:"value"`
}

// Queue : file de traitement.
type Queue struct {
	Item
	Description string   `json:"description,omitempty"`
	Email       string   `json:"email,omitempty"` // prévenue de chaque nouveau ticket
	FromEmail   string   `json:"from_email,omitempty"`
	Members     []Member `json:"members,omitempty"`
	Lead        string   `json:"lead,omitempty"`
	Types       []string `json:"types,omitempty"` // types acceptés (vide = tous)
	Calendar    string   `json:"calendar,omitempty"`
	Policy      string   `json:"policy,omitempty"`
}

// QueuesDoc : files.
type QueuesDoc struct {
	Queues  []Queue `json:"queues"`
	Default string  `json:"default"`
	// CheckMembership : l'assigné doit être membre de la file.
	CheckMembership bool `json:"check_membership,omitempty"`
}

// RoutingRule : première règle qui correspond → file, priorité, étiquettes.
type RoutingRule struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Enabled  bool     `json:"enabled"`
	When     *Cond    `json:"when,omitempty"`
	Queue    string   `json:"queue"`
	Priority string   `json:"priority,omitempty"`
	Tags     []string `json:"tags,omitempty"`
}

// RoutingDoc : règles ordonnées.
type RoutingDoc struct {
	Rules []RoutingRule `json:"rules"`
	// OnCategory : réévaluer quand la catégorie change.
	OnCategory bool `json:"on_category_change,omitempty"`
}

// ---------- Catégories, champs, listes, messages ----------

// Category : nœud de l'arbre des catégories.
type Category struct {
	Item
	Parent   string   `json:"parent,omitempty"`
	Public   string   `json:"public,omitempty"`
	Portal   bool     `json:"portal,omitempty"`
	Types    []string `json:"types,omitempty"`
	Queue    string   `json:"queue,omitempty"`
	Priority string   `json:"priority,omitempty"`
	Articles []string `json:"articles,omitempty"` // références de la base de connaissances
}

// CategoriesDoc : arbre de catégories.
type CategoriesDoc struct {
	Categories []Category `json:"categories"`
}

// FieldTypes : types de champs personnalisés.
var FieldTypes = []string{"text", "textarea", "number", "date", "select", "multiselect", "bool", "user", "contact", "ci", "file"}

// Field : champ personnalisé.
type Field struct {
	Item
	Type       string   `json:"type"`
	Help       string   `json:"help,omitempty"`
	Options    []string `json:"options,omitempty"`
	Required   bool     `json:"required,omitempty"`
	Default    any      `json:"default,omitempty"`
	Types      []string `json:"types,omitempty"`
	Categories []string `json:"categories,omitempty"`
	Portal     string   `json:"portal,omitempty"` // "" (masqué) | read | edit
	CIClass    string   `json:"ci_class,omitempty"`
	ShowIf     *Cond    `json:"show_if,omitempty"`
}

// Section : bloc d'un formulaire.
type Section struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Types   []string `json:"types,omitempty"`
	Columns int      `json:"columns,omitempty"`
	Fields  []string `json:"fields"`
	ShowIf  *Cond    `json:"show_if,omitempty"`
}

// FieldsDoc : champs et mise en page.
type FieldsDoc struct {
	Fields   []Field   `json:"fields"`
	Sections []Section `json:"sections"`
}

// Tag : étiquette.
type Tag struct {
	Item
	Color string `json:"color,omitempty"`
}

// Delays : délais automatiques (0 = jamais).
type Delays struct {
	AutoCloseDays int `json:"auto_close_days"`
	RemindDays    int `json:"remind_days"`  // relance du demandeur en attente
	GiveUpDays    int `json:"give_up_days"` // puis clôture, après la relance
	ReopenDays    int `json:"reopen_days"`  // réouverture permise au demandeur (0 = sans limite)
}

// KanbanConf : colonnes du tableau.
type KanbanConf struct {
	Mode     string `json:"mode"` // category | workflow
	Workflow string `json:"workflow,omitempty"`
}

// ChangeConf : fenêtre proposée par défaut pour un changement.
type ChangeConf struct {
	WindowStart   string `json:"window_start"` // HH:MM
	WindowMinutes int    `json:"window_minutes"`
}

// ListsDoc : listes simples.
type ListsDoc struct {
	ClosureCodes  []Item     `json:"closure_codes"`
	Tags          []Tag      `json:"tags"`
	Sources       []Item     `json:"sources"`
	HoldReasons   []Item     `json:"hold_reasons"`
	RejectReasons []Item     `json:"reject_reasons"`
	Delays        Delays     `json:"delays"`
	Kanban        KanbanConf `json:"kanban"`
	Change        ChangeConf `json:"change"`
}

// Template : modèle d'e-mail, variables {{ticket.ref}}…
type Template struct {
	Item
	Subject string `json:"subject"`
	Body    string `json:"body"`
	Off     bool   `json:"off,omitempty"` // envoi désactivé
}

// Canned : réponse type.
type Canned struct {
	Item
	Body     string   `json:"body"`
	Internal bool     `json:"internal,omitempty"`
	Types    []string `json:"types,omitempty"`
}

// MessagesDoc : modèles d'e-mail et réponses types.
type MessagesDoc struct {
	Templates []Template `json:"templates"`
	Canned    []Canned   `json:"canned"`
}
