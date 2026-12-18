package reports

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/reports/pdf"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

// Kinds : rapports disponibles.
var Kinds = []struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Grouped     bool   `json:"grouped"` // filtrable par groupe de machines
}{
	{"fleet", "Parc", "Machines, systèmes, état et matériel", true},
	{"patches", "Patchs", "Mises à jour manquantes par machine et par gravité", true},
	{"cves", "CVE", "Vulnérabilités par gravité, KEV et correctifs", true},
	{"sla", "SLA", "Tickets de la période et respect des délais", false},
	{"licenses", "Licences", "Droits achetés, installations, échéances", false},
}

func kindLabel(k string) string {
	for _, x := range Kinds {
		if x.ID == k {
			return x.Label
		}
	}
	return ""
}

// request : paramètres d'un rapport.
type request struct {
	Kind      string
	GroupID   string
	GroupName string
	From, To  time.Time
}

func (f *feature) build(ctx context.Context, rq request, now time.Time) (*pdf.Doc, error) {
	scope := "Tout le parc"
	if rq.GroupName != "" {
		scope = "Groupe : " + rq.GroupName
	}
	switch rq.Kind {
	case "fleet":
		d := pdf.New("Rapport du parc", scope, true, now)
		return d, f.fleet(ctx, d, rq)
	case "patches":
		d := pdf.New("Rapport des patchs", scope, true, now)
		return d, f.patches(ctx, d, rq)
	case "cves":
		d := pdf.New("Rapport des vulnérabilités (CVE)", scope, true, now)
		return d, f.cves(ctx, d, rq)
	case "sla":
		d := pdf.New("Rapport des SLA", fmt.Sprintf("Tickets créés du %s au %s", rq.From.Format("02/01/2006"), rq.To.Format("02/01/2006")), true, now)
		return d, f.sla(ctx, d, rq)
	case "licenses":
		d := pdf.New("Rapport des licences", "Droits achetés et installations détectées", true, now)
		return d, f.licenses(ctx, d)
	}
	return nil, fmt.Errorf("rapport inconnu : %s", rq.Kind)
}

// groupFilter : condition sur m.group_id (argument $1 = groupe, ou ” pour tout le parc).
const groupFilter = `($1 = '' OR m.group_id::text = $1)`

func ago(t *time.Time, now time.Time) string {
	if t == nil {
		return "jamais"
	}
	d := now.Sub(*t)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("il y a %d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("il y a %d h", int(d.Hours()))
	}
	return fmt.Sprintf("il y a %d j", int(d.Hours()/24))
}

