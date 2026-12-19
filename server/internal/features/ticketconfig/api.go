package ticketconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	// Avant « tickets » : les autres fonctionnalités lisent la configuration.
	deps.Add(deps.Feature{Name: "ticketconfig", Order: 5, Register: register})
}

// Of rend le service de configuration.
func Of(d *deps.Deps) *Service {
	s, _ := d.Service("ticketconfig").(*Service)
	return s
}

func register(r chi.Router, d *deps.Deps) {
	s := &Service{d: d}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := s.seed(ctx); err != nil {
		panic(fmt.Errorf("configuration du ticketing : %w", err))
	}
	if err := s.reload(ctx); err != nil {
		panic(err)
	}
	d.Provide("ticketconfig", s)

	r.With(rbac.RequireAny(append([]string{"tickets.read"}, Perms...)...)).Get("/api/ticket-config", s.runtime)
	r.Group(func(r chi.Router) {
		// Administrateur : lecture seule sans droit tickets.config.* ; chaque écriture contrôle le sien.
		r.Use(rbac.RequireAny(append([]string{"settings.admin"}, Perms...)...))
		r.Get("/api/ticket-config/docs", s.list)
		r.Get("/api/ticket-config/docs/{domain}/{key}", s.doc)
		r.Put("/api/ticket-config/docs/{domain}/{key}", s.save)
		r.Delete("/api/ticket-config/docs/{domain}/{key}/draft", s.discard)
		r.Get("/api/ticket-config/docs/{domain}/{key}/versions", s.versions)
		r.Get("/api/ticket-config/docs/{domain}/{key}/versions/{version}", s.version)
		r.Post("/api/ticket-config/docs/{domain}/{key}/restore", s.restore)
		r.Delete("/api/ticket-config/docs/{domain}/{key}", s.retire)
		r.Post("/api/ticket-config/docs/{domain}/{key}/reset", s.reset)
		r.Post("/api/ticket-config/check", s.check)
		r.With(rbac.Require(PermPublish)).Post("/api/ticket-config/publish", s.publish)
		r.Get("/api/ticket-config/usage", s.usageAll)
		r.Get("/api/ticket-config/refs", s.refsAPI)
		r.Get("/api/ticket-config/model", s.model)
		r.Get("/api/ticket-config/export", s.export)
		r.Post("/api/ticket-config/import/preview", s.importPreview)
		r.Post("/api/ticket-config/import", s.importApply)
		r.Post("/api/ticket-config/simulate", s.simulate)
	})
}

// ---------- Configuration en service ----------

// RuntimeQueue : file, sans ses membres.
type RuntimeQueue struct {
	ID          string   `json:"id"`
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Types       []string `json:"types"`
	Archived    bool     `json:"archived"`
}

