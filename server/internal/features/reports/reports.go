// Package reports (1.5) : rapports PDF (parc, patchs, CVE, SLA, licences),
// générés à la demande ou planifiés et envoyés par e-mail. Les 20 derniers
// rapports de chaque planification (et les 20 derniers rapports à la demande)
// restent téléchargeables.
package reports

import (
	"context"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "reports", Order: 80, Register: register, Start: start})
}

const keep = 20

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("reports.read"))
		r.Get("/api/reports/kinds", func(w http.ResponseWriter, r *http.Request) { core.OK(w, Kinds) })
		r.Get("/api/reports/runs", f.listRuns)
		r.Get("/api/reports/runs/{id}/pdf", f.download)
		r.Post("/api/reports/generate", f.generate)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("reports.manage"))
		r.Get("/api/reports/schedules", f.listSchedules)
		r.Post("/api/reports/schedules", f.createSchedule)
		r.Put("/api/reports/schedules/{id}", f.updateSchedule)
		r.Delete("/api/reports/schedules/{id}", f.deleteSchedule)
		r.Post("/api/reports/schedules/{id}/run", f.runNow)
		r.Delete("/api/reports/runs/{id}", f.deleteRun)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "reports.schedules", 45*time.Second, time.Minute, f.runDue)
}

// ---------- Génération ----------

func (f *feature) groupName(ctx context.Context, id string) (string, error) {
	if id == "" {
		return "", nil
	}
	var n string
	err := f.d.DB.QueryRow(ctx, `SELECT name FROM groups WHERE id::text = $1`, id).Scan(&n)
	if core.IsNoRows(err) {
		return "", core.ErrBadRequest("Groupe introuvable")
	}
	return n, err
}

// produce génère le PDF et l'enregistre ; renvoie l'identifiant du rapport.
func (f *feature) produce(ctx context.Context, scheduleID *string, kind, groupID, frequency, by string) (string, []byte, string, error) {
	if kindLabel(kind) == "" {
		return "", nil, "", core.ErrBadRequest("Type de rapport inconnu")
	}
	gname, err := f.groupName(ctx, groupID)
	if err != nil {
		return "", nil, "", err
	}
	now := time.Now()
	from, to := Period(frequency, now)
	doc, err := f.build(ctx, request{Kind: kind, GroupID: groupID, GroupName: gname, From: from, To: to}, now)
	if err != nil {
		return "", nil, "", err
	}
	b, err := doc.Bytes()
	if err != nil {
		return "", nil, "", err
	}
	title := doc.Title
	if gname != "" {
		title += " — " + gname
	}
	var gid any
	if groupID != "" {
		gid = groupID
	}
	var id string
	if err := f.d.DB.QueryRow(ctx, `INSERT INTO report_runs(schedule_id, kind, title, group_id, period_from, period_to, pdf, size_bytes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, scheduleID, kind, title, gid, from, to, b, len(b), by).Scan(&id); err != nil {
		return "", nil, "", err
	}
	// Rétention : les 20 derniers par planification (ou parmi les rapports à la demande).
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM report_runs WHERE id IN (SELECT id FROM report_runs
		WHERE schedule_id IS NOT DISTINCT FROM $1 ORDER BY created_at DESC OFFSET $2)`, scheduleID, keep)
	return id, b, title, nil
}

func fileName(kind string, at time.Time) string {
	return fmt.Sprintf("regie-%s-%s.pdf", kind, at.Format("2006-01-02"))
}

func (f *feature) email(ctx context.Context, runID, kind, title string, pdfb []byte, to []string) error {
	n, ok := f.d.Service("notifier").(*monitoring.Notifier)
	if !ok {
		return fmt.Errorf("envoi d'e-mails indisponible")
	}
	now := time.Now()
	body := fmt.Sprintf("Bonjour,\n\nVoici le rapport « %s » généré par Régie le %s.\n\n-- \nRégie", title, now.Format("02/01/2006 à 15:04"))
	err := n.SendMail(ctx, to, "Régie : "+title, body, []monitoring.Attachment{{Name: fileName(kind, now), ContentType: "application/pdf", Data: pdfb}})
	msg := ""
	if err != nil {
		msg = err.Error()
	} else {
		_, _ = f.d.DB.Exec(ctx, `UPDATE report_runs SET emailed_to = $2 WHERE id = $1`, runID, to)
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE report_runs SET error = $2 WHERE id = $1`, runID, msg)
	return err
}

func cleanRecipients(in []string) ([]string, error) {
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		a, err := mail.ParseAddress(s)
		if err != nil {
			return nil, core.ErrBadRequest("Adresse e-mail invalide : " + s)
		}
		out = append(out, a.Address)
	}
	if len(out) > 20 {
		return nil, core.ErrBadRequest("20 destinataires au plus")
	}
	return out, nil
}

// checkGroup : un compte limité à certains groupes ne voit que les rapports de ses groupes.
func checkGroup(p *rbac.Principal, kind, groupID string) error {
	if p.Unrestricted() {
		return nil
	}
	for _, k := range Kinds {
		if k.ID == kind && !k.Grouped {
			return core.ErrForbidden("Rapport réservé aux comptes sans restriction de groupe")
		}
	}
	if groupID == "" || !p.CanGroup(groupID) {
		return core.ErrForbidden("Choisissez un groupe de votre périmètre")
	}
	return nil
}

func (f *feature) generate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind    string   `json:"kind"`
		GroupID string   `json:"group_id"`
		EmailTo []string `json:"email_to"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	if err := checkGroup(p, in.Kind, in.GroupID); err != nil {
		core.Fail(w, r, err)
		return
	}
	to, err := cleanRecipients(in.EmailTo)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(to) > 0 && !p.Can("reports.manage") {
		core.Fail(w, r, core.ErrForbidden("Permission manquante : reports.manage"))
		return
	}
	id, b, title, err := f.produce(r.Context(), nil, in.Kind, in.GroupID, "", p.Username)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "report.generate", title, "", map[string]any{"kind": in.Kind, "group_id": in.GroupID, "email_to": to})
	res := map[string]any{"id": id, "title": title, "size_bytes": len(b)}
	if len(to) > 0 {
		if err := f.email(r.Context(), id, in.Kind, title, b, to); err != nil {
			res["email_error"] = err.Error()
		} else {
			res["emailed_to"] = to
		}
	}
	core.OK(w, res)
}

