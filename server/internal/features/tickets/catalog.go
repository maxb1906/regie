package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// FormField : champ du formulaire d'un élément du catalogue.
type FormField struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text | textarea | number | date | select | bool | my_machine
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Help     string   `json:"help,omitempty"`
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
}

const catCols = `id::text, name, description, category, form, requires_approval, approver_ids::text[], queue_id::text, priority, tasks, action, portal_visible, enabled, position`

func scanItem(row pgx.Row) (CatalogItem, error) {
	var it CatalogItem
	var form, tasks, action []byte
	err := row.Scan(&it.ID, &it.Name, &it.Description, &it.Category, &form, &it.RequiresApproval, &it.ApproverIDs, &it.QueueID, &it.Priority,
		&tasks, &action, &it.PortalVisible, &it.Enabled, &it.Position)
	if err != nil {
		return it, err
	}
	_ = json.Unmarshal(form, &it.Form)
	_ = json.Unmarshal(tasks, &it.Tasks)
	_ = json.Unmarshal(action, &it.Action)
	it.Form = core.NonNil(it.Form)
	it.Tasks = core.NonNil(it.Tasks)
	it.ApproverIDs = core.NonNil(it.ApproverIDs)
	return it, nil
}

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

var formTypes = []string{"text", "textarea", "number", "date", "select", "bool", "my_machine"}

