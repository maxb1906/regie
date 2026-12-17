// Package vuln : CVE des machines Linux d'après la base OSV (1.4.1).
//
// Le serveur tire de l'inventaire les paquets source (dpkg, rpm) de chaque
// machine, interroge osv.dev une fois par jour et par version de paquet, garde
// les fiches en cache, puis expose les CVE par machine et pour le parc.
// Seuls des noms et versions de paquets sortent vers OSV : ni nom de machine,
// ni adresse. L'analyse se désactive dans la page CVE (administrateur).
package vuln

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "vuln", Order: 7, Register: register, Start: start})
}

type feature struct{ d *deps.Deps }

var trigger = make(chan struct{}, 1)

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.read"))
		r.Get("/api/vulns", f.list)
		r.Get("/api/vulns/status", f.getStatus)
		r.Get("/api/vulns/{cve}/machines", f.cveMachines)
		r.Get("/api/machines/{id}/vulns", f.machineVulns)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.approve"))
		r.Post("/api/vulns/scan", f.scanNow)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/vulns/settings", f.saveSettings)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "vuln.osv", 2*time.Minute, 10*time.Minute, f.run)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-trigger:
				rctx, cancel := context.WithTimeout(ctx, runBudget+2*time.Minute)
				f.run(rctx)
				cancel()
			}
		}
	}()
}

func (f *feature) getStatus(w http.ResponseWriter, r *http.Request) {
	var pkgs, pending int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*), count(*) FILTER (WHERE c.checked_at IS NULL)
		FROM (SELECT DISTINCT ecosystem, name, version FROM vuln_machine_pkgs) p
		LEFT JOIN vuln_pkg_checks c ON c.ecosystem=p.ecosystem AND c.name=p.name AND c.version=p.version`).Scan(&pkgs, &pending)
	core.OK(w, map[string]any{"settings": f.settings(r.Context()), "status": f.status(r.Context()), "packages": pkgs, "pending": pending, "running": running.Load()})
}

func (f *feature) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.putSetting(r.Context(), "vuln.settings", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.settings", "OSV", "", in)
	if in.Enabled {
		f.kick()
	}
	core.OK(w, in)
}

func (f *feature) kick() {
	select {
	case trigger <- struct{}{}:
	default:
	}
}

func (f *feature) scanNow(w http.ResponseWriter, r *http.Request) {
	if !f.settings(r.Context()).Enabled {
		core.Fail(w, r, core.ErrConflict("L’analyse des CVE est désactivée"))
		return
	}
	f.kick()
	core.OK(w, map[string]any{"started": true})
}

type cveRow struct {
	CVE      string   `json:"cve"`
	Summary  string   `json:"summary"`
	Score    *float32 `json:"score"`
	Severity string   `json:"severity"`
	Machines int      `json:"machines"`
	Packages []string `json:"packages"`
	Fixable  bool     `json:"fixable"`
}

var severities = map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "none": true}

// list : CVE du parc (périmètre de l'utilisateur), les plus graves d'abord.
func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	q := r.URL.Query()
	args := []any{}
	where := "NOT m.revoked AND " + p.Scope("m.group_id", &args)
	add := func(cond string, v any) {
		args = append(args, v)
		where += " AND " + strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args)))
	}
	if v := q.Get("group_id"); v != "" {
		add("m.group_id::text = $?", v)
	}
	if q.Get("fixable") == "true" {
		where += " AND mt.fixed <> ''"
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		add("(mt.cve ILIKE $? OR p.name ILIKE $? OR coalesce(c.summary,'') ILIKE $?)", core.LikePattern(v))
	}
	if v := q.Get("severity"); severities[v] {
		if v == "none" {
			v = ""
		}
		add("coalesce(c.severity,'') = $?", v)
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT mt.cve, coalesce(c.summary,''), c.score, coalesce(c.severity,''),
			count(DISTINCT p.machine_id), array_agg(DISTINCT p.name ORDER BY p.name), bool_or(mt.fixed <> '')
		FROM vuln_machine_pkgs p
		JOIN vuln_matches mt ON mt.ecosystem=p.ecosystem AND mt.name=p.name AND mt.version=p.version
		JOIN machines m ON m.id=p.machine_id
		LEFT JOIN vuln_cves c ON c.cve=mt.cve
		WHERE `+where+`
		GROUP BY mt.cve, c.summary, c.score, c.severity
		ORDER BY c.score DESC NULLS LAST, count(DISTINCT p.machine_id) DESC, mt.cve DESC
		LIMIT 2001`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []cveRow{}
	for rows.Next() {
		var c cveRow
		if err := rows.Scan(&c.CVE, &c.Summary, &c.Score, &c.Severity, &c.Machines, &c.Packages, &c.Fixable); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	truncated := len(out) > 2000
	if truncated {
		out = out[:2000]
	}
	core.OK(w, map[string]any{"items": out, "truncated": truncated})
}

