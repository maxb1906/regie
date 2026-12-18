package tickets

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Catalog : éléments actifs (portal = visibles sur le portail).
func (s *Service) Catalog(ctx context.Context, portal bool) ([]CatalogItem, error) {
	q := `SELECT ` + catCols + ` FROM catalog_items`
	if portal {
		q += ` WHERE enabled AND portal_visible`
	}
	rows, err := s.f.d.DB.Query(ctx, q+` ORDER BY position, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CatalogItem{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// CatalogItem lit un élément.
func (s *Service) CatalogItem(ctx context.Context, id string) (CatalogItem, error) {
	it, err := scanItem(s.f.d.DB.QueryRow(ctx, `SELECT `+catCols+` FROM catalog_items WHERE id::text=$1`, id))
	if core.IsNoRows(err) {
		return it, core.ErrNotFound("Élément du catalogue introuvable")
	}
	return it, err
}

func (f *feature) listCatalog(w http.ResponseWriter, r *http.Request) {
	out, err := f.svc.Catalog(r.Context(), false)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

func (f *feature) getCatalogItem(w http.ResponseWriter, r *http.Request) {
	it, err := f.svc.CatalogItem(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, it)
}

func (f *feature) deleteCatalogItem(w http.ResponseWriter, r *http.Request) {
	var used int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*) FROM tickets WHERE catalog_item_id::text=$1`, chi.URLParam(r, "id")).Scan(&used)
	if used > 0 {
		_, err := f.d.DB.Exec(r.Context(), `UPDATE catalog_items SET enabled=false WHERE id::text=$1`, chi.URLParam(r, "id"))
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		_ = f.d.Audit.Record(r.Context(), "ticket.catalog_disable", chi.URLParam(r, "id"), "", nil)
		core.OK(w, map[string]any{"ok": true, "disabled": true})
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM catalog_items WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "ticket.catalog_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Commande ----------

// Order crée la demande (console ou portail) : formulaire, approbation, tâches.
func (s *Service) Order(ctx context.Context, itemID string, in OrderInput) (Ticket, error) {
	f := s.f
	it, err := s.CatalogItem(ctx, itemID)
	if err != nil {
		return Ticket{}, err
	}
	if !it.Enabled || (in.Portal && !it.PortalVisible) {
		return Ticket{}, core.ErrNotFound("Élément du catalogue indisponible")
	}
	if in.FormData == nil {
		in.FormData = map[string]any{}
	}
	desc, _, err := f.validateForm(ctx, it, in.ContactID, in.FormData)
	if err != nil {
		return Ticket{}, err
	}
	var name string
	if in.ContactID != "" {
		if err := f.d.DB.QueryRow(ctx, `SELECT name FROM contacts WHERE id::text=$1 AND active`, in.ContactID).Scan(&name); err != nil {
			return Ticket{}, core.ErrBadRequest("Demandeur inconnu")
		}
	}
	title := it.Name
	for _, fl := range it.Form {
		if v, ok := in.FormData[fl.Key].(string); ok && v != "" && fl.Type == "text" {
			title += " — " + v
			break
		}
	}
	ci := CreateInput{Type: f.cfg().Types.Integrations.Catalog, Title: title, Description: desc, Priority: it.Priority, Category: it.Category,
		QueueID: it.QueueID, CatalogItemID: it.ID, FormData: in.FormData, Tasks: it.Tasks, RequesterName: name,
		Source: "console", Workflow: it.Workflow, Derived: true}
	if in.ContactID != "" {
		ci.RequesterContactID = &in.ContactID
	}
	if in.Portal {
		ci.Source = "portal"
		ci.AuthorContact = in.ContactID
	}
	if it.RequiresApproval {
		st := f.catalogWorkflow(it.Workflow).ApprovalStatus()
		if st == nil {
			return Ticket{}, core.ErrConflict("Le workflow de cet élément ne prévoit pas d'approbation")
		}
		ci.Status = st.Key
	}
	t, err := s.Create(ctx, ci)
	if err != nil || t.ApprovalState == "pending" {
		return t, err
	}
	f.runCatalogAction(ctx, t)
	return f.load(ctx, nil, t.ID)
}

// catalogWorkflow : workflow d'un élément, celui du type « catalogue » par défaut.
func (f *feature) catalogWorkflow(key string) *tc.Workflow {
	c := f.cfg()
	if w := c.Workflows[key]; key != "" && w != nil {
		return w
	}
	if t := c.Type(c.Types.Integrations.Catalog); t != nil {
		return c.Workflows[t.WorkflowKey(t.DefaultVariant)]
	}
	return nil
}

// OrderInput : commande d'un élément du catalogue.
type OrderInput struct {
	ContactID string         `json:"requester_contact_id"`
	FormData  map[string]any `json:"form_data"`
	Portal    bool           `json:"-"`
}

func (f *feature) orderFromConsole(w http.ResponseWriter, r *http.Request) {
	var in OrderInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	t, err := f.svc.Order(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, t)
}

type catalogDeployer interface {
	DeployApp(ctx context.Context, appID, action string, t core.Targets) (string, error)
}

// ---------- Tâches enfants ----------

// insertTask ajoute une tâche à la fin de la liste.
func (f *feature) insertTask(ctx context.Context, ticketID, title string, queueID *string) error {
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO ticket_tasks(ticket_id, title, queue_id, position) VALUES ($1,$2,$3,
		(SELECT coalesce(max(position),0)+1 FROM ticket_tasks WHERE ticket_id=$1))`, ticketID, title, nullStr(ptr(queueID))); err != nil {
		return err
	}
	return addComment(ctx, f.d.DB, ticketID, "system", "Tâche ajoutée : "+title, "", nil)
}

func (f *feature) addTask(w http.ResponseWriter, r *http.Request) {
	var in TaskTemplate
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		core.Fail(w, r, core.ErrBadRequest("Intitulé obligatoire"))
		return
	}
	if err := f.insertTask(ctx, t.ID, in.Title, in.QueueID); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) tasks(ctx context.Context, ticketID string) []map[string]any {
	out := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT k.id::text, k.title, k.queue_id::text, q.name, k.assignee_id::text, coalesce(nullif(u.display_name,''), u.username),
		k.status, k.done_by, k.done_at FROM ticket_tasks k LEFT JOIN ticket_queues q ON q.id=k.queue_id LEFT JOIN users u ON u.id=k.assignee_id
		WHERE k.ticket_id=$1 ORDER BY k.position, k.created_at`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, status, doneBy string
		var qid, qname, aid, aname *string
		var doneAt *time.Time
		if rows.Scan(&id, &title, &qid, &qname, &aid, &aname, &status, &doneBy, &doneAt) == nil {
			out = append(out, map[string]any{"id": id, "title": title, "queue_id": qid, "queue_name": qname, "assignee_id": aid, "assignee_name": aname,
				"status": status, "done_by": doneBy, "done_at": doneAt})
		}
	}
	return out
}

func (f *feature) updateTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status     *string `json:"status"`
		AssigneeID *string `json:"assignee_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var title string
	if err := f.d.DB.QueryRow(ctx, `SELECT title FROM ticket_tasks WHERE id::text=$1 AND ticket_id=$2`, chi.URLParam(r, "task"), t.ID).Scan(&title); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Status != nil {
		if !slices.Contains([]string{"open", "done", "cancelled"}, *in.Status) {
			core.Fail(w, r, core.ErrBadRequest("Statut de tâche inconnu"))
			return
		}
		_, err = f.d.DB.Exec(ctx, `UPDATE ticket_tasks SET status=$2, done_by=CASE WHEN $2='open' THEN '' ELSE $3 END,
			done_at=CASE WHEN $2='open' THEN NULL ELSE now() END WHERE id::text=$1`, chi.URLParam(r, "task"), *in.Status, core.ActorFrom(ctx).Username)
		if err == nil {
			label := map[string]string{"open": "rouverte", "done": "terminée", "cancelled": "annulée"}[*in.Status]
			_ = addComment(ctx, f.d.DB, t.ID, "system", fmt.Sprintf("Tâche %s : %s", label, title), "", nil)
		}
	}
	if err == nil && in.Status != nil && *in.Status != "open" {
		var open int
		if f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_tasks WHERE ticket_id=$1 AND status='open'`, t.ID).Scan(&open) == nil && open == 0 {
			bg := context.WithoutCancel(ctx)
			f.auto(bg, t.ID, "tasks_done", "")
			f.fire(bg, t.ID, tc.Event{Name: "tasks_done"})
		}
	}
	if err == nil && in.AssigneeID != nil {
		_, err = f.d.DB.Exec(ctx, `UPDATE ticket_tasks SET assignee_id=$2 WHERE id::text=$1`, chi.URLParam(r, "task"), nullStr(*in.AssigneeID))
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// runCatalogAction : action automatique (déploiement d'une application sur le poste choisi).
func (f *feature) runCatalogAction(ctx context.Context, t Ticket) {
	if t.CatalogItemID == nil {
		return
	}
	it, err := f.svc.CatalogItem(ctx, *t.CatalogItemID)
	if err != nil || it.Action.Kind != "deploy_app" {
		return
	}
	_, machines, err := f.validateForm(ctx, it, "", t.FormData)
	actx := system(ctx, "catalogue de demandes")
	if err != nil || len(machines) == 0 {
		_ = addComment(actx, f.d.DB, t.ID, "internal", "Action automatique non lancée : aucun poste avec agent dans la demande.", "", nil)
		return
	}
	dep, ok := f.d.Service("catalog").(catalogDeployer)
	if !ok {
		return
	}
	jobID, err := dep.DeployApp(actx, it.Action.AppID, proto.SoftwareInstall, core.Targets{MachineIDs: machines})
	if err != nil {
		_ = addComment(actx, f.d.DB, t.ID, "internal", "Échec du déploiement automatique : "+err.Error(), "", nil)
		return
	}
	var appName string
	_ = f.d.DB.QueryRow(actx, `SELECT name||' '||version FROM apps WHERE id::text=$1`, it.Action.AppID).Scan(&appName)
	f.svc.RecordAction(actx, t.ID, "deploy", jobID, machines[0], "Installation automatique de "+appName)
	f.tick(actx, t, "action")
	if t.StatusCategory == tc.CatNew {
		if err := f.svc.MoveTo(actx, t, tc.CatOpen, UpdateInput{}); err != nil {
			f.d.Log.Warn("demande non prise en charge après l'action automatique", "ticket", t.Ref, "err", err)
		}
	}
}
