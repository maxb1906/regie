package vuln

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/reports"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Vue « Correctifs » (1.5) : les CVE regroupées par ce qui les ferme (paquet
// Linux, KB Windows, mise à jour winget), avec déploiement.

type fixRow struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // pkg | kb | winget
	Label    string   `json:"label"`
	CVEs     int      `json:"cves"`
	KEV      int      `json:"kev"`
	MaxScore *float32 `json:"max_score"`
	Severity string   `json:"severity"`
	MaxEPSS  *float32 `json:"max_epss"`
	Machines int      `json:"machines"`
	Probable bool     `json:"probable"`
	Top      []string `json:"top_cves"`
}

func (f *feature) fixRows(ctx context.Context, p *rbac.Principal, groupID, q string, limit int) ([]fixRow, error) {
	args := []any{}
	where := "NOT m.revoked AND v.fix_id <> '' AND " + exceptionSQL + " AND " + p.Scope("m.group_id", &args)
	if groupID != "" {
		args = append(args, groupID)
		where += " AND m.group_id::text = $" + strconv.Itoa(len(args))
	}
	if q != "" {
		args = append(args, core.LikePattern(q))
		n := strconv.Itoa(len(args))
		where += " AND (v.fix_label ILIKE $" + n + " OR v.cve ILIKE $" + n + " OR v.product ILIKE $" + n + ")"
	}
	args = append(args, limit)
	rows, err := f.d.DB.Query(ctx, `SELECT v.fix_id, min(v.fix_label), count(DISTINCT v.cve), count(DISTINCT k.cve),
			max(c.score), max(CASE c.severity WHEN 'critical' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END),
			max(e.epss), count(DISTINCT v.machine_id), bool_and(v.probable),
			(array_agg(DISTINCT v.cve ORDER BY v.cve DESC))[1:5]
		FROM vuln_machine_cves v JOIN machines m ON m.id = v.machine_id
		LEFT JOIN vuln_cves c ON c.cve = v.cve LEFT JOIN vuln_kev k ON k.cve = v.cve LEFT JOIN vuln_epss e ON e.cve = v.cve
		WHERE `+where+`
		GROUP BY v.fix_id
		ORDER BY count(DISTINCT k.cve) DESC, max(c.score) DESC NULLS LAST, count(DISTINCT v.cve) DESC, v.fix_id
		LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sevName := []string{"", "low", "medium", "high", "critical"}
	out := []fixRow{}
	for rows.Next() {
		var x fixRow
		var sev int
		if err := rows.Scan(&x.ID, &x.Label, &x.CVEs, &x.KEV, &x.MaxScore, &sev, &x.MaxEPSS, &x.Machines, &x.Probable, &x.Top); err != nil {
			return nil, err
		}
		x.Kind, _, _ = strings.Cut(x.ID, ":")
		x.Severity = sevName[sev]
		if x.Kind == "pkg" {
			x.Label = "Paquet " + strings.TrimPrefix(x.ID, "pkg:")
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (f *feature) listFixes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := f.fixRows(r.Context(), rbac.From(r.Context()), q.Get("group_id"), strings.TrimSpace(q.Get("q")), 500)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// fixPatches : mises à jour à installer, par machine, pour un correctif.
func (f *feature) fixPatches(ctx context.Context, p *rbac.Principal, fix, groupID string) (map[string][]string, error) {
	kind, val, _ := strings.Cut(fix, ":")
	args := []any{val}
	scope := p.Scope("m.group_id", &args)
	if groupID != "" {
		args = append(args, groupID)
		scope += " AND m.group_id::text = $" + strconv.Itoa(len(args))
	}
	var q string
	switch kind {
	case "kb":
		q = `SELECT pm.machine_id::text, pm.patch_id FROM patches_missing pm JOIN machines m ON m.id = pm.machine_id
			WHERE regexp_replace(pm.kb, '^[Kk][Bb]', '') = $1`
	case "winget":
		q = `SELECT pm.machine_id::text, pm.patch_id FROM patches_missing pm JOIN machines m ON m.id = pm.machine_id
			WHERE pm.patch_id IN ('winget:' || $1, 'winget-user:' || $1)`
	case "pkg": // paquets binaires issus du paquet source, proposés en mise à jour
		q = `SELECT pm.machine_id::text, pm.patch_id FROM patches_missing pm JOIN machines m ON m.id = pm.machine_id
			JOIN inventory i ON i.machine_id = pm.machine_id
			WHERE (pm.patch_id = $1 OR EXISTS (SELECT 1 FROM jsonb_array_elements(coalesce(i.data->'software','[]'::jsonb)) s
				WHERE s->>'name' = pm.patch_id AND s->>'source_name' = $1))`
	default:
		return nil, core.ErrBadRequest("Correctif inconnu : " + fix)
	}
	rows, err := f.d.DB.Query(ctx, q+` AND NOT m.revoked AND `+scope, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var m, id string
		if err := rows.Scan(&m, &id); err != nil {
			return nil, err
		}
		out[m] = append(out[m], id)
	}
	return out, rows.Err()
}

// deployFixes : un job d'installation par ensemble identique de mises à jour.
func (f *feature) deployFixes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Fixes   []string `json:"fixes"`
		GroupID string   `json:"group_id"`
		Reboot  string   `json:"reboot"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(in.Fixes) == 0 || len(in.Fixes) > 200 {
		core.Fail(w, r, core.ErrBadRequest("Choisissez de 1 à 200 correctifs"))
		return
	}
	reboot := in.Reboot
	if reboot != "never" && reboot != "if_required" && reboot != "always" {
		reboot = "never"
	}
	p := rbac.From(r.Context())
	perMachine := map[string]map[string]bool{}
	for _, fx := range in.Fixes {
		m, err := f.fixPatches(r.Context(), p, fx, in.GroupID)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		for mid, ids := range m {
			if perMachine[mid] == nil {
				perMachine[mid] = map[string]bool{}
			}
			for _, id := range ids {
				perMachine[mid][id] = true
			}
		}
	}
	if len(perMachine) == 0 {
		core.Fail(w, r, core.ErrConflict("Aucune machine de votre périmètre ne propose ces mises à jour (analyse des mises à jour à relancer ?)"))
		return
	}
	sets := map[string][]string{} // liste de mises à jour → machines
	lists := map[string][]string{}
	for mid, ids := range perMachine {
		var l []string
		for id := range ids {
			l = append(l, id)
		}
		sort.Strings(l)
		k := strings.Join(l, "\x00")
		sets[k] = append(sets[k], mid)
		lists[k] = l
	}
	var jobIDs []string
	for k, machines := range sets {
		id, err := f.d.Jobs.Dispatch(r.Context(), jobs.Spec{Module: proto.ModulePatch, Action: proto.PatchInstall,
			Description: fmt.Sprintf("Correctifs de CVE : %d mise(s) à jour", len(lists[k])),
			Payload:     proto.PatchInstallRequest{IDs: lists[k], Reboot: reboot}, Targets: core.Targets{MachineIDs: machines}, TimeoutSeconds: 4 * 3600, Source: "vuln"})
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		jobIDs = append(jobIDs, id)
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.deploy", strings.Join(in.Fixes, ", "), "", map[string]any{"machines": len(perMachine), "reboot": reboot, "jobs": jobIDs})
	core.OK(w, map[string]any{"job_ids": jobIDs, "machines": len(perMachine)})
}

// CVEReport : contenu du rapport PDF « CVE » (service « vuln » pour reports).
func (f *feature) CVEReport(ctx context.Context, groupID string) (reports.CVEReport, error) {
	var rep reports.CVEReport
	args := []any{groupID}
	rows, err := f.d.DB.Query(ctx, `SELECT v.cve, coalesce(c.severity,''), c.score, k.cve IS NOT NULL, e.epss,
			string_agg(DISTINCT v.product, ', '), coalesce(string_agg(DISTINCT nullif(v.fix_label,''), ', '), ''), count(DISTINCT v.machine_id)
		FROM vuln_machine_cves v JOIN machines m ON m.id = v.machine_id
		LEFT JOIN vuln_cves c ON c.cve = v.cve LEFT JOIN vuln_kev k ON k.cve = v.cve LEFT JOIN vuln_epss e ON e.cve = v.cve
		WHERE NOT m.revoked AND ($1 = '' OR m.group_id::text = $1) AND `+exceptionSQL+`
		GROUP BY v.cve, c.severity, c.score, k.cve, e.epss
		ORDER BY `+prioritySQL+`, count(DISTINCT v.machine_id) DESC LIMIT 300`, args...)
	if err != nil {
		return rep, err
	}
	defer rows.Close()
	sevFR := map[string]string{"critical": "critique", "high": "élevée", "medium": "moyenne", "low": "faible", "": "inconnue"}
	counts := map[string]int{}
	kev := 0
	for rows.Next() {
		var cve, sev, products, fixes string
		var score, epss *float32
		var isKEV bool
		var machines int
		if err := rows.Scan(&cve, &sev, &score, &isKEV, &epss, &products, &fixes, &machines); err != nil {
			return rep, err
		}
		counts[sev]++
		k, sc, ep := "", "", ""
		if isKEV {
			kev++
			k = "oui"
		}
		if score != nil {
			sc = strconv.FormatFloat(float64(*score), 'f', 1, 32)
		}
		if epss != nil {
			ep = strconv.Itoa(int(*epss*100+0.5)) + " %"
		}
		rep.CVEs = append(rep.CVEs, []string{cve, sevFR[sev], sc, k, ep, products, fixes, strconv.Itoa(machines)})
	}
	if err := rows.Err(); err != nil {
		return rep, err
	}
	rep.Summary = [][2]string{{"CVE listées (300 au plus)", strconv.Itoa(len(rep.CVEs))}, {"Exploitées (catalogue KEV)", strconv.Itoa(kev)},
		{"Critiques", strconv.Itoa(counts["critical"])}, {"Élevées", strconv.Itoa(counts["high"])}, {"Moyennes", strconv.Itoa(counts["medium"])}}
	fx, err := f.fixRows(ctx, &rbac.Principal{AllGroups: true}, groupID, "", 30)
	if err != nil {
		return rep, err
	}
	for _, x := range fx {
		rep.Fixes = append(rep.Fixes, []string{x.Label, strconv.Itoa(x.CVEs), strconv.Itoa(x.KEV), sevFR[x.Severity], strconv.Itoa(x.Machines)})
	}
	return rep, nil
}