func (f *feature) saveCatalogItem(w http.ResponseWriter, r *http.Request) {
	var in CatalogItem
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	keys := map[string]bool{}
	for i, fl := range in.Form {
		fl.Key = strings.TrimSpace(fl.Key)
		if fl.Key == "" {
			fl.Key = "champ_" + strconv.Itoa(i+1)
		}
		if keys[fl.Key] || !slices.Contains(formTypes, fl.Type) || strings.TrimSpace(fl.Label) == "" {
			core.Fail(w, r, core.ErrBadRequest("Champ de formulaire invalide : « "+fl.Label+" »"))
			return
		}
		if fl.Type == "select" && len(fl.Options) == 0 {
			core.Fail(w, r, core.ErrBadRequest("La liste « "+fl.Label+" » doit proposer des options"))
			return
		}
		keys[fl.Key] = true
		in.Form[i] = fl
	}
	tasks := []TaskTemplate{}
	for _, t := range in.Tasks {
		if strings.TrimSpace(t.Title) != "" {
			t.Title = strings.TrimSpace(t.Title)
			tasks = append(tasks, t)
		}
	}
	if in.Action.Kind != "" && in.Action.Kind != "deploy_app" {
		core.Fail(w, r, core.ErrBadRequest("Action automatique inconnue"))
		return
	}
	if in.Action.Kind == "deploy_app" {
		hasMachine := false
		for _, fl := range in.Form {
			hasMachine = hasMachine || fl.Type == "my_machine"
		}
		if in.Action.AppID == "" {
			core.Fail(w, r, core.ErrBadRequest("Choisissez l'application du catalogue à déployer"))
			return
		}
		if !hasMachine {
			core.Fail(w, r, core.ErrBadRequest("Le déploiement automatique nécessite un champ « poste du demandeur » dans le formulaire"))
			return
		}
	}
	if in.Priority < 1 || in.Priority > 4 {
		in.Priority = 3
	}
	form, _ := json.Marshal(core.NonNil(in.Form))
	tk, _ := json.Marshal(tasks)
	act, _ := json.Marshal(in.Action)
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO catalog_items(name, description, category, form, requires_approval, approver_ids, queue_id, priority, tasks, action,
			portal_visible, enabled, position) VALUES ($1,$2,$3,$4,$5,$6::text[]::uuid[],$7,$8,$9,$10,$11,$12,$13) RETURNING id::text`,
			in.Name, in.Description, strings.TrimSpace(in.Category), form, in.RequiresApproval, core.NonNil(in.ApproverIDs), nullStr(ptr(in.QueueID)), in.Priority,
			tk, act, in.PortalVisible, in.Enabled, in.Position).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(ctx, `UPDATE catalog_items SET name=$2, description=$3, category=$4, form=$5, requires_approval=$6, approver_ids=$7::text[]::uuid[],
			queue_id=$8, priority=$9, tasks=$10, action=$11, portal_visible=$12, enabled=$13, position=$14, updated_at=now() WHERE id::text=$1`,
			id, in.Name, in.Description, strings.TrimSpace(in.Category), form, in.RequiresApproval, core.NonNil(in.ApproverIDs), nullStr(ptr(in.QueueID)), in.Priority,
			tk, act, in.PortalVisible, in.Enabled, in.Position)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "ticket.catalog_save", in.Name, "", map[string]any{"id": id})
	core.OK(w, map[string]any{"id": id})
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

// OrderInput : commande d'un élément du catalogue.
type OrderInput struct {
	ContactID string         `json:"requester_contact_id"`
	FormData  map[string]any `json:"form_data"`
	Portal    bool           `json:"-"`
}

// validateForm contrôle la saisie et rend la description lisible. Pour un champ
// « poste du demandeur », la valeur est l'identifiant d'un CI dont le contact est
// l'utilisateur principal.
func (f *feature) validateForm(ctx context.Context, it CatalogItem, contactID string, data map[string]any) (string, []string, error) {
	var lines []string
	var machines []string
	clean := map[string]any{}
	for _, fl := range it.Form {
		v, ok := data[fl.Key]
		empty := !ok || v == nil || v == ""
		if empty {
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
				return "", nil, core.ErrBadRequest("« " + fl.Label + " » : oui ou non attendu")
			}
			txt = map[bool]string{true: "oui", false: "non"}[b]
		case "number":
			switch n := v.(type) {
			case float64:
				txt = strconv.FormatFloat(n, 'f', -1, 64)
			case string:
				if _, err := strconv.ParseFloat(n, 64); err != nil {
					return "", nil, core.ErrBadRequest("« " + fl.Label + " » doit être un nombre")
				}
				txt = n
			}
		case "select":
			s, _ := v.(string)
			if !slices.Contains(fl.Options, s) {
				return "", nil, core.ErrBadRequest("Valeur non proposée pour « " + fl.Label + " »")
			}
			txt = s
		case "date":
			s, _ := v.(string)
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return "", nil, core.ErrBadRequest("« " + fl.Label + " » : date attendue")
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
				return "", nil, core.ErrBadRequest("« " + fl.Label + " » : texte attendu")
			}
			if len(s) > 5000 {
				return "", nil, core.ErrBadRequest("« " + fl.Label + " » est trop long")
			}
			txt = strings.TrimSpace(s)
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

// approversFor : approbateurs nommés, sinon comptes pouvant traiter les tickets.
func (f *feature) approversFor(ctx context.Context, it CatalogItem) []string {
	if len(it.ApproverIDs) > 0 {
		return it.ApproverIDs
	}
	out := []string{}
	rows, err := f.d.DB.Query(ctx, `SELECT u.id::text FROM users u JOIN roles r ON r.name=u.role WHERE NOT u.disabled
		AND ('tickets.assign' = ANY(r.permissions) OR '*' = ANY(r.permissions))`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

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
		if v, ok := in.FormData[fl.Key].(string); ok && v != "" && (fl.Type == "text") {
			title += " — " + v
			break
		}
	}
	ci := CreateInput{Type: "request", Title: title, Description: desc, Priority: it.Priority, Category: it.Category,
		QueueID: it.QueueID, CatalogItemID: it.ID, FormData: in.FormData, Tasks: it.Tasks, RequesterName: name,
		Source: "console"}
	if in.ContactID != "" {
		ci.RequesterContactID = &in.ContactID
	}
	if in.Portal {
		ci.Source = "portal"
		ci.AuthorContact = in.ContactID
	}
	approvers := []string{}
	if it.RequiresApproval {
		approvers = f.approversFor(ctx, it)
		if len(approvers) == 0 {
			return Ticket{}, core.ErrUnavailable("Aucun approbateur configuré pour cet élément")
		}
		ci.Status = "pending_approval"
		ci.ApprovalState = "pending"
	}
	t, err := s.Create(ctx, ci)
	if err != nil {
		return t, err
	}
	for _, u := range approvers {
		_, _ = f.d.DB.Exec(ctx, `INSERT INTO ticket_approvals(ticket_id, approver_id, kind) VALUES ($1,$2,'request') ON CONFLICT DO NOTHING`, t.ID, u)
	}
	if len(approvers) > 0 {
		go f.notifyApprovers(context.WithoutCancel(ctx), t.ID, approvers, "Demande")
	} else {
		f.runCatalogAction(ctx, t)
	}
	return t, nil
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

// runCatalogAction : action automatique (ex. déploiement du catalogue L10 sur le poste choisi).
func (f *feature) runCatalogAction(ctx context.Context, t Ticket) {
	if t.CatalogItemID == nil {
		return
	}
	it, err := f.svc.CatalogItem(ctx, *t.CatalogItemID)
	if err != nil || it.Action.Kind != "deploy_app" {
		return
	}
	_, machines, err := f.validateForm(ctx, it, "", t.FormData)
	actx := core.WithActor(context.WithoutCancel(ctx), core.Actor{Username: "catalogue de demandes"})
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
	_, _ = f.d.DB.Exec(actx, `UPDATE tickets SET status='in_progress', responded_at=coalesce(responded_at, now()) WHERE id=$1 AND status='new'`, t.ID)
}

// ---------- Approbations ----------

// Approval : décision d'un approbateur.
type Approval struct {
	ID         string     `json:"id"`
	ApproverID string     `json:"approver_id"`
	Approver   string     `json:"approver"`
	Kind       string     `json:"kind"`
	Decision   string     `json:"decision"`
	Comment    string     `json:"comment"`
	DecidedAt  *time.Time `json:"decided_at"`
}

func (f *feature) approvals(ctx context.Context, ticketID string) []Approval {
	out := []Approval{}
	rows, err := f.d.DB.Query(ctx, `SELECT a.id::text, a.approver_id::text, coalesce(nullif(u.display_name,''), u.username), a.kind, a.decision, a.comment, a.decided_at
		FROM ticket_approvals a JOIN users u ON u.id=a.approver_id WHERE a.ticket_id=$1 ORDER BY a.created_at, u.username`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a Approval
		if rows.Scan(&a.ID, &a.ApproverID, &a.Approver, &a.Kind, &a.Decision, &a.Comment, &a.DecidedAt) == nil {
			out = append(out, a)
		}
	}
	return out
}

func (f *feature) myApprovals(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	rows, err := f.d.DB.Query(r.Context(), `SELECT t.id::text, t.ref, t.type, t.title, t.change_type, t.planned_start, a.kind, a.created_at,
		coalesce(ct.name, t.requester_name, t.created_by_name)
		FROM ticket_approvals a JOIN tickets t ON t.id=a.ticket_id LEFT JOIN contacts ct ON ct.id=t.requester_contact_id
		WHERE a.approver_id::text=$1 AND a.decision='pending' AND t.status IN ('pending_approval','assessment') ORDER BY a.created_at`, p.UserID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ref, typ, title, ctype, kind, who string
		var ps *time.Time
		var ts time.Time
		if rows.Scan(&id, &ref, &typ, &title, &ctype, &ps, &kind, &ts, &who) == nil {
			out = append(out, map[string]any{"id": id, "ref": ref, "type": typ, "title": title, "change_type": ctype, "planned_start": ps,
				"kind": kind, "since": ts, "requester": who})
		}
	}
	core.OK(w, out)
}

// decideRequest : approbation d'une demande du catalogue (un seul accord suffit, un refus clôt).
func (f *feature) decideRequest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	t, err := f.load(ctx, p, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if t.Type != "request" || t.Status != "pending_approval" {
		core.Fail(w, r, core.ErrConflict("Cette demande n'attend pas d'approbation"))
		return
	}
	if in.Decision != "approved" && in.Decision != "rejected" {
		core.Fail(w, r, core.ErrBadRequest("Décision invalide"))
		return
	}
	tag, err := f.d.DB.Exec(ctx, `UPDATE ticket_approvals SET decision=$3, comment=$4, decided_at=now() WHERE ticket_id=$1 AND approver_id::text=$2
		AND kind='request' AND decision='pending'`, t.ID, p.UserID, in.Decision, strings.TrimSpace(in.Comment))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrForbidden("Vous n'êtes pas approbateur de cette demande"))
		return
	}
	label := map[string]string{"approved": "approuvée", "rejected": "refusée"}[in.Decision]
	note := "Demande " + label + " par " + p.Username
	if in.Comment != "" {
		note += " : " + in.Comment
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", note, "", nil)
	if in.Decision == "approved" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE ticket_approvals SET decision='skipped' WHERE ticket_id=$1 AND kind='request' AND decision='pending'`, t.ID)
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET approval_state='approved' WHERE id=$1`, t.ID)
		if err := f.forceStatus(ctx, t, "new"); err != nil {
			core.Fail(w, r, err)
			return
		}
		nt, _ := f.load(ctx, nil, t.ID)
		f.runCatalogAction(ctx, nt)
	} else {
		_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET approval_state='rejected' WHERE id=$1`, t.ID)
		if err := f.forceStatus(ctx, t, "rejected"); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(ctx, "ticket.approval", t.Ref, "", map[string]any{"decision": in.Decision, "comment": in.Comment})
	core.OK(w, map[string]any{"ok": true})
}

