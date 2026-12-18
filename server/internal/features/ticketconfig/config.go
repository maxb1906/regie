package ticketconfig

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Domaines de configuration.
const (
	DomTypes      = "types"
	DomWorkflow   = "workflow"
	DomPriorities = "priorities"
	DomSLA        = "sla"
	DomQueues     = "queues"
	DomRouting    = "routing"
	DomCategories = "categories"
	DomFields     = "fields"
	DomRules      = "rules"
	DomLists      = "lists"
	DomMessages   = "messages"
)

// Domain : droit et mode de publication.
type Domain struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Perm      string `json:"perm"`
	Immediate bool   `json:"immediate"`
}

// Domains : dans l'ordre de dépendance (amorçage, import).
var Domains = []Domain{
	{DomPriorities, "Priorités", "tickets.config.priorities", false},
	{DomLists, "Listes et délais", "tickets.config.forms", true},
	{DomMessages, "Messages", "tickets.config.forms", true},
	{DomQueues, "Files", "tickets.config.queues", true},
	{DomCategories, "Catégories", "tickets.config.forms", true},
	{DomSLA, "SLA", "tickets.config.priorities", false},
	{DomFields, "Champs et formulaires", "tickets.config.forms", false},
	{DomWorkflow, "Workflow", "tickets.config.workflows", false},
	{DomTypes, "Types de tickets", "tickets.config.workflows", false},
	{DomRouting, "Routage", "tickets.config.queues", false},
	{DomRules, "Règles", "tickets.config.workflows", false},
}

// PermPublish : droit de mettre en service un brouillon.
const PermPublish = "tickets.config.publish"

// Perms : permissions de configuration.
var Perms = []string{"tickets.config.workflows", "tickets.config.priorities", "tickets.config.queues", "tickets.config.forms", PermPublish}

// FindDomain retrouve un domaine par son nom.
func FindDomain(name string) (Domain, bool) {
	for _, d := range Domains {
		if d.Name == name {
			return d, true
		}
	}
	return Domain{}, false
}

// NewDoc : document vide du domaine.
func NewDoc(domain string) any {
	switch domain {
	case DomTypes:
		return &TypesDoc{}
	case DomWorkflow:
		return &Workflow{}
	case DomPriorities:
		return &PrioritiesDoc{}
	case DomSLA:
		return &SLADoc{}
	case DomQueues:
		return &QueuesDoc{}
	case DomRouting:
		return &RoutingDoc{}
	case DomCategories:
		return &CategoriesDoc{}
	case DomFields:
		return &FieldsDoc{}
	case DomRules:
		return &RulesDoc{}
	case DomLists:
		return &ListsDoc{}
	case DomMessages:
		return &MessagesDoc{}
	}
	return nil
}