// runtime : ce dont la console et les intégrations ont besoin pour afficher et
// saisir des tickets. Aucun détail interne (membres, rôles, actions).
func (s *Service) runtime(w http.ResponseWriter, r *http.Request) {
	c := s.Current()
	ids := map[string]string{}
	rows, err := s.d.DB.Query(r.Context(), `SELECT key, id::text FROM ticket_queues WHERE key IS NOT NULL`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var k, id string
	if _, err := pgx.ForEachRow(rows, []any{&k, &id}, func() error { ids[k] = id; return nil }); err != nil {
		core.Fail(w, r, err)
		return
	}
	queues := []RuntimeQueue{}
	for _, q := range c.Queues.Queues {
		queues = append(queues, RuntimeQueue{ID: ids[q.Key], Key: q.Key, Label: q.Label, Description: q.Description, Types: core.NonNil(q.Types), Archived: q.Archived})
	}
	workflows := map[string]any{}
	for key, wf := range c.Workflows {
		list := []map[string]any{}
		for i := range wf.Statuses {
			st := &wf.Statuses[i]
			list = append(list, map[string]any{"key": st.Key, "label": st.Label, "public": st.PublicLabel(), "category": st.Category, "purpose": st.Purpose,
				"color": st.Color, "kanban": st.Kanban, "initial": st.Initial, "final": st.Final})
		}
		workflows[key] = map[string]any{"label": wf.Label, "version": c.Meta[DocKey(DomWorkflow, key)].Version, "statuses": list}
	}
	core.OK(w, map[string]any{
		"types": c.Types.Types, "integrations": c.Types.Integrations, "workflows": workflows,
		"impacts": c.Priorities.Impacts, "urgencies": c.Priorities.Urgencies, "default_impact": c.Priorities.DefaultImpact, "default_urgency": c.Priorities.DefaultUrgency,
		"priorities": c.Priorities.Levels, "matrix": c.Priorities.Matrix, "matrix_by_type": core.NonNilMap(c.Priorities.ByType),
		"queues": queues, "default_queue": c.Queues.Default, "categories": c.Categories.Categories, "fields": c.Fields.Fields, "sections": c.Fields.Sections,
		"tags": c.Lists.Tags, "closure_codes": c.Lists.ClosureCodes, "sources": c.Lists.Sources, "hold_reasons": c.Lists.HoldReasons, "reject_reasons": c.Lists.RejectReasons,
		"kanban": c.Lists.Kanban, "change": c.Lists.Change, "canned": c.Messages.Canned, "warn_pct": c.SLA.WarnPct,
		"counters": itemsOf(c.SLA.Counters, func(x *Counter) Item { return x.Item }), "facts": FactNames, "status_categories": StatusCategories,
	})
}

// ---------- Documents ----------

const noKey = "_"

func target(r *http.Request) (Domain, string, error) {
	d, ok := FindDomain(chi.URLParam(r, "domain"))
	key := chi.URLParam(r, "key")
	if key == noKey {
		key = ""
	}
	if !ok || (d.Name == DomWorkflow) != (key != "") || (key != "" && !keyRe.MatchString(key)) {
		return d, key, core.ErrNotFound("Document de configuration inconnu")
	}
	return d, key, nil
}

// editable : cible de la requête, avec contrôle du droit d'écriture du domaine.
func editable(r *http.Request) (Domain, string, error) {
	d, key, err := target(r)
	if err != nil {
		return d, key, err
	}
	if !rbac.From(r.Context()).Can(d.Perm) {
		return d, key, core.ErrForbidden("Permission manquante : " + d.Perm)
	}
	return d, key, nil
}

// fail rend une configuration invalide avec la liste de ses problèmes.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var inv *ErrInvalid
	if errors.As(err, &inv) {
		core.JSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "invalid_config", "message": inv.Error()}, "issues": inv.Issues})
		return
	}
	core.Fail(w, r, err)
}