// forceStatus change le statut sans les gardes d'interface (décisions d'approbation).
func (f *feature) forceStatus(ctx context.Context, t Ticket, status string) error {
	sets := `status=$2, updated_at=now()`
	if slices.Contains(pausedStatuses, t.Status) && !slices.Contains(pausedStatuses, status) && t.PausedAt != nil && t.Type != "change" {
		paused := t.PausedMinutes + f.pausedBusinessMinutes(ctx, t.Type, t.Priority, *t.PausedAt)
		r1, r2, _ := f.computeDues(ctx, t.Type, t.Priority, t.CreatedAt, paused)
		if _, err := f.d.DB.Exec(ctx, `UPDATE tickets SET paused_at=NULL, paused_minutes=$2, respond_due=$3, resolve_due=$4 WHERE id=$1`, t.ID, paused, r1, r2); err != nil {
			return err
		}
	}
	if status == "rejected" || status == "closed" {
		sets += `, closed_at=now()`
	}
	if _, err := f.d.DB.Exec(ctx, `UPDATE tickets SET `+sets+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", "Statut : "+StatusLabel(t.Status)+" → "+StatusLabel(status), "", nil)
	if status == "rejected" {
		go f.notifyRequester(context.WithoutCancel(ctx), t.ID, "status")
	}
	if t.Type == "change" {
		f.svc.fireChange(ctx, t.ID, status)
	}
	return nil
}

// ---------- Tâches enfants ----------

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
	if strings.TrimSpace(in.Title) == "" {
		core.Fail(w, r, core.ErrBadRequest("Intitulé obligatoire"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO ticket_tasks(ticket_id, title, queue_id, position) VALUES ($1,$2,$3,
		(SELECT coalesce(max(position),0)+1 FROM ticket_tasks WHERE ticket_id=$1))`, t.ID, strings.TrimSpace(in.Title), nullStr(ptr(in.QueueID))); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addComment(ctx, f.d.DB, t.ID, "system", "Tâche ajoutée : "+strings.TrimSpace(in.Title), "", nil)
	core.OK(w, map[string]any{"ok": true})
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
	if err == nil && in.AssigneeID != nil {
		_, err = f.d.DB.Exec(ctx, `UPDATE ticket_tasks SET assignee_id=$2 WHERE id::text=$1`, chi.URLParam(r, "task"), nullStr(*in.AssigneeID))
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}