func (f *feature) fleet(ctx context.Context, d *pdf.Doc, rq request) error {
	rows, err := f.d.DB.Query(ctx, `SELECT m.hostname, coalesce(g.name,''), m.os, m.os_name, m.os_version, m.online, m.last_seen, m.ip, m.agent_version,
		coalesce(i.data->'hardware'->>'manufacturer', i.data->>'manufacturer', ''), coalesce(i.data->'hardware'->>'model', i.data->>'model', ''),
		coalesce(i.data->'hardware'->>'serial', i.data->>'serial', '')
		FROM machines m LEFT JOIN groups g ON g.id = m.group_id LEFT JOIN inventory i ON i.machine_id = m.id
		WHERE NOT m.revoked AND `+groupFilter+` ORDER BY lower(m.hostname)`, rq.GroupID)
	if err != nil {
		return err
	}
	defer rows.Close()
	now := time.Now()
	var table [][]string
	byOS := map[string]int{}
	online, stale := 0, 0
	for rows.Next() {
		var host, group, osKind, osName, osVer, ip, agent, manu, model, serial string
		var on bool
		var seen *time.Time
		if err := rows.Scan(&host, &group, &osKind, &osName, &osVer, &on, &seen, &ip, &agent, &manu, &model, &serial); err != nil {
			return err
		}
		state := "en ligne"
		if on {
			online++
		} else {
			state = "hors ligne, vue " + ago(seen, now)
			if seen == nil || now.Sub(*seen) > 30*24*time.Hour {
				stale++
			}
		}
		byOS[strings.TrimSpace(osName)]++
		table = append(table, []string{host, group, strings.TrimSpace(osName + " " + osVer), state, ip, strings.TrimSpace(manu + " " + model), serial, agent})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.Heading("Synthèse")
	kv := [][2]string{{"Machines", fmt.Sprint(len(table))}, {"En ligne", fmt.Sprint(online)}, {"Hors ligne depuis plus de 30 jours", fmt.Sprint(stale)}}
	for os, n := range byOS {
		if os == "" {
			os = "Système inconnu"
		}
		kv = append(kv, [2]string{os, fmt.Sprint(n)})
	}
	d.KV(kv)
	d.Heading("Machines")
	d.Table([]pdf.Col{{Label: "Machine", Weight: 2}, {Label: "Groupe", Weight: 1.4}, {Label: "Système", Weight: 2.6}, {Label: "État", Weight: 2},
		{Label: "IP", Weight: 1.3}, {Label: "Matériel", Weight: 2.4}, {Label: "N° de série", Weight: 1.5}, {Label: "Agent", Weight: 0.8}}, table)
	return nil
}

func (f *feature) patches(ctx context.Context, d *pdf.Doc, rq request) error {
	rows, err := f.d.DB.Query(ctx, `SELECT m.hostname, coalesce(g.name,''),
		count(p.patch_id) FILTER (WHERE p.category = 'security'), count(p.patch_id) FILTER (WHERE p.category = 'critical'),
		count(p.patch_id) FILTER (WHERE p.category NOT IN ('security','critical')), count(p.patch_id),
		coalesce(s.pending_reboot, false), s.scanned_at
		FROM machines m LEFT JOIN groups g ON g.id = m.group_id LEFT JOIN patches_missing p ON p.machine_id = m.id LEFT JOIN patch_state s ON s.machine_id = m.id
		WHERE NOT m.revoked AND `+groupFilter+`
		GROUP BY m.id, m.hostname, g.name, s.pending_reboot, s.scanned_at
		ORDER BY count(p.patch_id) FILTER (WHERE p.category IN ('security','critical')) DESC, count(p.patch_id) DESC, lower(m.hostname)`, rq.GroupID)
	if err != nil {
		return err
	}
	defer rows.Close()
	now := time.Now()
	var table [][]string
	var sec, crit, other, upToDate, reboot, never int
	for rows.Next() {
		var host, group string
		var s, c, o, total int
		var pending bool
		var scanned *time.Time
		if err := rows.Scan(&host, &group, &s, &c, &o, &total, &pending, &scanned); err != nil {
			return err
		}
		sec += s
		crit += c
		other += o
		if total == 0 && scanned != nil {
			upToDate++
		}
		if scanned == nil {
			never++
		}
		rb := ""
		if pending {
			reboot++
			rb = "oui"
		}
		table = append(table, []string{host, group, fmt.Sprint(s), fmt.Sprint(c), fmt.Sprint(o), rb, ago(scanned, now)})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.Heading("Synthèse")
	d.KV([][2]string{{"Machines", fmt.Sprint(len(table))}, {"À jour", fmt.Sprint(upToDate)}, {"Jamais analysées", fmt.Sprint(never)},
		{"Mises à jour de sécurité manquantes", fmt.Sprint(sec)}, {"Mises à jour critiques manquantes", fmt.Sprint(crit)},
		{"Autres mises à jour manquantes", fmt.Sprint(other)}, {"Redémarrage en attente", fmt.Sprint(reboot)}})
	d.Heading("Par machine")
	d.Table([]pdf.Col{{Label: "Machine", Weight: 2.2}, {Label: "Groupe", Weight: 1.6}, {Label: "Sécurité", Weight: 1, Align: pdf.Right},
		{Label: "Critiques", Weight: 1, Align: pdf.Right}, {Label: "Autres", Weight: 1, Align: pdf.Right}, {Label: "Redémarrage", Weight: 1.1}, {Label: "Dernière analyse", Weight: 1.6}}, table)

	top, err := f.d.DB.Query(ctx, `SELECT p.title, p.kb, p.category, count(*) FROM patches_missing p JOIN machines m ON m.id = p.machine_id
		WHERE NOT m.revoked AND `+groupFilter+` AND p.category IN ('security','critical')
		GROUP BY p.title, p.kb, p.category ORDER BY count(*) DESC, p.title LIMIT 40`, rq.GroupID)
	if err != nil {
		return err
	}
	defer top.Close()
	var t2 [][]string
	for top.Next() {
		var title, kb, cat string
		var n int
		if err := top.Scan(&title, &kb, &cat, &n); err != nil {
			return err
		}
		t2 = append(t2, []string{title, kb, map[string]string{"security": "sécurité", "critical": "critique"}[cat], fmt.Sprint(n)})
	}
	d.Heading("Mises à jour de sécurité les plus répandues")
	d.Table([]pdf.Col{{Label: "Mise à jour", Weight: 6}, {Label: "KB", Weight: 1.2}, {Label: "Catégorie", Weight: 1.2}, {Label: "Machines", Weight: 1, Align: pdf.Right}}, t2)
	return top.Err()
}

func (f *feature) sla(ctx context.Context, d *pdf.Doc, rq request) error {
	conf := tc.Of(f.d).Current()
	planned := conf.PlannedTypes()
	prio := func(n int) string {
		if l := conf.LevelAt(n); l != nil {
			if l.Short != "" {
				return l.Short
			}
			return l.Label
		}
		return fmt.Sprintf("P%d", n)
	}
	rows, err := f.d.DB.Query(ctx, `SELECT type, priority, count(*),
		count(*) FILTER (WHERE resolved_at IS NOT NULL),
		count(*) FILTER (WHERE sla_respond_breached), count(*) FILTER (WHERE sla_resolve_breached)
		FROM tickets WHERE type <> ALL($3::text[]) AND created_at >= $1 AND created_at < $2
		GROUP BY type, priority ORDER BY type, priority`, rq.From, rq.To, planned)
	if err != nil {
		return err
	}
	defer rows.Close()
	var table [][]string
	var total, ok int
	for rows.Next() {
		var typ string
		var level, n, resolved, rb, sb int
		if err := rows.Scan(&typ, &level, &n, &resolved, &rb, &sb); err != nil {
			return err
		}
		total += n
		within := n - sb
		ok += within
		label := typ
		if t := conf.Type(typ); t != nil {
			label = t.Label
		}
		table = append(table, []string{label, prio(level), fmt.Sprint(n), fmt.Sprint(resolved),
			fmt.Sprint(rb), fmt.Sprint(sb), pct(within, n)})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.Heading("Synthèse")
	d.KV([][2]string{{"Tickets créés", fmt.Sprint(total)}, {"Résolus dans les délais", pct(ok, total)}})
	d.Heading("Par type et priorité")
	d.Table([]pdf.Col{{Label: "Type", Weight: 1.4}, {Label: "Priorité", Weight: 1}, {Label: "Créés", Weight: 1, Align: pdf.Right}, {Label: "Résolus", Weight: 1, Align: pdf.Right},
		{Label: "Prise en charge hors délai", Weight: 2, Align: pdf.Right}, {Label: "Résolution hors délai", Weight: 2, Align: pdf.Right}, {Label: "Dans les délais", Weight: 1.4, Align: pdf.Right}}, table)

	br, err := f.d.DB.Query(ctx, `SELECT ref, title, priority, created_at, resolve_due, resolved_at FROM tickets
		WHERE type <> ALL($3::text[]) AND created_at >= $1 AND created_at < $2 AND sla_resolve_breached ORDER BY priority, created_at LIMIT 100`, rq.From, rq.To, planned)
	if err != nil {
		return err
	}
	defer br.Close()
	var t2 [][]string
	for br.Next() {
		var ref, title string
		var level int
		var created time.Time
		var due, resolved *time.Time
		if err := br.Scan(&ref, &title, &level, &created, &due, &resolved); err != nil {
			return err
		}
		t2 = append(t2, []string{ref, title, prio(level), created.Local().Format("02/01 15:04"), fmtTime(due), fmtTime(resolved)})
	}
	d.Heading("Tickets résolus hors délai")
	d.Table([]pdf.Col{{Label: "Réf.", Weight: 1.2}, {Label: "Titre", Weight: 5}, {Label: "Prio.", Weight: 0.7}, {Label: "Créé", Weight: 1.3}, {Label: "Échéance", Weight: 1.3}, {Label: "Résolu", Weight: 1.3}}, t2)
	return br.Err()
}

func fmtTime(t *time.Time) string {
	if t == nil {
		return "—"
	}
	return t.Local().Format("02/01 15:04")
}

func pct(a, b int) string {
	if b == 0 {
		return "—"
	}
	return fmt.Sprintf("%d %%", (a*100+b/2)/b)
}

func (f *feature) licenses(ctx context.Context, d *pdf.Doc) error {
	svc, ok := f.d.Service("cmdb").(*cmdb.Service)
	if !ok {
		return fmt.Errorf("CMDB indisponible")
	}
	rows, err := svc.LicenseRows(ctx)
	if err != nil {
		return err
	}
	label := map[string]string{"ok": "conforme", "over": "dépassement", "expired": "expirée", "unused": "inutilisée"}
	var table [][]string
	counts := map[string]int{}
	for _, l := range rows {
		counts[l.Status]++
		sup := ""
		if l.Supplier != nil {
			sup = *l.Supplier
		}
		end := l.EndDate
		if t, err := time.Parse("2006-01-02", end); err == nil {
			end = t.Format("02/01/2006")
		}
		table = append(table, []string{l.Ref, l.Name, l.Match, fmt.Sprint(l.Seats), fmt.Sprint(l.Installed), label[l.Status], end, sup})
	}
	d.Heading("Synthèse")
	d.KV([][2]string{{"Licences suivies", fmt.Sprint(len(rows))}, {"Conformes", fmt.Sprint(counts["ok"])}, {"En dépassement", fmt.Sprint(counts["over"])},
		{"Expirées", fmt.Sprint(counts["expired"])}, {"Inutilisées", fmt.Sprint(counts["unused"])}})
	d.Heading("Licences")
	d.Table([]pdf.Col{{Label: "Réf.", Weight: 1}, {Label: "Licence", Weight: 3}, {Label: "Logiciel détecté", Weight: 2.4}, {Label: "Droits", Weight: 0.9, Align: pdf.Right},
		{Label: "Installés", Weight: 0.9, Align: pdf.Right}, {Label: "État", Weight: 1.3}, {Label: "Expiration", Weight: 1.2}, {Label: "Fournisseur", Weight: 1.8}}, table)
	return nil
}

// cves : CVE des machines, d'après la fonctionnalité vuln (service « vuln »).
func (f *feature) cves(ctx context.Context, d *pdf.Doc, rq request) error {
	src, ok := f.d.Service("vuln").(CVESource)
	if !ok {
		d.Para("L'analyse des vulnérabilités n'est pas disponible sur ce serveur.")
		return nil
	}
	rep, err := src.CVEReport(ctx, rq.GroupID)
	if err != nil {
		return err
	}
	d.Heading("Synthèse")
	d.KV(rep.Summary)
	d.Heading("CVE prioritaires")
	d.Table([]pdf.Col{{Label: "CVE", Weight: 1.5}, {Label: "Gravité", Weight: 1}, {Label: "Score", Weight: 0.6, Align: pdf.Right}, {Label: "KEV", Weight: 0.6},
		{Label: "EPSS", Weight: 0.7, Align: pdf.Right}, {Label: "Produit", Weight: 2.2}, {Label: "Correctif", Weight: 2.2}, {Label: "Machines", Weight: 0.8, Align: pdf.Right}}, rep.CVEs)
	if len(rep.Fixes) > 0 {
		d.Heading("Correctifs qui ferment le plus de CVE")
		d.Table([]pdf.Col{{Label: "Correctif", Weight: 4}, {Label: "CVE fermées", Weight: 1, Align: pdf.Right}, {Label: "Dont KEV", Weight: 1, Align: pdf.Right},
			{Label: "Gravité max.", Weight: 1.2}, {Label: "Machines", Weight: 1, Align: pdf.Right}}, rep.Fixes)
	}
	return nil
}

// CVEReport : contenu du rapport CVE fourni par la fonctionnalité vuln.
type CVEReport struct {
	Summary [][2]string
	CVEs    [][]string // cve, gravité, score, KEV, EPSS, produit, correctif, machines
	Fixes   [][]string // correctif, CVE, KEV, gravité max., machines
}

// CVESource : interface publiée par la fonctionnalité vuln (d.Provide("vuln", …)).
type CVESource interface {
	CVEReport(ctx context.Context, groupID string) (CVEReport, error)
}
