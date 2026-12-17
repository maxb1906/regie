package portal

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/tickets"
)

var (
	dummyOnce sync.Once
	dummyHash string
)

// dummyVerify coûte autant qu'une vérification réelle (adresse inconnue).
func dummyVerify(pw string) {
	dummyOnce.Do(func() { dummyHash, _ = auth.HashPassword(core.RandomToken(16)) })
	auth.VerifyPassword(pw, dummyHash)
}

// publicTicket : vue du ticket pour le demandeur (sans données internes).
func publicTicket(t tickets.Ticket) map[string]any {
	return map[string]any{
		"id": t.ID, "ref": t.Ref, "type": t.Type, "title": t.Title, "description": t.Description, "status": t.Status,
		"status_label": tickets.StatusLabel(t.Status), "priority": t.Priority, "category": t.Category, "assignee_name": t.AssigneeName,
		"catalog_item_name": t.CatalogItemName, "approval_state": t.ApprovalState, "resolution": t.Resolution,
		"created_at": t.CreatedAt, "updated_at": t.UpdatedAt, "resolved_at": t.ResolvedAt, "closed_at": t.ClosedAt,
	}
}

func (f *feature) svc(w http.ResponseWriter, r *http.Request) *tickets.Service {
	s := f.tk()
	if s == nil {
		core.Fail(w, r, core.ErrUnavailable("Ticketing indisponible"))
	}
	return s
}

func (f *feature) listTickets(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	l, err := s.RequesterTickets(r.Context(), from(r.Context()).ContactID, r.URL.Query().Get("closed") != "1")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(l))
	for _, t := range l {
		out = append(out, publicTicket(t))
	}
	core.OK(w, out)
}

func (f *feature) createTicket(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		CIID        string `json:"ci_id"`
		Impact      int    `json:"impact"`
		Urgency     int    `json:"urgency"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	sess := from(ctx)
	in.Title, in.Description = strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)
	if in.Title == "" && in.Description == "" {
		core.Fail(w, r, core.ErrBadRequest("Décrivez le problème"))
		return
	}
	if in.Title == "" {
		in.Title, _, _ = strings.Cut(in.Description, "\n")
		if rs := []rune(in.Title); len(rs) > 120 {
			in.Title = string(rs[:120]) + "…"
		}
	}
	if in.Impact < 1 || in.Impact > 3 {
		in.Impact = 3
	}
	if in.Urgency < 1 || in.Urgency > 3 {
		in.Urgency = 2
	}
	ci := tickets.CreateInput{Type: "incident", Title: in.Title, Description: in.Description, Impact: in.Impact, Urgency: in.Urgency,
		RequesterContactID: &sess.ContactID, RequesterName: sess.Name, Source: "portal", AuthorContact: sess.ContactID}
	if in.CIID != "" {
		if !f.ownsCI(r, sess.ContactID, in.CIID) {
			core.Fail(w, r, core.ErrBadRequest("Équipement inconnu"))
			return
		}
		ci.CIIDs = []string{in.CIID}
	}
	t, err := s.Create(ctx, ci)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, publicTicket(t))
}

func (f *feature) ownsCI(r *http.Request, contactID, ciID string) bool {
	var ok bool
	_ = f.d.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM cis c WHERE c.id::text=$2 AND (c.owner_contact_id::text=$1
		OR EXISTS (SELECT 1 FROM ci_contacts cc WHERE cc.ci_id=c.id AND cc.contact_id::text=$1)))`, contactID, ciID).Scan(&ok)
	return ok
}