// cveMachines : machines exposées à une CVE.
func (f *feature) cveMachines(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{chi.URLParam(r, "cve")}
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT m.id::text, m.hostname, g.name, m.online, p.name, p.version, mt.fixed
		FROM vuln_matches mt
		JOIN vuln_machine_pkgs p ON mt.ecosystem=p.ecosystem AND mt.name=p.name AND mt.version=p.version
		JOIN machines m ON m.id=p.machine_id LEFT JOIN groups g ON g.id=m.group_id
		WHERE mt.cve=$1 AND NOT m.revoked AND `+scope+`
		ORDER BY lower(m.hostname), p.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type row struct {
		ID       string  `json:"id"`
		Hostname string  `json:"hostname"`
		Group    *string `json:"group_name"`
		Online   bool    `json:"online"`
		Package  string  `json:"package"`
		Version  string  `json:"version"`
		Fixed    string  `json:"fixed"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Hostname, &x.Group, &x.Online, &x.Package, &x.Version, &x.Fixed); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, x)
	}
	core.OK(w, out)
}

// machineVulns : CVE d'une machine.
func (f *feature) machineVulns(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	if err := rbac.CheckMachine(r.Context(), f.d.DB, p, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	var osFamily string
	_ = f.d.DB.QueryRow(ctx, `SELECT os FROM machines WHERE id::text=$1`, id).Scan(&osFamily)
	var eco *string
	var pkgs, pending int
	var checkedAt *time.Time
	if err := f.d.DB.QueryRow(ctx, `SELECT min(p.ecosystem), count(*), count(*) FILTER (WHERE c.checked_at IS NULL), max(c.checked_at)
		FROM vuln_machine_pkgs p LEFT JOIN vuln_pkg_checks c ON c.ecosystem=p.ecosystem AND c.name=p.name AND c.version=p.version
		WHERE p.machine_id::text=$1`, id).Scan(&eco, &pkgs, &pending, &checkedAt); err != nil {
		core.Fail(w, r, err)
		return
	}
	type item struct {
		CVE      string   `json:"cve"`
		Summary  string   `json:"summary"`
		Score    *float32 `json:"score"`
		Severity string   `json:"severity"`
		Package  string   `json:"package"`
		Version  string   `json:"version"`
		Fixed    string   `json:"fixed"`
	}
	items := []item{}
	rows, err := f.d.DB.Query(ctx, `SELECT mt.cve, coalesce(c.summary,''), c.score, coalesce(c.severity,''), p.name, p.version, mt.fixed
		FROM vuln_machine_pkgs p
		JOIN vuln_matches mt ON mt.ecosystem=p.ecosystem AND mt.name=p.name AND mt.version=p.version
		LEFT JOIN vuln_cves c ON c.cve=mt.cve
		WHERE p.machine_id::text=$1
		ORDER BY c.score DESC NULLS LAST, mt.cve DESC, p.name`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.CVE, &x.Summary, &x.Score, &x.Severity, &x.Package, &x.Version, &x.Fixed); err != nil {
			core.Fail(w, r, err)
			return
		}
		items = append(items, x)
	}
	reason := ""
	switch {
	case pkgs > 0:
	case osFamily == "windows" || osFamily == "darwin":
		reason = "La base OSV ne couvre pas les logiciels de ce système. Les correctifs de sécurité restent dans la partie Logiciels."
	default:
		reason = "Distribution non prise en charge (Debian, Ubuntu, Rocky Linux et AlmaLinux le sont), ou inventaire pas encore reçu."
	}
	core.OK(w, map[string]any{
		"supported": pkgs > 0, "reason": reason, "ecosystem": eco, "packages": pkgs, "pending": pending,
		"checked_at": checkedAt, "enabled": f.settings(ctx).Enabled, "items": items,
	})
}