type docInfo struct {
	Domain      string     `json:"domain"`
	Key         string     `json:"key"`
	Label       string     `json:"label"`
	Immediate   bool       `json:"immediate"`
	CanEdit     bool       `json:"can_edit"`
	Version     int        `json:"version"`
	PublishedAt *time.Time `json:"published_at"`
	PublishedBy string     `json:"published_by"`
	Comment     string     `json:"comment"`
	DraftRev    int        `json:"draft_rev"`
	DraftBy     string     `json:"draft_by"`
	DraftAt     *time.Time `json:"draft_at"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.d.DB.Query(r.Context(), `SELECT k.domain, k.key, coalesce(p.version,0), p.published_at, coalesce(p.published_by_name,''), coalesce(p.comment,''),
			coalesce(d.rev,0), coalesce(d.author,''), d.updated_at, coalesce(d.doc->>'label', p.doc->>'label', '')
		FROM (SELECT DISTINCT domain, key FROM ticket_config_versions WHERE state IN ('published','draft')) k
		LEFT JOIN ticket_config_versions p ON p.domain=k.domain AND p.key=k.key AND p.state='published'
		LEFT JOIN ticket_config_versions d ON d.domain=k.domain AND d.key=k.key AND d.state='draft'
		ORDER BY k.domain, k.key`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	p := rbac.From(r.Context())
	out := []docInfo{}
	for rows.Next() {
		var x docInfo
		var label string
		if err := rows.Scan(&x.Domain, &x.Key, &x.Version, &x.PublishedAt, &x.PublishedBy, &x.Comment, &x.DraftRev, &x.DraftBy, &x.DraftAt, &label); err != nil {
			core.Fail(w, r, err)
			return
		}
		d, _ := FindDomain(x.Domain)
		x.Label, x.Immediate, x.CanEdit = d.Label, d.Immediate, p.Can(d.Perm)
		if x.Key != "" {
			x.Label = label
		}
		out = append(out, x)
	}
	core.OK(w, map[string]any{"docs": out, "domains": Domains, "can_publish": p.Can(PermPublish)})
}

func (s *Service) doc(w http.ResponseWriter, r *http.Request) {
	d, key, err := target(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	dr, err := s.draft(r.Context(), d.Name, key)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	c := s.Current()
	published := c.Get(d.Name, key)
	if published == nil && dr == nil {
		core.Fail(w, r, core.ErrNotFound("Document de configuration inconnu"))
		return
	}
	out := map[string]any{"domain": d.Name, "key": key, "immediate": d.Immediate, "version": c.Meta[DocKey(d.Name, key)].Version,
		"published": published, "draft": dr, "can_edit": rbac.From(r.Context()).Can(d.Perm), "changes": []Change{}, "issues": []Issue{}}
	if dr != nil {
		doc, err := DecodeDoc(d.Name, dr.Doc)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out["changes"] = Diff(published, doc)
		if out["issues"], err = s.draftIssues(r.Context(), d.Name, key, doc); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	core.OK(w, out)
}

// draftIssues : problèmes d'un brouillon, les autres brouillons étant supposés
// publiés avec lui (un type peut viser un workflow encore en préparation).
func (s *Service) draftIssues(ctx context.Context, domain, key string, doc any) ([]Issue, error) {
	items, err := s.drafts(ctx)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(i PublishItem) bool { return i.Domain == domain && i.Key == key })
	issues, err := s.Check(ctx, append(items, PublishItem{domain, key, doc}), rbac.From(ctx))
	if err != nil {
		return nil, err
	}
	return core.NonNil(slices.DeleteFunc(issues, func(i Issue) bool { return i.Domain != domain || i.Key != key })), nil
}

func (s *Service) drafts(ctx context.Context) ([]PublishItem, error) {
	rows, err := s.d.DB.Query(ctx, `SELECT domain, key, doc FROM ticket_config_versions WHERE state='draft'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PublishItem{}
	for rows.Next() {
		var it PublishItem
		var raw []byte
		if err := rows.Scan(&it.Domain, &it.Key, &raw); err != nil {
			return nil, err
		}
		if it.Doc, err = DecodeDoc(it.Domain, raw); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Service) save(w http.ResponseWriter, r *http.Request) {
	d, key, err := editable(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var in struct {
		Doc     json.RawMessage `json:"doc"`
		Rev     int             `json:"rev"`     // brouillon lu (0 = aucun)
		Version int             `json:"version"` // version lue (domaines immédiats)
		Comment string          `json:"comment"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	doc, err := DecodeDoc(d.Name, in.Doc)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	ctx := r.Context()
	// Un brouillon d'import en attente garde le circuit de publication.
	pending, err := s.draft(ctx, d.Name, key)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if d.Immediate && pending == nil {
		if in.Version != s.Current().Meta[DocKey(d.Name, key)].Version {
			core.Fail(w, r, core.ErrConflict("Cette liste a été modifiée par quelqu'un d'autre : rechargez la page"))
			return
		}
		if err := s.Publish(ctx, []PublishItem{{d.Name, key, doc}}, rbac.From(ctx), trim(in.Comment, 500)); err != nil {
			fail(w, r, err)
			return
		}
		core.OK(w, map[string]any{"version": s.Current().Meta[DocKey(d.Name, key)].Version, "rev": 0, "issues": []Issue{}})
		return
	}
	rev, err := s.saveDraft(ctx, s.d.DB, d.Name, key, doc, max(in.Rev, 0), trim(in.Comment, 500))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	issues, err := s.draftIssues(ctx, d.Name, key, doc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.d.Audit.Record(ctx, "ticketconfig.draft", DocKey(d.Name, key), "", map[string]any{"rev": rev}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"rev": rev, "issues": issues, "changes": Diff(s.Current().Get(d.Name, key), doc)})
}

func trim(v string, n int) string {
	v = strings.TrimSpace(v)
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}

func (s *Service) discard(w http.ResponseWriter, r *http.Request) {
	d, key, err := editable(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	tag, err := s.d.DB.Exec(r.Context(), `DELETE FROM ticket_config_versions WHERE domain=$1 AND key=$2 AND state='draft'`, d.Name, key)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() > 0 {
		if err := s.d.Audit.Record(r.Context(), "ticketconfig.discard", DocKey(d.Name, key), "", nil); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	core.OK(w, map[string]any{"ok": true})
}

type publishInput struct {
	Items []struct {
		Domain string `json:"domain"`
		Key    string `json:"key"`
		Rev    int    `json:"rev"` // révision relue avant publication
	} `json:"items"`
	Comment string `json:"comment"`
}

// selected : brouillons choisis, dans la révision que la personne a relue.
func (s *Service) selected(r *http.Request) ([]PublishItem, publishInput, error) {
	var in publishInput
	if err := core.Decode(r, &in); err != nil {
		return nil, in, err
	}
	if len(in.Items) == 0 {
		return nil, in, core.ErrBadRequest("Aucun brouillon à publier")
	}
	out := []PublishItem{}
	for _, x := range in.Items {
		dr, err := s.draft(r.Context(), x.Domain, x.Key)
		if err != nil {
			return nil, in, err
		}
		if dr == nil {
			return nil, in, core.ErrNotFound("Brouillon introuvable : " + DocKey(x.Domain, x.Key))
		}
		if x.Rev != 0 && x.Rev != dr.Rev {
			return nil, in, core.ErrConflict("Un brouillon a changé depuis votre relecture : rechargez la page")
		}
		if cur := s.Current().Meta[DocKey(x.Domain, x.Key)].Version; dr.BaseVersion != cur {
			return nil, in, core.ErrConflict(fmt.Sprintf("Le brouillon « %s » part de la version %d, la version %d est en service : enregistrez-le de nouveau après relecture", DocKey(x.Domain, x.Key), dr.BaseVersion, cur))
		}
		doc, err := DecodeDoc(x.Domain, dr.Doc)
		if err != nil {
			return nil, in, err
		}
		out = append(out, PublishItem{x.Domain, x.Key, doc})
	}
	return out, in, nil
}

type docDiff struct {
	Domain  string   `json:"domain"`
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	New     bool     `json:"new"`
	Changes []Change `json:"changes"`
}

func (s *Service) diffs(items []PublishItem) []docDiff {
	cur := s.Current()
	out := []docDiff{}
	for _, it := range items {
		d, _ := FindDomain(it.Domain)
		x := docDiff{Domain: it.Domain, Key: it.Key, Label: d.Label, New: cur.Meta[DocKey(it.Domain, it.Key)].Version == 0, Changes: Diff(cur.Get(it.Domain, it.Key), it.Doc)}
		if w, ok := it.Doc.(*Workflow); ok {
			x.Label = "Workflow « " + w.Label + " »"
		}
		out = append(out, x)
	}
	return out
}

func (s *Service) check(w http.ResponseWriter, r *http.Request) {
	items, _, err := s.selected(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	issues, err := s.Check(r.Context(), items, rbac.From(r.Context()))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"issues": core.NonNil(issues), "docs": s.diffs(items)})
}

func (s *Service) publish(w http.ResponseWriter, r *http.Request) {
	items, in, err := s.selected(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.Publish(r.Context(), items, rbac.From(r.Context()), trim(in.Comment, 500)); err != nil {
		fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Versions ----------

type versionInfo struct {
	Version     int        `json:"version"`
	State       string     `json:"state"`
	Comment     string     `json:"comment"`
	PublishedBy string     `json:"published_by"`
	PublishedAt *time.Time `json:"published_at"`
	Tickets     int        `json:"tickets"` // tickets ouverts rattachés (workflows)
}

func (s *Service) versions(w http.ResponseWriter, r *http.Request) {
	d, key, err := target(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	rows, err := s.d.DB.Query(r.Context(), `SELECT version, state, comment, published_by_name, published_at,
			CASE WHEN domain='workflow' THEN (SELECT count(*) FROM tickets t WHERE t.workflow_version_id=v.id AND `+openTicket+`) ELSE 0 END
		FROM ticket_config_versions v WHERE domain=$1 AND key=$2 AND version>0 ORDER BY version DESC LIMIT 200`, d.Name, key)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[versionInfo])
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, core.NonNil(out))
}

func (s *Service) loadVersion(ctx context.Context, domain, key string, version int) (any, error) {
	var raw []byte
	err := s.d.DB.QueryRow(ctx, `SELECT doc FROM ticket_config_versions WHERE domain=$1 AND key=$2 AND version=$3 AND version>0`, domain, key, version).Scan(&raw)
	if core.IsNoRows(err) {
		return nil, core.ErrNotFound("Version introuvable")
	}
	if err != nil {
		return nil, err
	}
	return DecodeDoc(domain, raw)
}

func (s *Service) version(w http.ResponseWriter, r *http.Request) {
	d, key, err := target(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	n, _ := strconv.Atoi(chi.URLParam(r, "version"))
	doc, err := s.loadVersion(r.Context(), d.Name, key, n)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"version": n, "doc": doc, "to_current": Diff(doc, s.Current().Get(d.Name, key)), "from_previous": []Change{}}
	if n > 1 {
		if prev, err := s.loadVersion(r.Context(), d.Name, key, n-1); err == nil {
			out["from_previous"] = Diff(prev, doc)
		}
	}
	core.OK(w, out)
}

func (s *Service) usages(ctx context.Context, domain string) (map[string]map[string]Count, error) {
	out := map[string]map[string]Count{}
	for _, k := range kinds {
		if domain != "" && k.domain != domain {
			continue
		}
		u, err := usage(ctx, s.d.DB, k.usage)
		if err != nil {
			return nil, err
		}
		out[k.name] = u
	}
	return out, nil
}

// keep complète des documents avec les éléments encore portés par des tickets.
func (s *Service) keep(ctx context.Context, items []PublishItem) ([]PublishItem, error) {
	used, err := s.usages(ctx, "")
	if err != nil {
		return nil, err
	}
	next := s.Overlay(items)
	for i, it := range items {
		KeepUsed(s.Current(), next, it.Domain, used)
		items[i].Doc = next.Get(it.Domain, it.Key)
	}
	return items, nil
}

// restore republie une ancienne version comme nouvelle : l'historique reste intact.
func (s *Service) restore(w http.ResponseWriter, r *http.Request) {
	d, key, err := editable(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	if !d.Immediate && !p.Can(PermPublish) {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : "+PermPublish))
		return
	}
	var in struct {
		Version int    `json:"version"`
		Comment string `json:"comment"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	doc, err := s.loadVersion(ctx, d.Name, key, in.Version)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	items, err := s.keep(ctx, []PublishItem{{d.Name, key, doc}})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	comment := fmt.Sprintf("Retour à la version %d", in.Version)
	if c := trim(in.Comment, 400); c != "" {
		comment += " : " + c
	}
	if err := s.Publish(ctx, items, p, comment); err != nil {
		fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"version": s.Current().Meta[DocKey(d.Name, key)].Version})
}

// retire met hors service un workflow que plus aucun type n'utilise. Les tickets
// créés avec lui gardent leur version.
func (s *Service) retire(w http.ResponseWriter, r *http.Request) {
	d, key, err := editable(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if d.Name != DomWorkflow {
		core.Fail(w, r, core.ErrBadRequest("Seul un workflow peut être retiré"))
		return
	}
	if !rbac.From(ctx).Can(PermPublish) {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : "+PermPublish))
		return
	}
	for _, t := range s.Current().Types.Types {
		if t.Workflow == key || slices.ContainsFunc(t.Variants, func(v Variant) bool { return v.Workflow == key }) {
			core.Fail(w, r, core.ErrConflict("Ce workflow est utilisé par le type « "+t.Label+" »"))
			return
		}
	}
	var items int
	if err := s.d.DB.QueryRow(ctx, `SELECT count(*) FROM catalog_items WHERE workflow_key=$1`, key).Scan(&items); err != nil {
		core.Fail(w, r, err)
		return
	}
	if items > 0 {
		core.Fail(w, r, core.ErrConflict(fmt.Sprintf("Ce workflow est utilisé par %d élément(s) du catalogue", items)))
		return
	}
	if s.Current().Lists.Kanban.Workflow == key {
		core.Fail(w, r, core.ErrConflict("Ce workflow donne ses colonnes au tableau Kanban"))
		return
	}
	err = pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM ticket_config_versions WHERE domain='workflow' AND key=$1 AND state='draft'`, key); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE ticket_config_versions SET state='retired' WHERE domain='workflow' AND key=$1 AND state='published'`, key)
		return err
	})
	if err == nil {
		err = s.reload(ctx)
	}
	if err == nil {
		err = s.d.Audit.Record(ctx, "ticketconfig.retire", DocKey(d.Name, key), "", nil)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// reset prépare un brouillon avec le préréglage d'usine.
func (s *Service) reset(w http.ResponseWriter, r *http.Request) {
	d, key, err := editable(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var doc any
	for _, p := range Preset(DefaultLegacy()) {
		if p.Domain == d.Name && p.Key == key {
			doc = p.Doc
		}
	}
	if doc == nil {
		core.Fail(w, r, core.ErrNotFound("Ce workflow ne fait pas partie du préréglage"))
		return
	}
	s.importDrafts(w, r, []PublishItem{{d.Name, key, doc}}, "Préréglage « ITIL Régie »", "ticketconfig.reset")
}

func (s *Service) importDrafts(w http.ResponseWriter, r *http.Request, items []PublishItem, comment, action string) {
	ctx := r.Context()
	items, err := s.keep(ctx, items)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	names := []string{}
	err = pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		for _, it := range items {
			if _, err := s.saveDraft(ctx, tx, it.Domain, it.Key, it.Doc, force, comment); err != nil {
				return err
			}
			names = append(names, DocKey(it.Domain, it.Key))
		}
		return nil
	})
	if err == nil {
		err = s.d.Audit.Record(ctx, action, strings.Join(names, ", "), "", nil)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"drafts": names})
}