type run struct {
	ID         string    `json:"id"`
	ScheduleID *string   `json:"schedule_id"`
	Schedule   string    `json:"schedule_name"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	Size       int       `json:"size_bytes"`
	EmailedTo  []string  `json:"emailed_to"`
	Error      string    `json:"error"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
}

func (f *feature) listRuns(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	var args []any
	where := "TRUE"
	if !p.Unrestricted() {
		args = append(args, core.NonNil(p.GroupIDs))
		where = "r.group_id::text = ANY($1::text[])"
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT r.id, r.schedule_id, coalesce(s.name,''), r.kind, r.title, r.size_bytes, r.emailed_to, r.error, r.created_by, r.created_at
		FROM report_runs r LEFT JOIN report_schedules s ON s.id = r.schedule_id WHERE `+where+` ORDER BY r.created_at DESC LIMIT 100`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []run{}
	for rows.Next() {
		var x run
		if err := rows.Scan(&x.ID, &x.ScheduleID, &x.Schedule, &x.Kind, &x.Title, &x.Size, &x.EmailedTo, &x.Error, &x.CreatedBy, &x.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		x.EmailedTo = core.NonNil(x.EmailedTo)
		out = append(out, x)
	}
	core.OK(w, out)
}

func (f *feature) download(w http.ResponseWriter, r *http.Request) {
	var kind string
	var gid *string
	var at time.Time
	var b []byte
	err := f.d.DB.QueryRow(r.Context(), `SELECT kind, group_id::text, created_at, pdf FROM report_runs WHERE id::text = $1`, chi.URLParam(r, "id")).Scan(&kind, &gid, &at, &b)
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Rapport introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	if !p.Unrestricted() && (gid == nil || !p.CanGroup(*gid)) {
		core.Fail(w, r, core.ErrNotFound("Rapport introuvable"))
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName(kind, at)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func (f *feature) deleteRun(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM report_runs WHERE id::text = $1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"deleted": true})
}

// ---------- Planifications ----------

const schedCols = `s.id, s.name, s.kind, s.group_id, coalesce(g.name,''), s.frequency, s.weekday, s.monthday, s.hour, s.recipients, s.enabled,
	s.next_run_at, s.last_run_at, s.last_error, s.created_by`

func scanSchedule(row pgx.Row) (Schedule, error) {
	var s Schedule
	err := row.Scan(&s.ID, &s.Name, &s.Kind, &s.GroupID, &s.GroupName, &s.Frequency, &s.Weekday, &s.Monthday, &s.Hour, &s.Recipients, &s.Enabled,
		&s.NextRunAt, &s.LastRunAt, &s.LastError, &s.CreatedBy)
	s.Recipients = core.NonNil(s.Recipients)
	return s, err
}

func (f *feature) listSchedules(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+schedCols+` FROM report_schedules s LEFT JOIN groups g ON g.id = s.group_id ORDER BY s.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	core.OK(w, out)
}

type scheduleInput struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	GroupID    string   `json:"group_id"`
	Frequency  string   `json:"frequency"`
	Weekday    int      `json:"weekday"`
	Monthday   int      `json:"monthday"`
	Hour       int      `json:"hour"`
	Recipients []string `json:"recipients"`
	Enabled    bool     `json:"enabled"`
}

func (in *scheduleInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return core.ErrBadRequest("Nom obligatoire")
	}
	if kindLabel(in.Kind) == "" {
		return core.ErrBadRequest("Type de rapport inconnu")
	}
	if in.Frequency != "daily" && in.Frequency != "weekly" && in.Frequency != "monthly" {
		return core.ErrBadRequest("Fréquence invalide")
	}
	if in.Hour < 0 || in.Hour > 23 || in.Weekday < 0 || in.Weekday > 6 || in.Monthday < 1 || in.Monthday > 31 {
		return core.ErrBadRequest("Jour ou heure invalide")
	}
	rc, err := cleanRecipients(in.Recipients)
	if err != nil {
		return err
	}
	if len(rc) == 0 {
		return core.ErrBadRequest("Au moins un destinataire")
	}
	in.Recipients = rc
	return nil
}

