package ticketconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Service : configuration publiée, partagée avec les autres fonctionnalités via
// d.Service("ticketconfig").
type Service struct {
	d     *deps.Deps
	mu    sync.RWMutex
	cur   *Config
	wf    sync.Map // identifiant de version → *Workflow (une version publiée est immuable)
	hooks []func(ctx context.Context, old, cur *Config)
}

// Current : configuration en service (jamais nil après l'amorçage).
func (s *Service) Current() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cur
}

// OnPublish ajoute un rappel exécuté après chaque publication.
func (s *Service) OnPublish(fn func(ctx context.Context, old, cur *Config)) {
	s.hooks = append(s.hooks, fn)
}

// Workflow : workflow d'un ticket, dans la version qui le gouverne.
func (s *Service) Workflow(ctx context.Context, versionID, key string) *Workflow {
	if versionID != "" {
		if w, ok := s.wf.Load(versionID); ok {
			return w.(*Workflow)
		}
		var raw []byte
		if s.d.DB.QueryRow(ctx, `SELECT doc FROM ticket_config_versions WHERE id::text=$1 AND domain='workflow' AND state<>'draft'`, versionID).Scan(&raw) == nil {
			if v, err := DecodeDoc(DomWorkflow, raw); err == nil {
				s.wf.Store(versionID, v)
				return v.(*Workflow)
			}
		}
	}
	return s.Current().Workflows[key]
}