// ---------- Usage et références ----------

func (s *Service) usageAll(w http.ResponseWriter, r *http.Request) {
	out, err := s.usages(r.Context(), "")
	if err == nil {
		out["workflow"], err = usage(r.Context(), s.d.DB, `SELECT workflow_key, `+counts+` FROM tickets GROUP BY 1`)
	}
	if err == nil {
		out["status"], err = usage(r.Context(), s.d.DB, `SELECT workflow_key||'/'||status, `+counts+` FROM tickets GROUP BY 1`)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// refsAPI : noms proposés dans les sélecteurs des écrans de configuration.
// model : tous les documents, brouillons compris. L'éditeur y trouve les
// éléments qu'un document peut citer, même s'ils ne sont pas encore publiés.
func (s *Service) model(w http.ResponseWriter, r *http.Request) {
	items, err := s.drafts(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	c := s.Overlay(items)
	out := map[string]any{}
	for _, d := range Domains {
		if d.Name == DomWorkflow {
			out[d.Name] = c.Workflows
		} else {
			out[d.Name] = c.Get(d.Name, "")
		}
	}
	core.OK(w, out)
}

func (s *Service) refsAPI(w http.ResponseWriter, r *http.Request) {
	refs, err := s.refs(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"permissions": rbac.AllPermissions, "template_vars": TemplateVars, "recipients": Recipients, "settable": settable,
		"facts": FactNames, "ops": Ops, "actions": ActionKinds, "machine_actions": MachineActions, "events": TriggerEvents, "auto_events": AutoEvents,
		"approver_kinds": ApproverKinds, "field_types": FieldTypes, "purposes": Purposes}
	for _, k := range RefKinds {
		out[k.Key] = core.NonNil(slices.Sorted(maps.Keys(refs.known(k.Key))))
	}
	core.OK(w, out)
}

// ---------- Transport ----------

func (s *Service) export(w http.ResponseWriter, r *http.Request) {
	var domains []string
	if q := r.URL.Query().Get("domains"); q != "" {
		domains = strings.Split(q, ",")
	}
	p, err := Export(s.Current(), domains, s.d.Version, time.Now())
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	if err := s.d.Audit.Record(r.Context(), "ticketconfig.export", strings.Join(domains, ", "), "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="regie-ticketing.json"`)
	core.OK(w, p)
}

type importInput struct {
	Package Package                      `json:"package"`
	Mapping map[string]map[string]string `json:"mapping"`
	Only    []string                     `json:"only"` // « domaine/clé » retenus (tous si vide)
}

// incoming décode un import, contrôle les droits domaine par domaine et applique
// la correspondance des références.
func (s *Service) incoming(r *http.Request) ([]PublishItem, []MissingRef, error) {
	var in importInput
	if err := core.Decode(r, &in); err != nil {
		return nil, nil, err
	}
	items, err := in.Package.Unpack()
	if err != nil {
		return nil, nil, core.ErrBadRequest(err.Error())
	}
	if len(in.Only) > 0 {
		items = slices.DeleteFunc(items, func(i PublishItem) bool { return !slices.Contains(in.Only, DocKey(i.Domain, i.Key)) })
	}
	if len(items) == 0 {
		return nil, nil, core.ErrBadRequest("Aucun document à importer dans cette sélection")
	}
	p := rbac.From(r.Context())
	for _, it := range items {
		if d, _ := FindDomain(it.Domain); !p.Can(d.Perm) {
			return nil, nil, core.ErrForbidden("Permission manquante : " + d.Perm)
		}
	}
	refs, err := s.refs(r.Context())
	if err != nil {
		return nil, nil, err
	}
	MapRefs(items, in.Mapping)
	return items, MissingRefs(items, refs), nil
}

func (s *Service) importPreview(w http.ResponseWriter, r *http.Request) {
	items, missing, err := s.incoming(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if items, err = s.keep(r.Context(), items); err != nil {
		core.Fail(w, r, err)
		return
	}
	issues, err := s.Check(r.Context(), items, rbac.From(r.Context()))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"docs": s.diffs(items), "missing": missing, "issues": core.NonNil(issues), "ref_kinds": RefKinds})
}

func (s *Service) importApply(w http.ResponseWriter, r *http.Request) {
	items, missing, err := s.incoming(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(missing) > 0 {
		names := []string{}
		for _, m := range missing {
			names = append(names, m.Name)
		}
		sort.Strings(names)
		core.Fail(w, r, core.ErrBadRequest("Références à faire correspondre avant l'import : "+strings.Join(names, ", ")))
		return
	}
	s.importDrafts(w, r, items, "Import JSON", "ticketconfig.import")
}

// ---------- Simulateur ----------

func (s *Service) simulate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SimInput
		Drafts bool `json:"drafts"` // simuler avec les brouillons
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	c := s.Current()
	if in.Drafts {
		items, err := s.drafts(r.Context())
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		c = s.Overlay(items)
		if l := Validate(c, nil); HasErrors(l) {
			fail(w, r, &ErrInvalid{l})
			return
		}
	}
	out, err := Simulate(c, in.SimInput, time.Now())
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	core.OK(w, out)
}
