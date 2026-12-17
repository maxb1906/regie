// Package vuln : CVE des machines.
//
// 1.4.1 : paquets Linux d'après la base OSV (osv.dev), interrogée une fois par
// jour et par version de paquet. 1.5 : KB Windows manquants d'après MSRC,
// logiciels tiers d'après NVD (correspondances « probables »), priorisation
// KEV / EPSS, vue par correctif avec déploiement, exceptions à échéance.
// Ne sortent vers l'extérieur que des noms et versions de paquets (OSV) et des
// noms de produits (NVD, désactivé par défaut) ; MSRC, KEV et EPSS sont
// téléchargés en entier. Chaque source se désactive dans la page CVE.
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
	d.Provide("vuln", f)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.read"))
		r.Get("/api/vulns", f.list)
		r.Get("/api/vulns/status", f.getStatus)
		r.Get("/api/vulns/fixes", f.listFixes)
		r.Get("/api/vulns/exceptions", f.listExceptions)
		r.Get("/api/vulns/{cve}/machines", f.cveMachines)
		r.Get("/api/machines/{id}/vulns", f.machineVulns)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("patch.approve"))
		r.Post("/api/vulns/scan", f.scanNow)
		r.Post("/api/vulns/fixes/deploy", f.deployFixes)
		r.Post("/api/vulns/exceptions", f.createException)
		r.Delete("/api/vulns/exceptions/{id}", f.deleteException)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/vulns/settings", f.saveSettings)
		r.Get("/api/vulns/cpe-rules", f.getRules)
		r.Put("/api/vulns/cpe-rules", f.putRules)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d}
	d.Every(ctx, "vuln.osv", 2*time.Minute, 10*time.Minute, f.run)
	d.Every(ctx, "vuln.feeds", 3*time.Minute, time.Hour, f.runFeeds)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-trigger:
				rctx, cancel := context.WithTimeout(ctx, runBudget+2*time.Minute)
				f.run(rctx)
				cancel()
				go f.runFeeds(ctx)
			}
		}
	}()
}

func publicSettings(s Settings) map[string]any {
	return map[string]any{"enabled": s.Enabled, "windows": s.Windows, "third_party": s.ThirdParty, "priority": s.Priority, "nvd_key_set": len(s.NVDKeyEnc) > 0}
}

