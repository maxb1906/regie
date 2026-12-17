// Package scripts (lot L7) : bibliothèque de scripts paramétrables, exécution
// sur cibles avec sortie en direct, commandes ponctuelles et planification
// côté serveur (cron ou exécution unique).
package scripts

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
	"github.com/robfig/cron/v3"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "scripts", Order: 20, Register: register, Start: start})
}

type feature struct{ d *deps.Deps }

// Param : définition d'un paramètre de script.
type Param struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // string | int | bool | choice | password
	Required bool     `json:"required"`
	Default  string   `json:"default"`
	Options  []string `json:"options,omitempty"`
}

// Script : élément de la bibliothèque.
type Script struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Language       string    `json:"language"`
	Content        string    `json:"content"`
	Params         []Param   `json:"params"`
	Context        string    `json:"context"`
	TimeoutSeconds int       `json:"timeout_seconds"`
	OSFilter       []string  `json:"os_filter"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

var languages = []string{"powershell", "bash", "zsh", "sh", "cmd"}
var paramName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,40}$`)

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Provide("scripts", f)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("scripts.read"))
		r.Get("/api/scripts", f.list)
		r.Get("/api/scripts/{id}", f.get)
		r.Get("/api/schedules", f.listSchedules)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("scripts.write"))
		r.Post("/api/scripts", f.save)
		r.Put("/api/scripts/{id}", f.save)
		r.Delete("/api/scripts/{id}", f.delete)
		r.Post("/api/scripts/adhoc", f.adhoc)
		r.Post("/api/schedules", f.saveSchedule)
		r.Put("/api/schedules/{id}", f.saveSchedule)
		r.Delete("/api/schedules/{id}", f.deleteSchedule)
	})
	r.With(rbac.Require("scripts.run")).Post("/api/scripts/{id}/run", f.run)
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "scripts.schedules", 15*time.Second, 30*time.Second, f.runDueSchedules)
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, name, description, language, content, params, context, timeout_seconds, os_filter, created_by, created_at, updated_at
		FROM scripts ORDER BY lower(name)`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Script{}
	for rows.Next() {
		var s Script
		var params []byte
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.Language, &s.Content, &params, &s.Context, &s.TimeoutSeconds, &s.OSFilter, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		_ = json.Unmarshal(params, &s.Params)
		s.Params = core.NonNil(s.Params)
		out = append(out, s)
	}
	core.OK(w, out)
}

func (f *feature) load(ctx context.Context, id string) (*Script, error) {
	var s Script
	var params []byte
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, description, language, content, params, context, timeout_seconds, os_filter, created_by, created_at, updated_at
		FROM scripts WHERE id::text=$1`, id).Scan(&s.ID, &s.Name, &s.Description, &s.Language, &s.Content, &params, &s.Context, &s.TimeoutSeconds, &s.OSFilter, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(params, &s.Params)
	s.Params = core.NonNil(s.Params)
	return &s, nil
}

func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	s, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, s)
}

func validateScript(s *Script) error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || strings.TrimSpace(s.Content) == "" {
		return core.ErrBadRequest("Nom et contenu obligatoires")
	}
	if !slices.Contains(languages, s.Language) {
		return core.ErrBadRequest("Langage non pris en charge")
	}
	if s.Context == "" {
		s.Context = "system"
	}
	if s.Context != "system" && s.Context != "user" {
		return core.ErrBadRequest("Contexte invalide (system ou user)")
	}
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 600
	}
	if s.TimeoutSeconds > 24*3600 {
		return core.ErrBadRequest("Délai maximal : 24 h")
	}
	seen := map[string]bool{}
	for _, p := range s.Params {
		if !paramName.MatchString(p.Name) {
			return core.ErrBadRequest(fmt.Sprintf("Nom de paramètre invalide : %q (lettres, chiffres, _)", p.Name))
		}
		if seen[strings.ToUpper(p.Name)] {
			return core.ErrBadRequest("Paramètre en double : " + p.Name)
		}
		seen[strings.ToUpper(p.Name)] = true
		switch p.Type {
		case "string", "int", "bool", "password":
		case "choice":
			if len(p.Options) == 0 {
				return core.ErrBadRequest("Le paramètre " + p.Name + " doit proposer des choix")
			}
		default:
			return core.ErrBadRequest("Type de paramètre invalide : " + p.Type)
		}
	}
	s.Params = core.NonNil(s.Params)
	s.OSFilter = core.NonNil(s.OSFilter)
	return nil
}