// reload relit les versions publiées.
func (s *Service) reload(ctx context.Context) error {
	rows, err := s.d.DB.Query(ctx, `SELECT id::text, domain, key, version, doc, coalesce(published_by::text,''), published_by_name FROM ticket_config_versions WHERE state='published'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	c := &Config{Workflows: map[string]*Workflow{}, Meta: map[string]VersionMeta{}}
	for rows.Next() {
		var m VersionMeta
		var domain, key string
		var raw []byte
		if err := rows.Scan(&m.ID, &domain, &key, &m.Version, &raw, &m.PublisherID, &m.Publisher); err != nil {
			return err
		}
		doc, err := DecodeDoc(domain, raw)
		if err != nil {
			return fmt.Errorf("configuration du ticketing (%s %s v%d) : %w", domain, key, m.Version, err)
		}
		c.Set(key, doc)
		c.Meta[DocKey(domain, key)] = m
		if domain == DomWorkflow {
			s.wf.Store(m.ID, doc)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	c.Compile()
	s.mu.Lock()
	s.cur = c
	s.mu.Unlock()
	return nil
}

// ---------- Usage ----------

// kind : élément de configuration rattaché à des tickets.
type kind struct {
	domain, name, label string
	list                func(c *Config) []Item
	usage               string // SELECT clé, total, ouverts
	replace             bool   // un élément archivé encore utilisé exige un remplaçant
}

const (
	openTicket = `status_category NOT IN ('resolved','closed')`
	counts     = `count(*), count(*) FILTER (WHERE ` + openTicket + `)`
)

var kinds = []kind{
	{DomTypes, "type", "Type", func(c *Config) []Item { return itemsOf(c.Types.Types, func(x *TicketType) Item { return x.Item }) },
		`SELECT type, ` + counts + ` FROM tickets GROUP BY 1`, false},
	{DomPriorities, "priority", "Priorité", func(c *Config) []Item { return itemsOf(c.Priorities.Levels, func(x *Priority) Item { return x.Item }) },
		`SELECT priority_key, ` + counts + ` FROM tickets GROUP BY 1`, true},
	{DomQueues, "queue", "File", func(c *Config) []Item { return itemsOf(c.Queues.Queues, func(x *Queue) Item { return x.Item }) },
		`SELECT q.key, ` + counts + ` FROM tickets t JOIN ticket_queues q ON q.id=t.queue_id GROUP BY 1`, true},
	{DomCategories, "category", "Catégorie", func(c *Config) []Item {
		return itemsOf(c.Categories.Categories, func(x *Category) Item { return x.Item })
	}, `SELECT category_key, ` + counts + ` FROM tickets GROUP BY 1`, true},
	{DomLists, "tag", "Étiquette", func(c *Config) []Item { return itemsOf(c.Lists.Tags, func(x *Tag) Item { return x.Item }) },
		`SELECT x, ` + counts + ` FROM tickets, unnest(tags) x GROUP BY 1`, false},
	{DomLists, "closure_code", "Code de clôture", func(c *Config) []Item { return c.Lists.ClosureCodes }, `SELECT closure_code, ` + counts + ` FROM tickets GROUP BY 1`, false},
	{DomLists, "hold_reason", "Motif d'attente", func(c *Config) []Item { return c.Lists.HoldReasons }, `SELECT hold_reason, ` + counts + ` FROM tickets GROUP BY 1`, false},
	{DomLists, "reject_reason", "Motif de refus", func(c *Config) []Item { return c.Lists.RejectReasons }, `SELECT reject_reason, ` + counts + ` FROM tickets GROUP BY 1`, false},
	{DomLists, "source", "Source", func(c *Config) []Item { return c.Lists.Sources }, `SELECT source, ` + counts + ` FROM tickets GROUP BY 1`, false},
	{DomFields, "field", "Champ", func(c *Config) []Item { return itemsOf(c.Fields.Fields, func(x *Field) Item { return x.Item }) },
		`SELECT x, ` + counts + ` FROM tickets, jsonb_object_keys(custom) x GROUP BY 1`, false},
}

// Count : tickets rattachés à un élément.
type Count struct {
	Total int `json:"total"`
	Open  int `json:"open"`
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func usage(ctx context.Context, db querier, sql string) (map[string]Count, error) {
	rows, err := db.Query(ctx, sql)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Count{}
	for rows.Next() {
		var k *string
		var c Count
		if err := rows.Scan(&k, &c.Total, &c.Open); err != nil {
			return nil, err
		}
		if k != nil && *k != "" {
			out[*k] = c
		}
	}
	return out, rows.Err()
}

// replacement : élément archivé, à remplacer sur les tickets ouverts.
type replacement struct{ kind, from, to string }

// CheckUsage compare deux configurations à l'usage réel : un élément qui a servi
// ne se supprime pas, un élément archivé encore utilisé demande un remplaçant.
func CheckUsage(old, cur *Config, k kind, used map[string]Count) (errs []string, repl []replacement) {
	now := map[string]Item{}
	for _, i := range k.list(cur) {
		now[i.Key] = i
	}
	for _, i := range k.list(old) {
		n, still := now[i.Key]
		u := used[i.Key]
		switch {
		case !still && u.Total > 0:
			errs = append(errs, fmt.Sprintf("%s « %s » : %d ticket(s) l'utilisent, archivez l'élément au lieu de le supprimer", k.label, i.Label, u.Total))
		case still && n.Archived && u.Open > 0 && n.ReplacedBy == "" && k.replace:
			errs = append(errs, fmt.Sprintf("%s « %s » : %d ticket(s) ouvert(s) l'utilisent, choisissez un remplaçant", k.label, i.Label, u.Open))
		case still && n.Archived && u.Open > 0 && n.ReplacedBy != "":
			repl = append(repl, replacement{k.name, i.Key, n.ReplacedBy})
		}
	}
	return errs, repl
}

// ---------- Publication ----------

// PublishItem : document à mettre en service.
type PublishItem struct {
	Domain, Key string
	Doc         any
}

// ErrInvalid : publication refusée, avec la liste des problèmes.
type ErrInvalid struct{ Issues []Issue }

func (e *ErrInvalid) Error() string {
	for _, i := range e.Issues {
		if i.Level == "error" {
			return i.Message
		}
	}
	return "Configuration invalide"
}

// Overlay : configuration courante avec ces documents par-dessus.
func (s *Service) Overlay(items []PublishItem) *Config {
	c := s.Current().Clone()
	for _, it := range items {
		c.Set(it.Key, it.Doc)
	}
	return c.Compile()
}

func touches(items []PublishItem, domain string) bool {
	return slices.ContainsFunc(items, func(i PublishItem) bool { return i.Domain == domain })
}

// Check valide des documents avant publication : structure, références, usage et
// droits de la personne sur les actions qui touchent au parc.
func (s *Service) Check(ctx context.Context, items []PublishItem, p *rbac.Principal) ([]Issue, error) {
	next := s.Overlay(items)
	refs, err := s.refs(ctx)
	if err != nil {
		return nil, err
	}
	issues := Validate(next, refs)
	old := s.Current()
	for _, k := range kinds {
		if !touches(items, k.domain) {
			continue
		}
		used, err := usage(ctx, s.d.DB, k.usage)
		if err != nil {
			return nil, err
		}
		errs, _ := CheckUsage(old, next, k, used)
		for _, e := range errs {
			issues = append(issues, Issue{Level: "error", Domain: k.domain, Message: e})
		}
	}
	if p == nil {
		return issues, nil
	}
	missing := map[string]bool{}
	for _, it := range items {
		WalkActions(it.Doc, func(a *Action) {
			perm := MachineActions[a.Kind]
			if id := it.Domain + it.Key + perm; perm != "" && !p.Can(perm) && !missing[id] {
				missing[id] = true
				issues = append(issues, Issue{Level: "error", Domain: it.Domain, Key: it.Key,
					Message: fmt.Sprintf("les actions sur les machines s'exécutent avec les droits de la personne qui publie : il vous manque « %s »", perm)})
			}
		})
	}
	return issues, nil
}

// CheckApproval contrôle les étapes d'approbation d'un élément du catalogue.
func (s *Service) CheckApproval(ctx context.Context, a *Approval) error {
	refs, err := s.refs(ctx)
	if err != nil {
		return err
	}
	k := &checker{c: s.Current(), refs: refs}
	k.approval("", a, nil)
	if len(k.out) > 0 {
		return core.ErrBadRequest(k.out[0].Message)
	}
	return nil
}

// Publish met en service un ensemble de documents : tout passe, ou rien.
func (s *Service) Publish(ctx context.Context, items []PublishItem, p *rbac.Principal, comment string) error {
	issues, err := s.Check(ctx, items, p)
	if err != nil {
		return err
	}
	if HasErrors(issues) {
		return &ErrInvalid{issues}
	}
	old, next := s.Current(), s.Overlay(items)
	order := func(d string) int { return slices.IndexFunc(Domains, func(x Domain) bool { return x.Name == d }) }
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b PublishItem) int { return order(a.Domain) - order(b.Domain) })
	actor := core.ActorFrom(ctx)
	var by any
	if actor.UserID != "" {
		by = actor.UserID
	}
	err = pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
			return err
		}
		for _, it := range items {
			raw, err := json.Marshal(it.Doc)
			if err != nil {
				return err
			}
			// Une publication simultanée aurait changé la base de la validation.
			var live string
			if err := tx.QueryRow(ctx, `SELECT id::text FROM ticket_config_versions WHERE domain=$1 AND key=$2 AND state='published'`, it.Domain, it.Key).Scan(&live); err != nil && !core.IsNoRows(err) {
				return err
			}
			if live != old.Meta[DocKey(it.Domain, it.Key)].ID {
				return core.ErrConflict("La configuration vient d'être publiée par quelqu'un d'autre : rechargez la page")
			}
			if _, err := tx.Exec(ctx, `UPDATE ticket_config_versions SET state='previous' WHERE domain=$1 AND key=$2 AND state='published'`, it.Domain, it.Key); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM ticket_config_versions WHERE domain=$1 AND key=$2 AND state='draft'`, it.Domain, it.Key); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_config_versions(domain, key, version, state, doc, comment, author, published_by, published_by_name, published_at)
				VALUES ($1,$2,(SELECT coalesce(max(version),0)+1 FROM ticket_config_versions WHERE domain=$1 AND key=$2),'published',$3,$4,$5,$6,$5,now())`,
				it.Domain, it.Key, raw, comment, actor.Username, by); err != nil {
				return err
			}
			if q, ok := it.Doc.(*QueuesDoc); ok {
				if err := projectQueues(ctx, tx, q); err != nil {
					return err
				}
			}
		}
		// Contrôle d'usage refait sous verrou, puis remplacement sur les tickets ouverts.
		for _, k := range kinds {
			if !touches(items, k.domain) {
				continue
			}
			used, err := usage(ctx, tx, k.usage)
			if err != nil {
				return err
			}
			errs, repl := CheckUsage(old, next, k, used)
			if len(errs) > 0 {
				return core.ErrConflict(errs[0])
			}
			for _, r := range repl {
				if err := replaceOpen(ctx, tx, next, r); err != nil {
					return err
				}
			}
		}
		return relabel(ctx, tx, old, next, items)
	})
	if err != nil {
		return err
	}
	if err := s.reload(ctx); err != nil {
		return err
	}
	cur := s.Current()
	for _, it := range items {
		if err := s.d.Audit.Record(ctx, "ticketconfig.publish", DocKey(it.Domain, it.Key), "", map[string]any{
			"version": cur.Meta[DocKey(it.Domain, it.Key)].Version, "comment": comment, "changes": len(Diff(old.Get(it.Domain, it.Key), it.Doc))}); err != nil {
			return err
		}
	}
	for _, fn := range s.hooks {
		fn(ctx, old, cur)
	}
	s.d.Publish(ctx, "ticketconfig.published", map[string]any{"by": actor.Username})
	return nil
}

func replaceOpen(ctx context.Context, tx pgx.Tx, c *Config, r replacement) error {
	var err error
	switch r.kind {
	case "priority":
		_, err = tx.Exec(ctx, `UPDATE tickets SET priority_key=$2, priority=$3 WHERE priority_key=$1 AND `+openTicket, r.from, r.to, c.Rank(r.to))
	case "queue":
		_, err = tx.Exec(ctx, `UPDATE tickets SET queue_id=(SELECT id FROM ticket_queues WHERE key=$2) WHERE queue_id=(SELECT id FROM ticket_queues WHERE key=$1) AND `+openTicket, r.from, r.to)
	case "category":
		_, err = tx.Exec(ctx, `UPDATE tickets SET category_key=$2, category=$3 WHERE category_key=$1 AND `+openTicket, r.from, r.to, c.Category(r.to).Label)
	case "tag":
		_, err = tx.Exec(ctx, `UPDATE tickets SET tags=array_append(array_remove(array_remove(tags,$1),$2),$2) WHERE $1=ANY(tags) AND `+openTicket, r.from, r.to)
	case "closure_code", "hold_reason", "reject_reason", "source":
		_, err = tx.Exec(ctx, `UPDATE tickets SET `+r.kind+`=$2 WHERE `+r.kind+`=$1 AND `+openTicket, r.from, r.to)
	}
	return err
}

// relabel suit les renommages et l'ordre des priorités : les tickets gardent une
// copie du libellé de catégorie et du rang, pour le tri et la recherche.
func relabel(ctx context.Context, tx pgx.Tx, old, cur *Config, items []PublishItem) error {
	if touches(items, DomCategories) {
		for _, x := range cur.Categories.Categories {
			if _, err := tx.Exec(ctx, `UPDATE tickets SET category=$2 WHERE category_key=$1 AND category<>$2`, x.Key, x.Label); err != nil {
				return err
			}
		}
	}
	if touches(items, DomPriorities) {
		for _, x := range cur.Priorities.Levels {
			if r := cur.Rank(x.Key); r > 0 && r != old.Rank(x.Key) {
				if _, err := tx.Exec(ctx, `UPDATE tickets SET priority=$2 WHERE priority_key=$1`, x.Key, r); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// projectQueues reporte le document des files dans les tables relationnelles.
func projectQueues(ctx context.Context, tx pgx.Tx, q *QueuesDoc) error {
	keys := []string{}
	for _, x := range q.Queues {
		keys = append(keys, x.Key)
	}
	// D'abord les suppressions (CheckUsage a refusé celles qui ont servi), puis
	// des noms provisoires, pour permettre d'échanger deux libellés.
	if _, err := tx.Exec(ctx, `DELETE FROM ticket_queues q WHERE NOT (coalesce(q.key,'') = ANY($1)) AND NOT EXISTS (SELECT 1 FROM tickets WHERE queue_id=q.id)`, keys); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ticket_queues SET name='~'||id::text WHERE key=ANY($1)`, keys); err != nil {
		return err
	}
	for _, x := range q.Queues {
		users, groups := []string{}, []string{}
		for _, m := range x.Members {
			if m.Kind == "ldap_group" {
				groups = append(groups, core.NormDN(m.Value))
			} else {
				users = append(users, m.Value)
			}
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO ticket_queues(key, name, description, email, ldap_groups, archived) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (key) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description, email=EXCLUDED.email, ldap_groups=EXCLUDED.ldap_groups, archived=EXCLUDED.archived
			RETURNING id::text`, x.Key, x.Label, x.Description, x.Email, groups, x.Archived).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ticket_queue_members WHERE queue_id::text=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ticket_queue_members(queue_id, user_id) SELECT $1::text::uuid, id FROM users WHERE username=ANY($2)`, id, users); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Références externes ----------

// appName : nom portable d'une application du catalogue logiciel.
const appName = `name||' '||version||' ('||os||')'`

func (s *Service) refs(ctx context.Context) (*Refs, error) {
	r := &Refs{}
	for _, x := range []struct {
		dst *map[string]bool
		sql string
	}{
		{&r.Users, `SELECT username FROM users`}, {&r.Roles, `SELECT name FROM roles`}, {&r.Scripts, `SELECT name FROM scripts`},
		{&r.Apps, `SELECT ` + appName + ` FROM apps`}, {&r.Policies, `SELECT name FROM policies`}, {&r.Webhooks, `SELECT name FROM webhooks`},
		{&r.Articles, `SELECT ref FROM kb_articles`}, {&r.Classes, `SELECT id FROM cmdb_classes`},
	} {
		rows, err := s.d.DB.Query(ctx, x.sql)
		if err != nil {
			return nil, err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return nil, err
		}
		m := map[string]bool{}
		for _, n := range names {
			m[n] = true
		}
		*x.dst = m
	}
	return r, nil
}

// ---------- Brouillons ----------

// Draft : brouillon d'un document.
type Draft struct {
	Rev         int             `json:"rev"`
	Doc         json.RawMessage `json:"doc"`
	Author      string          `json:"author"`
	UpdatedAt   time.Time       `json:"updated_at"`
	BaseVersion int             `json:"base_version"`
	Comment     string          `json:"comment"`
}

func (s *Service) draft(ctx context.Context, domain, key string) (*Draft, error) {
	var d Draft
	err := s.d.DB.QueryRow(ctx, `SELECT rev, doc, author, updated_at, base_version, comment FROM ticket_config_versions WHERE domain=$1 AND key=$2 AND state='draft'`, domain, key).
		Scan(&d.Rev, &d.Doc, &d.Author, &d.UpdatedAt, &d.BaseVersion, &d.Comment)
	if core.IsNoRows(err) {
		return nil, nil
	}
	return &d, err
}

// force : remplace le brouillon quelle que soit sa révision (import, réinitialisation).
const force = -1

// saveDraft enregistre un brouillon. rev est la révision lue, 0 s'il n'y en avait pas.
func (s *Service) saveDraft(ctx context.Context, db rower, domain, key string, doc any, rev int, comment string) (int, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return 0, err
	}
	base := s.Current().Meta[DocKey(domain, key)].Version
	author := core.ActorFrom(ctx).Username
	const insert = `INSERT INTO ticket_config_versions(domain, key, state, doc, author, comment, base_version) VALUES ($1,$2,'draft',$3,$4,$5,$6)
		ON CONFLICT (domain, key) WHERE state='draft' DO `
	var out int
	switch {
	case rev > 0:
		err = db.QueryRow(ctx, `UPDATE ticket_config_versions SET doc=$4, rev=rev+1, author=$5, comment=$6, base_version=$7, updated_at=now()
			WHERE domain=$1 AND key=$2 AND state='draft' AND rev=$3 RETURNING rev`, domain, key, rev, raw, author, comment, base).Scan(&out)
	case rev == force:
		err = db.QueryRow(ctx, insert+`UPDATE SET doc=EXCLUDED.doc, rev=ticket_config_versions.rev+1, author=EXCLUDED.author, comment=EXCLUDED.comment,
			base_version=EXCLUDED.base_version, updated_at=now() RETURNING rev`, domain, key, raw, author, comment, base).Scan(&out)
	default:
		err = db.QueryRow(ctx, insert+`NOTHING RETURNING rev`, domain, key, raw, author, comment, base).Scan(&out)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, core.ErrConflict("Ce brouillon a été modifié par quelqu'un d'autre : rechargez la page")
	}
	return out, err
}

type rower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// WalkActions visite toutes les actions d'un document.
func WalkActions(doc any, fn func(*Action)) {
	list := func(l []Action) {
		for i := range l {
			fn(&l[i])
		}
	}
	switch d := doc.(type) {
	case *Workflow:
		for i := range d.Transitions {
			list(d.Transitions[i].Actions)
		}
	case *SLADoc:
		for i := range d.Policies {
			for j := range d.Policies[i].Thresholds {
				list(d.Policies[i].Thresholds[j].Actions)
			}
		}
	case *RulesDoc:
		for i := range d.Rules {
			list(d.Rules[i].Actions)
		}
	}
}