func (f *feature) getTicket(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	t, err := s.RequesterTicket(ctx, from(ctx).ContactID, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cis := []map[string]any{}
	for _, c := range s.CIs(ctx, t.ID) {
		cis = append(cis, map[string]any{"name": c.Name, "class_label": c.Class})
	}
	comments := []map[string]any{}
	for _, c := range s.Comments(ctx, t.ID, false) {
		comments = append(comments, map[string]any{"id": c.ID, "kind": c.Kind, "body": c.Body, "author": c.AuthorName, "staff": c.FromUser, "ts": c.TS})
	}
	out := map[string]any{"ticket": publicTicket(t), "comments": comments, "attachments": s.Attachments(ctx, t.ID, false), "cis": cis}
	if t.FormData != nil && t.CatalogItemID != nil {
		out["form"] = t.Description
	}
	core.OK(w, out)
}

func (f *feature) reply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body string `json:"body"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	sess := from(ctx)
	t, err := s.RequesterTicket(ctx, sess.ContactID, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.RequesterReply(ctx, t, sess.ContactID, in.Body); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) closeTicket(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	t, err := s.RequesterTicket(ctx, from(ctx).ContactID, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.RequesterClose(ctx, t); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) upload(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	sess := from(ctx)
	t, err := s.RequesterTicket(ctx, sess.ContactID, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if !tickets.IsOpen(t.Status) {
		core.Fail(w, r, core.ErrConflict("Ce ticket est clos"))
		return
	}
	a, err := s.StoreAttachment(ctx, t.ID, r, false, sess.Name)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, a)
}

func (f *feature) download(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	t, err := s.RequesterTicket(ctx, from(ctx).ContactID, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	s.ServeAttachment(w, r, t.ID, chi.URLParam(r, "aid"), false)
}

func (f *feature) catalog(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	l, err := s.Catalog(r.Context(), true)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, it := range l {
		out = append(out, map[string]any{"id": it.ID, "name": it.Name, "description": it.Description, "category": it.Category, "requires_approval": it.RequiresApproval})
	}
	core.OK(w, out)
}

func (f *feature) catalogItem(w http.ResponseWriter, r *http.Request) {
	s := f.svc(w, r)
	if s == nil {
		return
	}
	it, err := s.CatalogItem(r.Context(), chi.URLParam(r, "id"))
	if err != nil || !it.Enabled || !it.PortalVisible {
		core.Fail(w, r, core.ErrNotFound("Élément du catalogue introuvable"))
		return
	}
	core.OK(w, map[string]any{"id": it.ID, "name": it.Name, "description": it.Description, "category": it.Category,
		"requires_approval": it.RequiresApproval, "form": it.Form})
}

func (f *feature) order(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FormData map[string]any `json:"form_data"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := f.svc(w, r)
	if s == nil {
		return
	}
	ctx := r.Context()
	t, err := s.Order(ctx, chi.URLParam(r, "id"), tickets.OrderInput{ContactID: from(ctx).ContactID, FormData: in.FormData, Portal: true})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, publicTicket(t))
}

// myCIs : équipements dont le contact est l'utilisateur principal ou un contact.
func (f *feature) myCIs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := f.d.DB.Query(ctx, `SELECT c.id::text, 'CI-'||lpad(c.number::text, 6, '0'), c.name, cl.label, c.status, c.manufacturer, c.model, c.serial,
		c.machine_id IS NOT NULL, c.owner_contact_id::text = $1, m.last_seen
		FROM cis c JOIN cmdb_classes cl ON cl.id=c.class_id LEFT JOIN machines m ON m.id=c.machine_id
		WHERE c.status <> 'retired' AND (c.owner_contact_id::text=$1 OR EXISTS (SELECT 1 FROM ci_contacts cc WHERE cc.ci_id=c.id AND cc.contact_id::text=$1))
		ORDER BY c.name`, from(ctx).ContactID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, ref, name, class, status, man, model, serial string
		var machine, owner bool
		var seen *time.Time
		if err := rows.Scan(&id, &ref, &name, &class, &status, &man, &model, &serial, &machine, &owner, &seen); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "ref": ref, "name": name, "class_label": class, "status": status, "manufacturer": man,
			"model": model, "serial": serial, "agent": machine, "primary": owner, "last_seen": seen})
	}
	core.OK(w, out)
}