func (f *feature) getStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var pkgs, pending, kbs, products, kev, epss int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.checked_at IS NULL)
		FROM (SELECT DISTINCT ecosystem, name, version FROM vuln_machine_pkgs) p
		LEFT JOIN vuln_pkg_checks c ON c.ecosystem=p.ecosystem AND c.name=p.name AND c.version=p.version`).Scan(&pkgs, &pending)
	_ = f.d.DB.QueryRow(ctx, `SELECT (SELECT count(DISTINCT kb) FROM vuln_kb_cves), (SELECT count(*) FROM vuln_nvd_products WHERE synced_at IS NOT NULL),
		(SELECT count(*) FROM vuln_kev), (SELECT count(*) FROM vuln_epss)`).Scan(&kbs, &products, &kev, &epss)
	core.OK(w, map[string]any{
		"settings": publicSettings(f.settings(ctx)), "status": f.status(ctx), "feeds": f.feedStatus(ctx),
		"packages": pkgs, "pending": pending, "running": running.Load(), "kbs": kbs, "products": products, "kev": kev, "epss": epss,
	})
}

func (f *feature) saveSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled    *bool   `json:"enabled"`
		Windows    *bool   `json:"windows"`
		ThirdParty *bool   `json:"third_party"`
		Priority   *bool   `json:"priority"`
		NVDKey     *string `json:"nvd_key"` // "" efface la clé
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s := f.settings(r.Context())
	set := func(dst *bool, v *bool) {
		if v != nil {
			*dst = *v
		}
	}
	set(&s.Enabled, in.Enabled)
	set(&s.Windows, in.Windows)
	set(&s.ThirdParty, in.ThirdParty)
	set(&s.Priority, in.Priority)
	if in.NVDKey != nil {
		s.NVDKeyEnc = nil
		if k := strings.TrimSpace(*in.NVDKey); k != "" {
			enc, err := f.d.Secrets.Seal([]byte(k))
			if err != nil {
				core.Fail(w, r, err)
				return
			}
			s.NVDKeyEnc = enc
		}
	}
	if err := f.putSetting(r.Context(), "vuln.settings", s); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.settings", "CVE", "", publicSettings(s))
	if s.Enabled {
		f.kick()
	}
	core.OK(w, publicSettings(s))
}

func (f *feature) getRules(w http.ResponseWriter, r *http.Request) {
	var custom bool
	_ = f.d.DB.QueryRow(r.Context(), `SELECT true FROM settings WHERE key='vuln.cpe_rules'`).Scan(&custom)
	core.OK(w, map[string]any{"rules": f.cpeRules(r.Context()), "custom": custom})
}

func (f *feature) putRules(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Rules []CPERule `json:"rules"`
		Reset bool      `json:"reset"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Reset {
		if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM settings WHERE key='vuln.cpe_rules'`); err != nil {
			core.Fail(w, r, err)
			return
		}
	} else {
		if len(in.Rules) > 500 {
			core.Fail(w, r, core.ErrBadRequest("500 règles au plus"))
			return
		}
		for i, x := range in.Rules {
			in.Rules[i].Pattern = strings.TrimSpace(x.Pattern)
			in.Rules[i].CPE = strings.ToLower(strings.TrimSpace(x.CPE))
			in.Rules[i].WingetID = strings.TrimSpace(x.WingetID)
			if in.Rules[i].Pattern == "" || !cpeName.MatchString(in.Rules[i].CPE) {
				core.Fail(w, r, core.ErrBadRequest("Règle "+strconv.Itoa(i+1)+" : motif et produit « éditeur:produit » obligatoires"))
				return
			}
		}
		if err := f.putSetting(r.Context(), "vuln.cpe_rules", core.NonNil(in.Rules)); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.cpe_rules", "NVD", "", map[string]any{"rules": len(in.Rules), "reset": in.Reset})
	go func() { _ = f.refreshThirdParty(context.WithoutCancel(r.Context())) }()
	core.OK(w, map[string]any{"rules": f.cpeRules(r.Context())})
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
	KEV      bool     `json:"kev"`
	EPSS     *float32 `json:"epss"`
	Machines int      `json:"machines"`
	Packages []string `json:"packages"`
	Sources  []string `json:"sources"`
	Fixes    []string `json:"fixes"`
	Fixable  bool     `json:"fixable"`
	Probable bool     `json:"probable"`
}

var severities = map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "none": true}

// list : CVE du parc (périmètre de l'utilisateur), les plus urgentes d'abord.
func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	q := r.URL.Query()
	args := []any{}
	where := "NOT m.revoked AND " + exceptionSQL + " AND " + p.Scope("m.group_id", &args)
	add := func(cond string, v any) {
		args = append(args, v)
		where += " AND " + strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args)))
	}
	if v := q.Get("group_id"); v != "" {
		add("m.group_id::text = $?", v)
	}
	if q.Get("fixable") == "true" {
		where += " AND v.fix_id <> ''"
	}
	if q.Get("kev") == "true" {
		where += " AND k.cve IS NOT NULL"
	}
	if v := q.Get("source"); v == "osv" || v == "msrc" || v == "nvd" {
		add("v.source = $?", v)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		add("(v.cve ILIKE $? OR v.product ILIKE $? OR v.fix_label ILIKE $? OR coalesce(c.summary,'') ILIKE $?)", core.LikePattern(v))
	}
	if v := q.Get("severity"); severities[v] {
		if v == "none" {
			v = ""
		}
		add("coalesce(c.severity,'') = $?", v)
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT v.cve, coalesce(c.summary,''), c.score, coalesce(c.severity,''), k.cve IS NOT NULL, e.epss,
			count(DISTINCT v.machine_id), array_agg(DISTINCT v.product ORDER BY v.product), array_agg(DISTINCT v.source ORDER BY v.source),
			coalesce(array_agg(DISTINCT v.fix_label ORDER BY v.fix_label) FILTER (WHERE v.fix_id <> ''), '{}'), bool_or(v.fix_id <> ''), bool_and(v.probable)
		FROM vuln_machine_cves v
		JOIN machines m ON m.id=v.machine_id
		LEFT JOIN vuln_cves c ON c.cve=v.cve LEFT JOIN vuln_kev k ON k.cve=v.cve LEFT JOIN vuln_epss e ON e.cve=v.cve
		WHERE `+where+`
		GROUP BY v.cve, c.summary, c.score, c.severity, k.cve, e.epss
		ORDER BY `+prioritySQL+`, count(DISTINCT v.machine_id) DESC, v.cve DESC
		LIMIT 2001`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []cveRow{}
	for rows.Next() {
		var c cveRow
		if err := rows.Scan(&c.CVE, &c.Summary, &c.Score, &c.Severity, &c.KEV, &c.EPSS, &c.Machines, &c.Packages, &c.Sources, &c.Fixes, &c.Fixable, &c.Probable); err != nil {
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
	rows, err := f.d.DB.Query(r.Context(), `SELECT m.id::text, m.hostname, g.name, m.online, v.product, v.version, v.fixed, v.fix_id, v.source, v.probable
		FROM vuln_machine_cves v
		JOIN machines m ON m.id=v.machine_id LEFT JOIN groups g ON g.id=m.group_id
		WHERE v.cve=$1 AND NOT m.revoked AND `+exceptionSQL+` AND `+scope+`
		ORDER BY lower(m.hostname), v.product`, args...)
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
		FixID    string  `json:"fix_id"`
		Source   string  `json:"source"`
		Probable bool    `json:"probable"`
	}
	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.ID, &x.Hostname, &x.Group, &x.Online, &x.Package, &x.Version, &x.Fixed, &x.FixID, &x.Source, &x.Probable); err != nil {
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
		KEV      bool     `json:"kev"`
		EPSS     *float32 `json:"epss"`
		Package  string   `json:"package"`
		Version  string   `json:"version"`
		Fixed    string   `json:"fixed"`
		FixID    string   `json:"fix_id"`
		Source   string   `json:"source"`
		Probable bool     `json:"probable"`
	}
	items := []item{}
	rows, err := f.d.DB.Query(ctx, `SELECT v.cve, coalesce(c.summary,''), c.score, coalesce(c.severity,''), k.cve IS NOT NULL, e.epss,
			v.product, v.version, v.fixed, v.fix_id, v.source, v.probable
		FROM vuln_machine_cves v JOIN machines m ON m.id = v.machine_id
		LEFT JOIN vuln_cves c ON c.cve=v.cve LEFT JOIN vuln_kev k ON k.cve=v.cve LEFT JOIN vuln_epss e ON e.cve=v.cve
		WHERE v.machine_id::text=$1 AND `+exceptionSQL+`
		ORDER BY `+prioritySQL+`, v.cve DESC, v.product`, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.CVE, &x.Summary, &x.Score, &x.Severity, &x.KEV, &x.EPSS, &x.Package, &x.Version, &x.Fixed, &x.FixID, &x.Source, &x.Probable); err != nil {
			core.Fail(w, r, err)
			return
		}
		items = append(items, x)
	}
	s := f.settings(ctx)
	supported := pkgs > 0 || (osFamily == "windows" && (s.Windows || s.ThirdParty)) || (osFamily == "darwin" && s.ThirdParty)
	reason := ""
	switch {
	case supported:
	case osFamily == "windows":
		reason = "Les sources Windows (MSRC) et logiciels tiers (NVD) sont désactivées."
	case osFamily == "darwin":
		reason = "Pour macOS, seuls les logiciels tiers sont analysés (source NVD, désactivée)."
	default:
		reason = "Distribution non prise en charge (Debian, Ubuntu, Rocky Linux et AlmaLinux le sont), ou inventaire pas encore reçu."
	}
	if osFamily != "linux" {
		checkedAt = nil
		_ = f.d.DB.QueryRow(ctx, `SELECT scanned_at FROM patch_state WHERE machine_id::text=$1`, id).Scan(&checkedAt)
	}
	core.OK(w, map[string]any{
		"supported": supported, "reason": reason, "ecosystem": eco, "os": osFamily, "packages": pkgs, "pending": pending,
		"checked_at": checkedAt, "enabled": s.Enabled, "items": items,
	})
}