func (f *feature) createSchedule(w http.ResponseWriter, r *http.Request) {
	f.saveSchedule(w, r, "")
}

func (f *feature) updateSchedule(w http.ResponseWriter, r *http.Request) {
	f.saveSchedule(w, r, chi.URLParam(r, "id"))
}

func (f *feature) saveSchedule(w http.ResponseWriter, r *http.Request, id string) {
	var in scheduleInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Monthday == 0 {
		in.Monthday = 1
	}
	if err := in.validate(); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := checkGroup(rbac.From(r.Context()), in.Kind, in.GroupID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.groupName(r.Context(), in.GroupID); err != nil {
		core.Fail(w, r, err)
		return
	}
	next := NextRun(Schedule{Frequency: in.Frequency, Weekday: in.Weekday, Monthday: in.Monthday, Hour: in.Hour}, time.Now(), time.Local)
	var gid any
	if in.GroupID != "" {
		gid = in.GroupID
	}
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO report_schedules(name, kind, group_id, frequency, weekday, monthday, hour, recipients, enabled, next_run_at, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, in.Name, in.Kind, gid, in.Frequency, in.Weekday, in.Monthday, in.Hour, in.Recipients, in.Enabled, next,
			core.ActorFrom(r.Context()).Username).Scan(&id)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = f.d.DB.Exec(r.Context(), `UPDATE report_schedules SET name=$2, kind=$3, group_id=$4, frequency=$5, weekday=$6, monthday=$7, hour=$8, recipients=$9,
			enabled=$10, next_run_at=$11 WHERE id::text=$1`, id, in.Name, in.Kind, gid, in.Frequency, in.Weekday, in.Monthday, in.Hour, in.Recipients, in.Enabled, next)
		if err == nil && tag.RowsAffected() == 0 {
			err = core.ErrNotFound("Planification introuvable")
		}
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "report.schedule", in.Name, "", map[string]any{"kind": in.Kind, "frequency": in.Frequency, "recipients": in.Recipients})
	s, err := scanSchedule(f.d.DB.QueryRow(r.Context(), `SELECT `+schedCols+` FROM report_schedules s LEFT JOIN groups g ON g.id = s.group_id WHERE s.id::text = $1`, id))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, s)
}

func (f *feature) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	tag, err := f.d.DB.Exec(r.Context(), `DELETE FROM report_schedules WHERE id::text = $1`, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrNotFound("Planification introuvable"))
		return
	}
	_ = f.d.Audit.Record(r.Context(), "report.schedule.delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"deleted": true})
}

func (f *feature) runNow(w http.ResponseWriter, r *http.Request) {
	s, err := scanSchedule(f.d.DB.QueryRow(r.Context(), `SELECT `+schedCols+` FROM report_schedules s LEFT JOIN groups g ON g.id = s.group_id WHERE s.id::text = $1`, chi.URLParam(r, "id")))
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Planification introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	res, err := f.execute(r.Context(), s, core.ActorFrom(r.Context()).Username)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, res)
}

// execute génère le rapport d'une planification et l'envoie.
func (f *feature) execute(ctx context.Context, s Schedule, by string) (map[string]any, error) {
	gid := ""
	if s.GroupID != nil {
		gid = *s.GroupID
	}
	id, b, title, err := f.produce(ctx, &s.ID, s.Kind, gid, s.Frequency, by)
	msg := ""
	res := map[string]any{"id": id, "title": title}
	if err == nil {
		if e := f.email(ctx, id, s.Kind, title, b, s.Recipients); e != nil {
			msg = "Envoi impossible : " + e.Error()
			res["email_error"] = e.Error()
		} else {
			res["emailed_to"] = s.Recipients
		}
	} else {
		msg = "Génération impossible : " + err.Error()
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE report_schedules SET last_run_at = now(), last_error = $2 WHERE id = $1`, s.ID, msg)
	return res, err
}

// runDue : planifications échues (une seule instance les prend, verrou de ligne).
func (f *feature) runDue(ctx context.Context) {
	for i := 0; i < 20; i++ {
		var s Schedule
		err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
			var err error
			s, err = scanSchedule(tx.QueryRow(ctx, `SELECT `+schedCols+` FROM report_schedules s LEFT JOIN groups g ON g.id = s.group_id
				WHERE s.enabled AND s.next_run_at <= now() ORDER BY s.next_run_at LIMIT 1 FOR UPDATE OF s SKIP LOCKED`))
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE report_schedules SET next_run_at = $2 WHERE id = $1`, s.ID, NextRun(s, time.Now(), time.Local))
			return err
		})
		if err != nil {
			if !core.IsNoRows(err) {
				f.d.Log.Error("planification des rapports", "err", err)
			}
			return
		}
		if _, err := f.execute(ctx, s, "Régie (planification)"); err != nil {
			f.d.Log.Warn("rapport planifié", "nom", s.Name, "err", err)
		}
	}
}
