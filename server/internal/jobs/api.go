package jobs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// JobView : job pour l'API.
type JobView struct {
	ID          string          `json:"id"`
	Module      string          `json:"module"`
	Action      string          `json:"action"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	Source      string          `json:"source"`
	CreatedBy   string          `json:"created_by"`
	CreatedAt   time.Time       `json:"created_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	TargetSpec  json.RawMessage `json:"target_spec"`
	Total       int             `json:"total"`
	Succeeded   int             `json:"succeeded"`
	Failed      int             `json:"failed"`
	Pending     int             `json:"pending"`
	Payload     json.RawMessage `json:"payload,omitempty"`
}

// TargetView : cible d'un job.
type TargetView struct {
	ID         string          `json:"id"`
	MachineID  string          `json:"machine_id"`
	Hostname   string          `json:"hostname"`
	Online     bool            `json:"online"`
	Status     string          `json:"status"`
	ExitCode   *int            `json:"exit_code"`
	Output     string          `json:"output"`
	Error      string          `json:"error"`
	Data       json.RawMessage `json:"data,omitempty"`
	SentAt     *time.Time      `json:"sent_at"`
	FinishedAt *time.Time      `json:"finished_at"`
}

// Routes : API REST des jobs.
func (s *Service) Routes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("jobs.read"))
		r.Get("/api/jobs", s.list)
		r.Get("/api/jobs/{id}", s.get)
		r.Get("/api/jobs/{id}/events", s.events)
	})
	r.With(rbac.Require("jobs.run")).Post("/api/jobs/{id}/cancel", s.cancel)
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	pg := core.ParsePage(r)
	q := r.URL.Query()
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	where := fmt.Sprintf("EXISTS (SELECT 1 FROM job_targets t JOIN machines m ON m.id=t.machine_id WHERE t.job_id=j.id AND %s)", scope)
	if v := q.Get("module"); v != "" {
		args = append(args, v)
		where += " AND j.module = $" + strconv.Itoa(len(args))
	}
	if v := q.Get("status"); v != "" {
		args = append(args, v)
		where += " AND j.status = $" + strconv.Itoa(len(args))
	}
	if v := q.Get("machine_id"); v != "" {
		args = append(args, v)
		where += " AND EXISTS (SELECT 1 FROM job_targets t2 WHERE t2.job_id=j.id AND t2.machine_id::text = $" + strconv.Itoa(len(args)) + ")"
	}
	if v := q.Get("q"); v != "" {
		args = append(args, core.LikePattern(v))
		where += " AND (j.description ILIKE $" + strconv.Itoa(len(args)) + " OR j.module ILIKE $" + strconv.Itoa(len(args)) + ")"
	}
	var total int
	if err := s.db.QueryRow(r.Context(), "SELECT count(*) FROM jobs j WHERE "+where, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	args = append(args, pg.PerPage, pg.Offset())
	rows, err := s.db.Query(r.Context(), `SELECT j.id::text, j.module, j.action, j.description, j.status, j.source, j.created_by_name, j.created_at, j.finished_at, j.target_spec,
		(SELECT count(*) FROM job_targets WHERE job_id=j.id),
		(SELECT count(*) FROM job_targets WHERE job_id=j.id AND status='success'),
		(SELECT count(*) FROM job_targets WHERE job_id=j.id AND status IN ('failed','timeout','cancelled')),
		(SELECT count(*) FROM job_targets WHERE job_id=j.id AND status IN ('pending','sent','running'))
		FROM jobs j WHERE `+where+` ORDER BY j.created_at DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	var out []JobView
	for rows.Next() {
		var j JobView
		if err := rows.Scan(&j.ID, &j.Module, &j.Action, &j.Description, &j.Status, &j.Source, &j.CreatedBy, &j.CreatedAt, &j.FinishedAt, &j.TargetSpec,
			&j.Total, &j.Succeeded, &j.Failed, &j.Pending); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, j)
	}
	core.OK(w, core.NewPaged(out, total, pg))
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	var j JobView
	err := s.db.QueryRow(r.Context(), `SELECT j.id::text, j.module, j.action, j.description, j.status, j.source, j.created_by_name, j.created_at, j.finished_at, j.target_spec, j.payload
		FROM jobs j WHERE j.id::text=$1`, id).Scan(&j.ID, &j.Module, &j.Action, &j.Description, &j.Status, &j.Source, &j.CreatedBy, &j.CreatedAt, &j.FinishedAt, &j.TargetSpec, &j.Payload)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	args := []any{id}
	scope := p.Scope("m.group_id", &args)
	rows, err := s.db.Query(r.Context(), `SELECT t.id::text, t.machine_id::text, m.hostname, m.online, t.status, t.exit_code, t.output, t.error, t.data, t.sent_at, t.finished_at
		FROM job_targets t JOIN machines m ON m.id=t.machine_id WHERE t.job_id::text=$1 AND `+scope+` ORDER BY m.hostname`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	targets := []TargetView{}
	for rows.Next() {
		var t TargetView
		if err := rows.Scan(&t.ID, &t.MachineID, &t.Hostname, &t.Online, &t.Status, &t.ExitCode, &t.Output, &t.Error, &t.Data, &t.SentAt, &t.FinishedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		targets = append(targets, t)
		j.Total++
		switch t.Status {
		case "success":
			j.Succeeded++
		case "failed", "timeout", "cancelled":
			j.Failed++
		default:
			j.Pending++
		}
	}
	if len(targets) == 0 {
		core.Fail(w, r, core.ErrNotFound("Job introuvable"))
		return
	}
	// Les payloads peuvent contenir des scripts : visibles par qui voit le job,
	// jamais les secrets (stockés à part, chiffrés).
	core.OK(w, map[string]any{"job": j, "targets": targets})
}

func (s *Service) cancel(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	if !p.Unrestricted() {
		var outside int
		if err := s.db.QueryRow(r.Context(), `SELECT count(*) FROM job_targets t JOIN machines m ON m.id=t.machine_id
			WHERE t.job_id::text=$1 AND (m.group_id IS NULL OR NOT (m.group_id::text = ANY($2::text[])))`, id, core.NonNil(p.GroupIDs)).Scan(&outside); err != nil {
			core.Fail(w, r, err)
			return
		}
		if outside > 0 {
			core.Fail(w, r, core.ErrForbidden("Ce job vise des machines hors de votre périmètre"))
			return
		}
	}
	n, err := s.Cancel(r.Context(), id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"cancelled": n})
}

// events : flux Server-Sent Events du job.
func (s *Service) events(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	args := []any{id}
	scope := p.Scope("m.group_id", &args)
	var visible bool
	if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM job_targets t JOIN machines m ON m.id=t.machine_id WHERE t.job_id::text=$1 AND `+scope+`)`, args...).Scan(&visible); err != nil || !visible {
		core.Fail(w, r, core.ErrNotFound("Job introuvable"))
		return
	}
	allowed := map[string]bool{}
	if !p.Unrestricted() {
		args2 := []any{id}
		scope2 := p.Scope("m.group_id", &args2)
		rows, err := s.db.Query(r.Context(), `SELECT t.machine_id::text FROM job_targets t JOIN machines m ON m.id=t.machine_id WHERE t.job_id::text=$1 AND `+scope2, args2...)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		for rows.Next() {
			var m string
			if rows.Scan(&m) == nil {
				allowed[m] = true
			}
		}
		rows.Close()
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		core.Fail(w, r, core.ErrBadRequest("streaming non pris en charge"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, unsub := s.Subscribe(id)
	defer unsub()
	_, _ = fmt.Fprint(w, ": ok\n\n")
	fl.Flush()
	keep := time.NewTicker(20 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keep.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case ev := <-ch:
			if ev.MachineID != "" && !p.Unrestricted() && !allowed[ev.MachineID] {
				continue
			}
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
	}
}
