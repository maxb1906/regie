package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Éléments du catalogue et leurs formulaires. Depuis la 1.6, une modification
// peut rester en brouillon jusqu'à sa publication ; chaque élément peut avoir son
// workflow et ses étapes d'approbation.

// FormField : champ du formulaire d'un élément du catalogue.
type FormField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`

	// 1.6
	Placeholder string   `json:"placeholder,omitempty"`
	Default     any      `json:"default,omitempty"`
	ShowIf      *tc.Cond `json:"show_if,omitempty"` // conditions sur les champs précédents
	Min         *float64 `json:"min,omitempty"`     // nombre
	Max         *float64 `json:"max,omitempty"`
	MaxLength   int      `json:"max_length,omitempty"` // texte
	Pattern     string   `json:"pattern,omitempty"`    // expression régulière (texte)
	PatternHelp string   `json:"pattern_help,omitempty"`
}

// TaskTemplate : tâche enfant créée à chaque demande.
type TaskTemplate struct {
	Title   string  `json:"title"`
	QueueID *string `json:"queue_id,omitempty"`
}

// CatalogAction : action automatique après approbation.
type CatalogAction struct {
	Kind  string `json:"kind,omitempty"` // "" | deploy_app
	AppID string `json:"app_id,omitempty"`
}

// CatalogItem : élément du catalogue de demandes.
type CatalogItem struct {
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Description      string         `json:"description"`
	Category         string         `json:"category"`
	Form             []FormField    `json:"form"`
	RequiresApproval bool           `json:"requires_approval"`
	ApproverIDs      []string       `json:"approver_ids"`
	QueueID          *string        `json:"queue_id"`
	Priority         int            `json:"priority"`
	Tasks            []TaskTemplate `json:"tasks"`
	Action           CatalogAction  `json:"action"`
	PortalVisible    bool           `json:"portal_visible"`
	Enabled          bool           `json:"enabled"`
	Position         int            `json:"position"`

	// 1.6
	Workflow string       `json:"workflow_key"`       // vide = workflow du type
	Approval *tc.Approval `json:"approval,omitempty"` // étapes propres à l'élément (sinon approver_ids)
	Draft    *CatalogItem `json:"draft,omitempty"`    // modification non publiée
	DraftBy  string       `json:"draft_by,omitempty"`
	DraftAt  *time.Time   `json:"draft_at,omitempty"`
}

const catCols = `id::text, name, description, category, form, requires_approval, approver_ids::text[], queue_id::text, priority, tasks, action, portal_visible, enabled, position,
	workflow_key, approval, draft, draft_by, draft_at`

func scanItem(row pgx.Row) (CatalogItem, error) {
	var it CatalogItem
	var form, tasks, action, approval, draft []byte
	err := row.Scan(&it.ID, &it.Name, &it.Description, &it.Category, &form, &it.RequiresApproval, &it.ApproverIDs, &it.QueueID, &it.Priority,
		&tasks, &action, &it.PortalVisible, &it.Enabled, &it.Position, &it.Workflow, &approval, &draft, &it.DraftBy, &it.DraftAt)
	if err != nil {
		return it, err
	}
	_ = json.Unmarshal(form, &it.Form)
	_ = json.Unmarshal(tasks, &it.Tasks)
	_ = json.Unmarshal(action, &it.Action)
	if len(approval) > 0 {
		_ = json.Unmarshal(approval, &it.Approval)
	}
	if len(draft) > 0 {
		_ = json.Unmarshal(draft, &it.Draft)
	}
	it.Form = core.NonNil(it.Form)
	it.Tasks = core.NonNil(it.Tasks)
	it.ApproverIDs = core.NonNil(it.ApproverIDs)
	return it, nil
}

var formTypes = []string{"section", "text", "textarea", "number", "date", "select", "multiselect", "bool", "my_machine"}

// checkItem contrôle et normalise un élément.
func (f *feature) checkItem(ctx context.Context, in *CatalogItem) error {
	in.Draft, in.DraftAt, in.DraftBy = nil, nil, ""
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return core.ErrBadRequest("Nom obligatoire")
	}
	in.Category = strings.TrimSpace(in.Category)
	if len(in.Form) > 100 {
		return core.ErrBadRequest("Formulaire trop long (100 champs au plus)")
	}
	keys := map[string]bool{}
	machine := false
	for i := range in.Form {
		fl := &in.Form[i]
		if fl.Key = strings.TrimSpace(fl.Key); fl.Key == "" {
			fl.Key = "champ_" + strconv.Itoa(i+1)
		}
		if keys[fl.Key] || !slices.Contains(formTypes, fl.Type) || strings.TrimSpace(fl.Label) == "" {
			return core.ErrBadRequest("Champ de formulaire invalide : « " + fl.Label + " »")
		}
		if (fl.Type == "select" || fl.Type == "multiselect") && len(fl.Options) == 0 {
			return core.ErrBadRequest("La liste « " + fl.Label + " » doit proposer des options")
		}
		if fl.Min != nil && fl.Max != nil && *fl.Min > *fl.Max {
			return core.ErrBadRequest("« " + fl.Label + " » : le minimum dépasse le maximum")
		}
		if fl.Pattern != "" {
			if _, err := regexp.Compile(fl.Pattern); err != nil || len(fl.Pattern) > 500 {
				return core.ErrBadRequest("« " + fl.Label + " » : expression de contrôle invalide")
			}
		}
		// Seuls les champs placés avant sont connus au moment de l'évaluation.
		if err := fl.ShowIf.CheckFields(func(k string) bool { return keys[k] }, 1); err != nil {
			return core.ErrBadRequest("« " + fl.Label + " » : " + err.Error() + " (un champ dépend seulement de ceux qui le précèdent)")
		}
		if fl.ShowIf.Empty() {
			fl.ShowIf = nil
		}
		keys[fl.Key] = true
		machine = machine || fl.Type == "my_machine"
	}
	tasks := []TaskTemplate{}
	for _, t := range in.Tasks {
		if t.Title = strings.TrimSpace(t.Title); t.Title != "" {
			tasks = append(tasks, t)
		}
	}
	in.Tasks = tasks
	switch in.Action.Kind {
	case "":
	case "deploy_app":
		if in.Action.AppID == "" {
			return core.ErrBadRequest("Choisissez l'application du catalogue à déployer")
		}
		if !machine {
			return core.ErrBadRequest("Le déploiement automatique nécessite un champ « poste du demandeur » dans le formulaire")
		}
	default:
		return core.ErrBadRequest("Action automatique inconnue")
	}
	c := f.cfg()
	if in.Priority < 1 || in.Priority > 99 || c.Rank(levelKey(c, in.Priority)) != in.Priority {
		in.Priority = c.Rank(c.PriorityFor(c.Types.Integrations.Catalog, 0, 0))
	}
	if in.Workflow != "" && c.Workflows[in.Workflow] == nil {
		return core.ErrBadRequest("Workflow inconnu : " + in.Workflow)
	}
	if w := f.catalogWorkflow(in.Workflow); in.RequiresApproval && w.ApprovalStatus() == nil {
		return core.ErrBadRequest("Ce workflow n'a pas de statut d'approbation")
	}
	if in.Approval != nil && len(in.Approval.Steps) == 0 {
		in.Approval = nil
	}
	if in.Approval != nil {
		// Les issues restent celles du workflow : seules les étapes sont propres à l'élément.
		in.Approval.ApprovedTo, in.Approval.RejectedTo = "", ""
		if err := f.conf.CheckApproval(ctx, in.Approval); err != nil {
			return err
		}
	}
	in.Form, in.ApproverIDs = core.NonNil(in.Form), core.NonNil(in.ApproverIDs)
	return nil
}

func levelKey(c *tc.Config, rank int) string {
	if l := c.LevelAt(rank); l != nil {
		return l.Key
	}
	return ""
}

// storeItem met un élément en service.
func (f *feature) storeItem(ctx context.Context, id string, in CatalogItem) (string, error) {
	form, _ := json.Marshal(in.Form)
	tk, _ := json.Marshal(in.Tasks)
	act, _ := json.Marshal(in.Action)
	var approval any
	if in.Approval != nil {
		approval, _ = json.Marshal(in.Approval)
	}
	args := []any{in.Name, in.Description, in.Category, form, in.RequiresApproval, in.ApproverIDs, nullStr(ptr(in.QueueID)), in.Priority,
		tk, act, in.PortalVisible, in.Enabled, in.Position, in.Workflow, approval}
	old := CatalogItem{}
	if id == "" {
		err := f.d.DB.QueryRow(ctx, `INSERT INTO catalog_items(name, description, category, form, requires_approval, approver_ids, queue_id, priority, tasks, action,
			portal_visible, enabled, position, workflow_key, approval) VALUES ($1,$2,$3,$4,$5,$6::text[]::uuid[],$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id::text`, args...).Scan(&id)
		if err != nil {
			return "", err
		}
	} else {
		var err error
		if old, err = f.svc.CatalogItem(ctx, id); err != nil {
			return "", err
		}
		if _, err := f.d.DB.Exec(ctx, `UPDATE catalog_items SET name=$1, description=$2, category=$3, form=$4, requires_approval=$5, approver_ids=$6::text[]::uuid[],
			queue_id=$7, priority=$8, tasks=$9, action=$10, portal_visible=$11, enabled=$12, position=$13, workflow_key=$14, approval=$15,
			draft=NULL, draft_by='', draft_at=NULL, updated_at=now() WHERE id::text=$16`, append(args, id)...); err != nil {
			return "", err
		}
	}
	in.ID, old.Draft, old.DraftAt, old.DraftBy = id, nil, nil, ""
	_ = f.d.Audit.Record(ctx, "ticket.catalog_save", in.Name, "", map[string]any{"id": id, "changes": tc.Diff(old, in)})
	return id, nil
}

// ---------- Administration ----------

func (f *feature) registerCatalogAdmin(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(rbac.RequireAny("settings.admin", "tickets.config.forms"))
		r.Post("/api/tickets/catalog/draft", f.saveCatalogDraft)
		r.Put("/api/tickets/catalog/{id}/draft", f.saveCatalogDraft)
		r.Delete("/api/tickets/catalog/{id}/draft", f.discardCatalogDraft)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.RequireAny("settings.admin", tc.PermPublish))
		r.Post("/api/tickets/catalog", f.saveCatalogItem)
		r.Put("/api/tickets/catalog/{id}", f.saveCatalogItem)
		r.Post("/api/tickets/catalog/{id}/publish", f.publishCatalogDraft)
		r.Delete("/api/tickets/catalog/{id}", f.deleteCatalogItem)
	})
}

// saveCatalogItem enregistre et met en service aussitôt.
func (f *feature) saveCatalogItem(w http.ResponseWriter, r *http.Request) {
	var in CatalogItem
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := f.checkItem(ctx, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.storeItem(ctx, chi.URLParam(r, "id"), in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

// saveCatalogDraft enregistre une modification sans la mettre en service. Un
// nouvel élément naît désactivé, avec son brouillon.
func (f *feature) saveCatalogDraft(w http.ResponseWriter, r *http.Request) {
	var in CatalogItem
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if err := f.checkItem(ctx, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	if id == "" {
		empty := in
		empty.Enabled = false
		var err error
		if id, err = f.storeItem(ctx, "", empty); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	in.ID = id
	raw, _ := json.Marshal(in)
	tag, err := f.d.DB.Exec(ctx, `UPDATE catalog_items SET draft=$2, draft_by=$3, draft_at=now() WHERE id::text=$1`, id, raw, core.ActorFrom(ctx).Username)
	if err == nil && tag.RowsAffected() == 0 {
		err = core.ErrNotFound("Élément du catalogue introuvable")
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "ticket.catalog_draft", in.Name, "", map[string]any{"id": id})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) discardCatalogDraft(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE catalog_items SET draft=NULL, draft_by='', draft_at=NULL WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "ticket.catalog_discard", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) publishCatalogDraft(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	it, err := f.svc.CatalogItem(ctx, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if it.Draft == nil {
		core.Fail(w, r, core.ErrConflict("Aucun brouillon à publier"))
		return
	}
	d := *it.Draft
	// La configuration a pu changer depuis l'enregistrement du brouillon.
	if err := f.checkItem(ctx, &d); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.storeItem(ctx, it.ID, d); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": it.ID})
}

// ---------- Saisie ----------

// validateForm contrôle la saisie et rend la description lisible. Pour un champ
// « poste du demandeur », la valeur est l'identifiant d'un CI dont le contact est
// l'utilisateur principal. Un champ masqué par ses conditions est ignoré.
func (f *feature) validateForm(ctx context.Context, it CatalogItem, contactID string, data map[string]any) (string, []string, error) {
	lines, machines := []string{}, []string{}
	clean := tc.Facts{}
	for _, fl := range it.Form {
		if fl.Type == "section" || !fl.ShowIf.Match(clean) {
			continue
		}
		bad := func(what string) (string, []string, error) {
			return "", nil, core.ErrBadRequest("« " + fl.Label + " »" + what)
		}
		v, ok := data[fl.Key]
		if l, isList := v.([]any); !ok || v == nil || v == "" || (isList && len(l) == 0) {
			if fl.Required {
				return "", nil, core.ErrBadRequest("Champ obligatoire : " + fl.Label)
			}
			continue
		}
		txt := ""
		switch fl.Type {
		case "bool":
			b, ok := v.(bool)
			if !ok {
				return bad(" : oui ou non attendu")
			}
			txt = map[bool]string{true: "oui", false: "non"}[b]
		case "number":
			n, err := strconv.ParseFloat(strings.TrimSpace(tc.Str(v)), 64)
			if err != nil || n != n {
				return bad(" doit être un nombre")
			}
			if (fl.Min != nil && n < *fl.Min) || (fl.Max != nil && n > *fl.Max) {
				return bad(" : valeur attendue " + between(fl.Min, fl.Max))
			}
			txt = strconv.FormatFloat(n, 'f', -1, 64)
		case "select":
			s, _ := v.(string)
			if !slices.Contains(fl.Options, s) {
				return "", nil, core.ErrBadRequest("Valeur non proposée pour « " + fl.Label + " »")
			}
			txt = s
		case "multiselect":
			l := tc.List(v)
			for _, s := range l {
				if !slices.Contains(fl.Options, s) {
					return "", nil, core.ErrBadRequest("Valeur non proposée pour « " + fl.Label + " »")
				}
			}
			txt = strings.Join(l, ", ")
		case "date":
			s, _ := v.(string)
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return bad(" : date attendue")
			}
			txt = s
		case "my_machine":
			s, _ := v.(string)
			var name string
			var mid *string
			err := f.d.DB.QueryRow(ctx, `SELECT name, machine_id::text FROM cis WHERE id::text=$1 AND ($2 = '' OR owner_contact_id::text=$2)`, s, contactID).Scan(&name, &mid)
			if err != nil {
				return "", nil, core.ErrBadRequest("Poste inconnu pour « " + fl.Label + " »")
			}
			txt = name
			if mid != nil {
				machines = append(machines, *mid)
			}
		default:
			s, ok := v.(string)
			if !ok {
				return bad(" : texte attendu")
			}
			s = strings.TrimSpace(s)
			if limit := 5000; len(s) > limit || (fl.MaxLength > 0 && len([]rune(s)) > fl.MaxLength) {
				return bad(" est trop long")
			}
			if fl.Pattern != "" {
				if re, err := regexp.Compile(`^(?:` + fl.Pattern + `)$`); err != nil || !re.MatchString(s) {
					return bad(" : " + firstNonEmpty(fl.PatternHelp, "format attendu non respecté"))
				}
			}
			txt = s
		}
		clean[fl.Key] = v
		lines = append(lines, fl.Label+" : "+txt)
	}
	for k := range data {
		if _, ok := clean[k]; !ok {
			delete(data, k)
		}
	}
	return strings.Join(lines, "\n"), machines, nil
}

func between(lo, hi *float64) string {
	switch {
	case lo != nil && hi != nil:
		return fmt.Sprintf("entre %g et %g", *lo, *hi)
	case lo != nil:
		return fmt.Sprintf("de %g ou plus", *lo)
	}
	return fmt.Sprintf("de %g ou moins", *hi)
}
