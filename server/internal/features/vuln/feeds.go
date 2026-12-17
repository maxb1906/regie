package vuln

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Sources de la 1.5 (MSRC, NVD, KEV, EPSS) : un passage par heure, chaque
// source n'étant relue qu'à son échéance.

// SourceStatus : état d'une source.
type SourceStatus struct {
	LastRun   *time.Time `json:"last_run"`
	LastError string     `json:"last_error"`
	Count     int        `json:"count"`
}

var feedsMu sync.Mutex

var feedEvery = map[string]time.Duration{"msrc": 12 * time.Hour, "kev": 24 * time.Hour, "epss": 24 * time.Hour}

func (f *feature) feedStatus(ctx context.Context) map[string]SourceStatus {
	out := map[string]SourceStatus{}
	var raw []byte
	if err := f.d.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='vuln.feeds'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (f *feature) runFeeds(ctx context.Context) {
	if !feedsMu.TryLock() {
		return
	}
	defer feedsMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	s := f.settings(ctx)
	st := f.feedStatus(ctx)
	save := func(name string, n int, err error) {
		now := time.Now()
		x := SourceStatus{LastRun: &now, Count: n}
		if err != nil {
			x.LastError = err.Error()
			f.d.Log.Warn("CVE : source "+name, "err", err)
		}
		st[name] = x
		_ = f.putSetting(ctx, "vuln.feeds", st)
	}
	due := func(name string) bool {
		x, ok := st[name]
		if !ok || x.LastRun == nil {
			return true
		}
		every := feedEvery[name]
		if x.LastError != "" {
			every = 2 * time.Hour
		}
		return time.Since(*x.LastRun) >= every
	}
	if s.Enabled && s.Windows && due("msrc") {
		n, err := f.syncMSRC(ctx)
		save("msrc", n, err)
	}
	if s.Enabled && s.Priority {
		if due("kev") {
			n, err := f.syncKEV(ctx)
			save("kev", n, err)
		}
		if due("epss") {
			n, err := f.syncEPSS(ctx)
			save("epss", n, err)
		}
	}
	if s.Enabled && s.ThirdParty {
		if err := f.refreshThirdParty(ctx); err != nil {
			f.d.Log.Warn("CVE : logiciels tiers", "err", err)
		}
		n, err := f.syncNVD(ctx, s)
		if n > 0 || err != nil {
			save("nvd", n, err)
		}
		if n > 0 {
			_ = f.refreshThirdParty(ctx)
		}
	} else {
		_, _ = f.d.DB.Exec(ctx, `DELETE FROM vuln_machine_nvd`)
	}
}

// syncNVD met à jour les produits tiers suivis depuis plus de 24 heures.
func (f *feature) syncNVD(ctx context.Context, s Settings) (int, error) {
	key := ""
	if len(s.NVDKeyEnc) > 0 {
		if b, err := f.d.Secrets.Open(s.NVDKeyEnc); err == nil {
			key = string(b)
		}
	}
	pause := 6500 * time.Millisecond
	if key != "" {
		pause = 700 * time.Millisecond
	}
	rows, err := f.d.DB.Query(ctx, `SELECT cpe, synced_at FROM vuln_nvd_products
		WHERE synced_at IS NULL OR synced_at < now() - interval '24 hours' ORDER BY synced_at NULLS FIRST LIMIT 60`)
	if err != nil {
		return 0, err
	}
	type prod struct {
		cpe  string
		last *time.Time
	}
	var list []prod
	for rows.Next() {
		var p prod
		if rows.Scan(&p.cpe, &p.last) == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	done := 0
	var lastErr error
	for i, p := range list {
		if i > 0 {
			select {
			case <-ctx.Done():
				return done, ctx.Err()
			case <-time.After(pause):
			}
		}
		if _, err := f.syncNVDProduct(ctx, p.cpe, key, p.last, pause); err != nil {
			lastErr = err
			_, _ = f.d.DB.Exec(ctx, `UPDATE vuln_nvd_products SET last_error=$2, synced_at=coalesce(synced_at, now() - interval '22 hours') WHERE cpe=$1`, p.cpe, err.Error())
			continue
		}
		done++
	}
	return done, lastErr
}

// refreshThirdParty rapproche les logiciels installés des produits NVD et
// recalcule les CVE probables de chaque machine.
func (f *feature) refreshThirdParty(ctx context.Context) error {
	rules := compileRules(f.cpeRules(ctx))
	rows, err := f.d.DB.Query(ctx, `SELECT s.machine_id::text, s.name, s.version FROM inventory_software s
		JOIN machines m ON m.id = s.machine_id WHERE NOT m.revoked AND s.version <> ''`)
	if err != nil {
		return err
	}
	type sw struct {
		machine, name, version string
		rule                   CPERule
	}
	var list []sw
	cpes := map[string]bool{}
	for rows.Next() {
		var x sw
		if rows.Scan(&x.machine, &x.name, &x.version) != nil {
			continue
		}
		if r, ok := MatchRule(rules, x.name); ok {
			x.rule = r
			list = append(list, x)
			cpes[r.CPE] = true
		}
	}
	rows.Close()
	for c := range cpes {
		if _, err := f.d.DB.Exec(ctx, `INSERT INTO vuln_nvd_products(cpe) VALUES ($1) ON CONFLICT DO NOTHING`, c); err != nil {
			return err
		}
	}
	// Critères connus par produit.
	matches := map[string]map[string][]CPEMatch{} // cpe → cve → critères
	mr, err := f.d.DB.Query(ctx, `SELECT cpe, cve, version, start_incl, start_excl, end_incl, end_excl FROM vuln_nvd_matches`)
	if err != nil {
		return err
	}
	for mr.Next() {
		var cpe, cve string
		var m CPEMatch
		if mr.Scan(&cpe, &cve, &m.Version, &m.StartIncl, &m.StartExcl, &m.EndIncl, &m.EndExcl) != nil || !cpes[cpe] {
			continue
		}
		if matches[cpe] == nil {
			matches[cpe] = map[string][]CPEMatch{}
		}
		matches[cpe][cve] = append(matches[cpe][cve], m)
	}
	mr.Close()
	// Mises à jour winget proposées sur chaque machine.
	fixes := map[string]string{} // machine|patch_id → titre
	pr, err := f.d.DB.Query(ctx, `SELECT machine_id::text, patch_id, title FROM patches_missing WHERE patch_id LIKE 'winget:%' OR patch_id LIKE 'winget-user:%'`)
	if err != nil {
		return err
	}
	for pr.Next() {
		var m, id, t string
		if pr.Scan(&m, &id, &t) == nil {
			fixes[m+"|"+id] = t
		}
	}
	pr.Close()
	cache := map[string][]string{} // cpe|version → CVE
	var out [][]any
	seen := map[string]bool{}
	for _, x := range list {
		k := x.rule.CPE + "|" + x.version
		cves, ok := cache[k]
		if !ok {
			for cve, ms := range matches[x.rule.CPE] {
				for _, m := range ms {
					if MatchCPE(m, x.version) {
						cves = append(cves, cve)
						break
					}
				}
			}
			cache[k] = cves
		}
		fixID, fixLabel := "", ""
		if x.rule.WingetID != "" {
			for _, p := range []string{"winget:", "winget-user:"} {
				if t, ok := fixes[x.machine+"|"+p+x.rule.WingetID]; ok {
					fixID, fixLabel = p+x.rule.WingetID, t
					break
				}
			}
		}
		for _, cve := range cves {
			pk := x.machine + "|" + cve + "|" + x.name
			if seen[pk] {
				continue
			}
			seen[pk] = true
			out = append(out, []any{x.machine, cve, x.rule.CPE, x.name, x.version, fixID, fixLabel})
		}
	}
	return pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM vuln_machine_nvd`); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"vuln_machine_nvd"}, []string{"machine_id", "cve", "cpe", "software", "version", "fix_id", "fix_label"}, pgx.CopyFromRows(out))
		return err
	})
}