// DecodeDoc décode strictement un document : un champ inconnu est refusé.
func DecodeDoc(domain string, raw []byte) (any, error) {
	v := NewDoc(domain)
	if v == nil {
		return nil, fmt.Errorf("domaine de configuration inconnu : « %s »", domain)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return nil, fmt.Errorf("document « %s » invalide : %w", domain, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("document « %s » invalide : contenu en trop", domain)
	}
	return v, nil
}

// VersionMeta : version publiée d'un document.
type VersionMeta struct {
	ID          string `json:"id"`
	Version     int    `json:"version"`
	PublisherID string `json:"-"`
	Publisher   string `json:"published_by"`
}

// Config : configuration compilée, en lecture seule une fois construite.
type Config struct {
	Types      TypesDoc
	Workflows  map[string]*Workflow
	Priorities PrioritiesDoc
	SLA        SLADoc
	Queues     QueuesDoc
	Routing    RoutingDoc
	Categories CategoriesDoc
	Fields     FieldsDoc
	Rules      RulesDoc
	Lists      ListsDoc
	Messages   MessagesDoc

	// Meta : version publiée de chaque document, par « domaine/clé ».
	Meta map[string]VersionMeta

	calendars map[string]*Calendar
}

// DocKey : « domaine/clé ».
func DocKey(domain, key string) string { return domain + "/" + key }

// Compile prépare les calendriers. À appeler après le dernier Set.
func (c *Config) Compile() *Config {
	c.calendars = map[string]*Calendar{}
	for i := range c.SLA.Calendars {
		if cal, err := c.SLA.Calendars[i].Build(); err == nil {
			c.calendars[c.SLA.Calendars[i].Key] = cal
		}
	}
	return c
}

// Clone : copie superficielle, pour superposer un brouillon sans toucher à l'original.
func (c *Config) Clone() *Config {
	n := *c
	n.Workflows = make(map[string]*Workflow, len(c.Workflows))
	for k, w := range c.Workflows {
		n.Workflows[k] = w
	}
	return &n
}

// Set place un document décodé dans la configuration.
func (c *Config) Set(key string, doc any) {
	switch v := doc.(type) {
	case *TypesDoc:
		c.Types = *v
	case *Workflow:
		if c.Workflows == nil {
			c.Workflows = map[string]*Workflow{}
		}
		c.Workflows[key] = v
	case *PrioritiesDoc:
		c.Priorities = *v
	case *SLADoc:
		c.SLA = *v
	case *QueuesDoc:
		c.Queues = *v
	case *RoutingDoc:
		c.Routing = *v
	case *CategoriesDoc:
		c.Categories = *v
	case *FieldsDoc:
		c.Fields = *v
	case *RulesDoc:
		c.Rules = *v
	case *ListsDoc:
		c.Lists = *v
	case *MessagesDoc:
		c.Messages = *v
	}
}

// Get rend le document d'un domaine (nil s'il n'existe pas).
func (c *Config) Get(domain, key string) any {
	switch domain {
	case DomTypes:
		return &c.Types
	case DomWorkflow:
		if w := c.Workflows[key]; w != nil {
			return w
		}
	case DomPriorities:
		return &c.Priorities
	case DomSLA:
		return &c.SLA
	case DomQueues:
		return &c.Queues
	case DomRouting:
		return &c.Routing
	case DomCategories:
		return &c.Categories
	case DomFields:
		return &c.Fields
	case DomRules:
		return &c.Rules
	case DomLists:
		return &c.Lists
	case DomMessages:
		return &c.Messages
	}
	return nil
}

// ---------- Recherches ----------

// Type retrouve un type par sa clé.
func (c *Config) Type(key string) *TicketType {
	for i := range c.Types.Types {
		if c.Types.Types[i].Key == key {
			return &c.Types.Types[i]
		}
	}
	return nil
}

// PlannedTypes : types au calendrier des changements.
func (c *Config) PlannedTypes() []string {
	out := []string{}
	for _, t := range c.Types.Types {
		if t.Planned {
			out = append(out, t.Key)
		}
	}
	return out
}

// IncidentTypes : types qui signalent une panne (créés par la supervision, une vague en échec ou le portail).
func (c *Config) IncidentTypes() []string {
	out := []string{}
	for _, k := range []string{c.Types.Integrations.Alert, c.Types.Integrations.Failure, c.Types.Integrations.Portal} {
		if k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// Variant retrouve une variante ; key vide = celle par défaut.
func (t *TicketType) Variant(key string) *Variant {
	if key == "" {
		key = t.DefaultVariant
	}
	for i := range t.Variants {
		if key == "" || t.Variants[i].Key == key {
			return &t.Variants[i]
		}
	}
	return nil
}

// WorkflowKey : workflow d'un type, selon la variante.
func (t *TicketType) WorkflowKey(variant string) string {
	if len(t.Variants) > 0 {
		if v := t.Variant(variant); v != nil {
			return v.Workflow
		}
		return ""
	}
	return t.Workflow
}

// Status retrouve un statut.
func (w *Workflow) Status(key string) *Status {
	if w == nil {
		return nil
	}
	for i := range w.Statuses {
		if w.Statuses[i].Key == key {
			return &w.Statuses[i]
		}
	}
	return nil
}

// Initial : statut de départ.
func (w *Workflow) Initial() *Status {
	if w == nil {
		return nil
	}
	for i := range w.Statuses {
		if w.Statuses[i].Initial {
			return &w.Statuses[i]
		}
	}
	return nil
}

// ByPurpose : premier statut ayant ce rôle technique.
func (w *Workflow) ByPurpose(purpose string) *Status {
	if w == nil || purpose == "" {
		return nil
	}
	for i := range w.Statuses {
		if w.Statuses[i].Purpose == purpose {
			return &w.Statuses[i]
		}
	}
	return nil
}

// ApprovalStatus : premier statut qui ouvre une approbation.
func (w *Workflow) ApprovalStatus() *Status {
	if w == nil {
		return nil
	}
	for i := range w.Statuses {
		if w.Statuses[i].Approval != nil {
			return &w.Statuses[i]
		}
	}
	return nil
}

// Transition retrouve une transition par sa clé.
func (w *Workflow) Transition(key string) *Transition {
	if w == nil {
		return nil
	}
	for i := range w.Transitions {
		if w.Transitions[i].Key == key {
			return &w.Transitions[i]
		}
	}
	return nil
}

// Level retrouve un niveau de priorité par sa clé.
func (c *Config) Level(key string) *Priority {
	for i := range c.Priorities.Levels {
		if c.Priorities.Levels[i].Key == key {
			return &c.Priorities.Levels[i]
		}
	}
	return nil
}

// Live suit les remplaçants d'un niveau archivé jusqu'à un niveau en service.
func (c *Config) Live(key string) *Priority {
	for hop := 0; hop < 10; hop++ {
		l := c.Level(key)
		if l == nil || !l.Archived {
			return l
		}
		key = l.ReplacedBy
	}
	return nil
}

// Rank : rang (1 = la plus haute) d'un niveau parmi ceux en service, 0 si inconnu.
func (c *Config) Rank(key string) int {
	l := c.Live(key)
	if l == nil {
		return 0
	}
	n := 0
	for i := range c.Priorities.Levels {
		if c.Priorities.Levels[i].Archived {
			continue
		}
		n++
		if c.Priorities.Levels[i].Key == l.Key {
			return n
		}
	}
	return 0
}

// LevelAt : niveau en service de rang donné.
func (c *Config) LevelAt(rank int) *Priority {
	n := 0
	for i := range c.Priorities.Levels {
		if c.Priorities.Levels[i].Archived {
			continue
		}
		if n++; n == rank {
			return &c.Priorities.Levels[i]
		}
	}
	return nil
}

// Queue retrouve une file.
func (c *Config) Queue(key string) *Queue {
	for i := range c.Queues.Queues {
		if c.Queues.Queues[i].Key == key {
			return &c.Queues.Queues[i]
		}
	}
	return nil
}

// Category retrouve une catégorie par sa clé ou, à défaut, par son libellé.
func (c *Config) Category(keyOrLabel string) *Category {
	if keyOrLabel == "" {
		return nil
	}
	l := c.Categories.Categories
	for i := range l {
		if l[i].Key == keyOrLabel {
			return &l[i]
		}
	}
	for i := range l {
		if !l[i].Archived && strings.EqualFold(l[i].Label, keyOrLabel) {
			return &l[i]
		}
	}
	return nil
}

// CategoryPath : clés de la catégorie et de ses parents.
func (c *Config) CategoryPath(key string) []string {
	out := []string{}
	for i := 0; i < 20 && key != ""; i++ {
		out = append(out, key)
		next := ""
		for j := range c.Categories.Categories {
			if c.Categories.Categories[j].Key == key {
				next = c.Categories.Categories[j].Parent
			}
		}
		key = next
	}
	return out
}

// Field retrouve un champ personnalisé.
func (c *Config) Field(key string) *Field {
	for i := range c.Fields.Fields {
		if c.Fields.Fields[i].Key == key {
			return &c.Fields.Fields[i]
		}
	}
	return nil
}

// Template retrouve un modèle de message.
func (c *Config) Template(key string) *Template {
	for i := range c.Messages.Templates {
		if c.Messages.Templates[i].Key == key {
			return &c.Messages.Templates[i]
		}
	}
	return nil
}

// Counter retrouve un compteur.
func (c *Config) Counter(key string) *Counter {
	for i := range c.SLA.Counters {
		if c.SLA.Counters[i].Key == key {
			return &c.SLA.Counters[i]
		}
	}
	return nil
}

// Policy retrouve une politique SLA.
func (c *Config) Policy(key string) *Policy {
	for i := range c.SLA.Policies {
		if c.SLA.Policies[i].Key == key {
			return &c.SLA.Policies[i]
		}
	}
	return nil
}

// Calendar : calendrier compilé (nil s'il n'existe pas).
func (c *Config) Calendar(key string) *Calendar { return c.calendars[key] }

// ItemLabel : libellé d'un élément de liste, la clé à défaut.
func ItemLabel(l []Item, key string) string {
	for _, i := range l {
		if i.Key == key {
			return i.Label
		}
	}
	return key
}