func (f *feature) save(w http.ResponseWriter, r *http.Request) {
	var s Script
	if err := core.Decode(r, &s); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := validateScript(&s); err != nil {
		core.Fail(w, r, err)
		return
	}
	params, _ := json.Marshal(s.Params)
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO scripts(name, description, language, content, params, context, timeout_seconds, os_filter, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`,
			s.Name, s.Description, s.Language, s.Content, params, s.Context, s.TimeoutSeconds, s.OSFilter, p.Username).Scan(&id)
	} else {
		var tag interface{ RowsAffected() int64 }
		tag, err = f.d.DB.Exec(r.Context(), `UPDATE scripts SET name=$2, description=$3, language=$4, content=$5, params=$6, context=$7, timeout_seconds=$8, os_filter=$9, updated_at=now()
			WHERE id=$1`, id, s.Name, s.Description, s.Language, s.Content, params, s.Context, s.TimeoutSeconds, s.OSFilter)
		if err == nil && tag.RowsAffected() == 0 {
			err = core.ErrNotFound("Script introuvable")
		}
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "script.save", s.Name, "", map[string]any{"id": id, "language": s.Language, "sha256": core.SHA256Hex(s.Content)}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) delete(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM scripts WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "script.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// resolveParams valide les valeurs saisies ; les mots de passe sont séparés.
func resolveParams(defs []Param, in map[string]string) (plain, secret map[string]string, err error) {
	plain, secret = map[string]string{}, map[string]string{}
	for _, d := range defs {
		v, ok := in[d.Name]
		if !ok || v == "" {
			v = d.Default
		}
		if v == "" && d.Required {
			return nil, nil, core.ErrBadRequest("Paramètre obligatoire manquant : " + labelOf(d))
		}
		switch d.Type {
		case "int":
			if v != "" {
				if _, err := strconv.ParseInt(v, 10, 64); err != nil {
					return nil, nil, core.ErrBadRequest(labelOf(d) + " doit être un nombre entier")
				}
			}
		case "bool":
			if v != "" && v != "true" && v != "false" {
				return nil, nil, core.ErrBadRequest(labelOf(d) + " doit valoir true ou false")
			}
		case "choice":
			if v != "" && !slices.Contains(d.Options, v) {
				return nil, nil, core.ErrBadRequest(labelOf(d) + " : valeur non proposée")
			}
		}
		if d.Type == "password" {
			secret[d.Name] = v
		} else {
			plain[d.Name] = v
		}
	}
	for k := range in {
		if !slices.ContainsFunc(defs, func(d Param) bool { return d.Name == k }) {
			return nil, nil, core.ErrBadRequest("Paramètre inconnu : " + k)
		}
	}
	return plain, secret, nil
}

func labelOf(p Param) string {
	if p.Label != "" {
		return p.Label
	}
	return p.Name
}

type runInput struct {
	Targets core.Targets      `json:"targets"`
	Params  map[string]string `json:"params"`
	Context string            `json:"context"`
}

// Dispatch lance un script de la bibliothèque (utilisé aussi par les planifications).
func (f *feature) Dispatch(ctx context.Context, s *Script, in runInput, source string) (string, error) {
	plain, secret, err := resolveParams(s.Params, in.Params)
	if err != nil {
		return "", err
	}
	execCtx := s.Context
	if in.Context != "" {
		execCtx = in.Context
	}
	spec := jobs.Spec{
		Module: proto.ModuleExec, Action: proto.ActionRun,
		Description:    "Script : " + s.Name,
		Payload:        proto.ExecRequest{Language: s.Language, Script: s.Content, Params: plain, Context: execCtx},
		Targets:        in.Targets,
		TimeoutSeconds: s.TimeoutSeconds,
		Source:         source,
	}
	if len(secret) > 0 {
		spec.Secret = func(string) (map[string]any, error) { return map[string]any{"secret_params": secret}, nil }
	}
	return f.d.Jobs.Dispatch(ctx, spec)
}

func (f *feature) run(w http.ResponseWriter, r *http.Request) {
	s, err := f.load(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var in runInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.Dispatch(r.Context(), s, in, "script:"+s.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// adhoc : commande ponctuelle hors bibliothèque.
func (f *feature) adhoc(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Language       string       `json:"language"`
		Content        string       `json:"content"`
		Context        string       `json:"context"`
		TimeoutSeconds int          `json:"timeout_seconds"`
		Targets        core.Targets `json:"targets"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := Script{Name: "Commande ponctuelle", Language: in.Language, Content: in.Content, Context: in.Context, TimeoutSeconds: in.TimeoutSeconds}
	if err := validateScript(&s); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.Dispatch(r.Context(), &s, runInput{Targets: in.Targets}, "adhoc")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// ---------- Planifications ----------

// Schedule : exécution planifiée d'un script.
type Schedule struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	ScriptID   string            `json:"script_id"`
	ScriptName string            `json:"script_name"`
	Params     map[string]string `json:"params"`
	Targets    core.Targets      `json:"targets"`
	Kind       string            `json:"kind"`
	Cron       string            `json:"cron"`
	RunAt      *time.Time        `json:"run_at"`
	Enabled    bool              `json:"enabled"`
	LastRun    *time.Time        `json:"last_run"`
	LastJobID  *string           `json:"last_job_id"`
	NextRun    *time.Time        `json:"next_run"`
	CreatedBy  string            `json:"created_by"`
	CreatedAt  time.Time         `json:"created_at"`
}

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// NextRun calcule la prochaine exécution.
func (s *Schedule) computeNext() {
	switch s.Kind {
	case "once":
		if s.LastRun == nil {
			s.NextRun = s.RunAt
		}
	case "cron":
		sched, err := cronParser.Parse(s.Cron)
		if err != nil {
			return
		}
		from := s.CreatedAt
		if s.LastRun != nil {
			from = *s.LastRun
		}
		n := sched.Next(from)
		s.NextRun = &n
	}
}

func (f *feature) loadSchedules(ctx context.Context, where string, args ...any) ([]Schedule, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT sc.id::text, sc.name, sc.script_id::text, s.name, sc.params, sc.targets, sc.kind, sc.cron, sc.run_at, sc.enabled,
		sc.last_run, sc.last_job_id::text, sc.created_by, sc.created_at FROM schedules sc JOIN scripts s ON s.id=sc.script_id `+where+` ORDER BY sc.name`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		var s Schedule
		var params, targets []byte
		if err := rows.Scan(&s.ID, &s.Name, &s.ScriptID, &s.ScriptName, &params, &targets, &s.Kind, &s.Cron, &s.RunAt, &s.Enabled, &s.LastRun, &s.LastJobID, &s.CreatedBy, &s.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(params, &s.Params)
		_ = json.Unmarshal(targets, &s.Targets)
		if s.Enabled {
			s.computeNext()
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (f *feature) listSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := f.loadSchedules(r.Context(), "")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (f *feature) saveSchedule(w http.ResponseWriter, r *http.Request) {
	var in Schedule
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || in.ScriptID == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom et script obligatoires"))
		return
	}
	switch in.Kind {
	case "cron":
		if _, err := cronParser.Parse(in.Cron); err != nil {
			core.Fail(w, r, core.ErrBadRequest("Expression cron invalide : "+err.Error()))
			return
		}
	case "once":
		if in.RunAt == nil {
			core.Fail(w, r, core.ErrBadRequest("Date d'exécution obligatoire"))
			return
		}
	default:
		core.Fail(w, r, core.ErrBadRequest("Type de planification invalide (cron ou once)"))
		return
	}
	if in.Targets.Empty() {
		core.Fail(w, r, core.ErrBadRequest("Aucune cible"))
		return
	}
	p := rbac.From(r.Context())
	if err := rbac.CheckTargets(r.Context(), f.d.DB, p, in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	s, err := f.load(r.Context(), in.ScriptID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, secret, err := resolveParams(s.Params, in.Params); err != nil {
		core.Fail(w, r, err)
		return
	} else if len(secret) > 0 {
		core.Fail(w, r, core.ErrBadRequest("Les scripts avec paramètre mot de passe ne peuvent pas être planifiés"))
		return
	}
	params, _ := json.Marshal(core.NonNilMap(in.Params))
	targets, _ := json.Marshal(in.Targets)
	id := chi.URLParam(r, "id")
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO schedules(name, script_id, params, targets, kind, cron, run_at, enabled, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`, in.Name, in.ScriptID, params, targets, in.Kind, in.Cron, in.RunAt, in.Enabled, p.Username).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE schedules SET name=$2, script_id=$3, params=$4, targets=$5, kind=$6, cron=$7, run_at=$8, enabled=$9,
			last_run = CASE WHEN kind <> $6 OR run_at IS DISTINCT FROM $8 THEN NULL ELSE last_run END WHERE id=$1`,
			id, in.Name, in.ScriptID, params, targets, in.Kind, in.Cron, in.RunAt, in.Enabled)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "schedule.save", in.Name, "", map[string]any{"id": id, "script": s.Name, "kind": in.Kind, "cron": in.Cron, "targets": in.Targets}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM schedules WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "schedule.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// runDueSchedules exécute les planifications arrivées à échéance.
func (f *feature) runDueSchedules(ctx context.Context) {
	list, err := f.loadSchedules(ctx, "WHERE sc.enabled")
	if err != nil {
		f.d.Log.Error("lecture des planifications", "err", err)
		return
	}
	now := time.Now()
	for _, sc := range list {
		if sc.NextRun == nil || sc.NextRun.After(now) {
			continue
		}
		// Réservation atomique (plusieurs passages / instances).
		tag, err := f.d.DB.Exec(ctx, `UPDATE schedules SET last_run=$2 WHERE id=$1 AND last_run IS NOT DISTINCT FROM $3`, sc.ID, now, sc.LastRun)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		s, err := f.load(ctx, sc.ScriptID)
		if err != nil {
			continue
		}
		actx := core.WithActor(ctx, core.Actor{Username: "planificateur (" + sc.CreatedBy + ")"})
		jobID, err := f.Dispatch(actx, s, runInput{Targets: sc.Targets, Params: sc.Params}, "schedule:"+sc.ID)
		if err != nil {
			f.d.Log.Warn("planification non exécutée", "planification", sc.Name, "err", err)
			continue
		}
		_, _ = f.d.DB.Exec(ctx, `UPDATE schedules SET last_job_id=$2, enabled = CASE WHEN kind='once' THEN false ELSE enabled END WHERE id=$1`, sc.ID, jobID)
	}
}

// RunLibraryScript lance un script de la bibliothèque sur une machine, avec ses
// paramètres par défaut (remédiation automatique, 1.5). Renvoie le job et le nom du script.
func (f *feature) RunLibraryScript(ctx context.Context, scriptID, machineID, source string) (string, string, error) {
	s, err := f.load(ctx, scriptID)
	if err != nil {
		return "", "", err
	}
	jobID, err := f.Dispatch(ctx, s, runInput{Targets: core.Targets{MachineIDs: []string{machineID}}}, source)
	return jobID, s.Name, err
}
