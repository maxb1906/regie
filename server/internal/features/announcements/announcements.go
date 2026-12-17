// Package announcements (1.5) : annonces du portail. Une panne en cours, une
// maintenance prévue ou une information, liées si besoin à des CI de service.
// Le portail les affiche en bandeau ; la console signale les pannes en cours et
// les montre sur les tickets et les CI concernés.
package announcements

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/portal"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "announcements", Order: 60, Register: register, RegisterPublic: registerPublic})
}

type feature struct{ d *deps.Deps }

// Announcement : une annonce.
type Announcement struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"` // outage | maintenance | info
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	StartsAt  time.Time  `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Published bool       `json:"published"`
	CreatedBy string     `json:"created_by"`
	UpdatedAt time.Time  `json:"updated_at"`
	CIs       []CIRef    `json:"cis"`
	State     string     `json:"state"` // upcoming | active | ended | draft
}

// CIRef : CI lié.
type CIRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// State : état d'une annonce à l'instant now.
func State(now time.Time, a Announcement) string {
	switch {
	case !a.Published:
		return "draft"
	case now.Before(a.StartsAt):
		return "upcoming"
	case a.EndsAt != nil && !now.Before(*a.EndsAt):
		return "ended"
	default:
		return "active"
	}
}

// Visible : montrée au portail (en cours, ou maintenance annoncée à l'avance).
func Visible(now time.Time, a Announcement) bool {
	s := State(now, a)
	return s == "active" || (s == "upcoming" && a.Kind == "maintenance")
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("tickets.read"))
		r.Get("/api/announcements", f.list)
		r.Get("/api/announcements/ticket/{ticketID}", f.forTicket)
		r.Get("/api/announcements/ci/{ciID}", f.forCI)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("announcements.write"))
		r.Post("/api/announcements", f.create)
		r.Put("/api/announcements/{id}", f.update)
		r.Delete("/api/announcements/{id}", f.remove)
	})
}

func registerPublic(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.With(portal.RequireContact(d)).Get("/api/portal/announcements", f.portalList)
}

func (f *feature) query(ctx context.Context, where string, args ...any) ([]Announcement, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT a.id, a.kind, a.title, a.body, a.starts_at, a.ends_at, a.published, a.created_by, a.updated_at,
		coalesce((SELECT json_agg(json_build_object('id', c.id, 'name', c.name) ORDER BY c.name) FROM announcement_cis x JOIN cis c ON c.id = x.ci_id WHERE x.announcement_id = a.id), '[]')
		FROM announcements a WHERE `+where+` ORDER BY a.starts_at DESC LIMIT 500`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now()
	out := []Announcement{}
	for rows.Next() {
		var a Announcement
		if err := rows.Scan(&a.ID, &a.Kind, &a.Title, &a.Body, &a.StartsAt, &a.EndsAt, &a.Published, &a.CreatedBy, &a.UpdatedAt, &a.CIs); err != nil {
			return nil, err
		}
		a.CIs = core.NonNil(a.CIs)
		a.State = State(now, a)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	where := "TRUE"
	switch r.URL.Query().Get("filter") {
	case "current": // en cours ou à venir
		where = "a.published AND (a.ends_at IS NULL OR a.ends_at > now())"
	case "outage": // pannes en cours (bandeau de la console)
		where = "a.published AND a.kind = 'outage' AND a.starts_at <= now() AND (a.ends_at IS NULL OR a.ends_at > now())"
	}
	out, err := f.query(r.Context(), where)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// forTicket : annonces en cours touchant un CI du ticket.
func (f *feature) forTicket(w http.ResponseWriter, r *http.Request) {
	out, err := f.query(r.Context(), `a.published AND a.starts_at <= now() + interval '7 days' AND (a.ends_at IS NULL OR a.ends_at > now())
		AND EXISTS (SELECT 1 FROM announcement_cis x JOIN ticket_cis tc ON tc.ci_id = x.ci_id WHERE x.announcement_id = a.id AND tc.ticket_id::text = $1)`, chi.URLParam(r, "ticketID"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

func (f *feature) forCI(w http.ResponseWriter, r *http.Request) {
	out, err := f.query(r.Context(), `a.published AND (a.ends_at IS NULL OR a.ends_at > now() - interval '30 days')
		AND EXISTS (SELECT 1 FROM announcement_cis x WHERE x.announcement_id = a.id AND x.ci_id::text = $1)`, chi.URLParam(r, "ciID"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// Input : champs modifiables.
type Input struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Published bool       `json:"published"`
	CIIDs     []string   `json:"ci_ids"`
}

func (in *Input) validate() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len([]rune(in.Title)) > 200 {
		return core.ErrBadRequest("Titre obligatoire (200 caractères au plus)")
	}
	if in.Kind != "outage" && in.Kind != "maintenance" && in.Kind != "info" {
		return core.ErrBadRequest("Type invalide (outage, maintenance ou info)")
	}
	if len(in.Body) > 20<<10 {
		return core.ErrBadRequest("Message trop long")
	}
	if in.StartsAt == nil {
		now := time.Now()
		in.StartsAt = &now
	}
	if in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt) {
		return core.ErrBadRequest("La fin doit suivre le début")
	}
	return nil
}

func (f *feature) save(ctx context.Context, id string, in Input) (string, error) {
	who := core.ActorFrom(ctx).Username
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if id == "" {
			if err := tx.QueryRow(ctx, `INSERT INTO announcements(kind, title, body, starts_at, ends_at, published, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
				in.Kind, in.Title, in.Body, in.StartsAt, in.EndsAt, in.Published, who).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE announcements SET kind=$2, title=$3, body=$4, starts_at=$5, ends_at=$6, published=$7, updated_at=now() WHERE id::text=$1`,
				id, in.Kind, in.Title, in.Body, in.StartsAt, in.EndsAt, in.Published)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return core.ErrNotFound("Annonce introuvable")
			}
			if _, err := tx.Exec(ctx, `DELETE FROM announcement_cis WHERE announcement_id::text=$1`, id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO announcement_cis(announcement_id, ci_id) SELECT $1::uuid, c.id FROM cis c WHERE c.id::text = ANY($2::text[]) ON CONFLICT DO NOTHING`, id, core.NonNil(in.CIIDs))
		return err
	})
	return id, err
}

func (f *feature) create(w http.ResponseWriter, r *http.Request) {
	f.write(w, r, "")
}

func (f *feature) update(w http.ResponseWriter, r *http.Request) {
	f.write(w, r, chi.URLParam(r, "id"))
}

func (f *feature) write(w http.ResponseWriter, r *http.Request, id string) {
	var in Input
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := in.validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.save(r.Context(), id, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "announcement.save", in.Title, "", map[string]any{"kind": in.Kind, "published": in.Published})
	out, err := f.query(r.Context(), "a.id::text = $1", id)
	if err != nil || len(out) == 0 {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out[0])
}

func (f *feature) remove(w http.ResponseWriter, r *http.Request) {
	tag, err := f.d.DB.Exec(r.Context(), `DELETE FROM announcements WHERE id::text=$1`, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrNotFound("Annonce introuvable"))
		return
	}
	_ = f.d.Audit.Record(r.Context(), "announcement.delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"deleted": true})
}

func (f *feature) portalList(w http.ResponseWriter, r *http.Request) {
	all, err := f.query(r.Context(), "a.published AND (a.ends_at IS NULL OR a.ends_at > now())")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	now := time.Now()
	out := []Announcement{}
	for _, a := range all {
		if Visible(now, a) {
			a.CreatedBy = ""
			out = append(out, a)
		}
	}
	core.OK(w, out)
}
