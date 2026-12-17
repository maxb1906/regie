package vuln

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	recheckAfter = 24 * time.Hour  // un paquet est réinterrogé une fois par jour
	runBudget    = 8 * time.Minute // durée maximale d'un passage
	fetchWorkers = 8
)

// Settings : réglages de l'analyse (clé « vuln.settings »).
type Settings struct {
	Enabled    bool   `json:"enabled"`     // analyse des CVE (OSV pour Linux, 1.4.1)
	Windows    bool   `json:"windows"`     // KB Windows → CVE (MSRC), 1.5
	ThirdParty bool   `json:"third_party"` // logiciels tiers (NVD), 1.5
	Priority   bool   `json:"priority"`    // KEV et EPSS, 1.5
	NVDKeyEnc  []byte `json:"nvd_key_enc,omitempty"`
}

// Status : état du dernier passage (clé « vuln.status »).
type Status struct {
	LastRun   *time.Time `json:"last_run"`
	LastError string     `json:"last_error"`
	Checked   int        `json:"checked"` // paquets interrogés au dernier passage
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{Enabled: true, Windows: true, Priority: true}
	var raw []byte
	if err := f.d.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='vuln.settings'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func (f *feature) putSetting(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = f.d.DB.Exec(ctx, `INSERT INTO settings(key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, b)
	return err
}

func (f *feature) status(ctx context.Context) Status {
	var s Status
	var raw []byte
	if err := f.d.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='vuln.status'`).Scan(&raw); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

var (
	runMu   sync.Mutex
	running atomic.Bool // passage en cours (affiché par la console)
)

// run : un passage complet. Ignoré si un autre est en cours.
func (f *feature) run(ctx context.Context) {
	if !runMu.TryLock() {
		return
	}
	defer runMu.Unlock()
	running.Store(true)
	defer running.Store(false)
	if err := f.refreshMachines(ctx); err != nil {
		f.d.Log.Warn("CVE : lecture des inventaires", "err", err)
	}
	if !f.settings(ctx).Enabled {
		return
	}
	n, err := f.checkPackages(ctx, time.Now().Add(runBudget))
	now := time.Now()
	st := Status{LastRun: &now, Checked: n}
	if err != nil {
		st.LastError = err.Error()
		f.d.Log.Warn("CVE : interrogation d'OSV", "err", err)
	}
	_ = f.putSetting(ctx, "vuln.status", st)
}

// refreshMachines recalcule les paquets source des machines dont l'inventaire a changé.
func (f *feature) refreshMachines(ctx context.Context) error {
	rows, err := f.d.DB.Query(ctx, `SELECT i.machine_id::text, i.data, i.updated_at
		FROM inventory i LEFT JOIN vuln_machine_state s ON s.machine_id=i.machine_id
		WHERE s.machine_id IS NULL OR s.inventory_at < i.updated_at`)
	if err != nil {
		return err
	}
	type inv struct {
		id   string
		data json.RawMessage
		at   time.Time
	}
	var list []inv
	for rows.Next() {
		var x inv
		if err := rows.Scan(&x.id, &x.data, &x.at); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range list {
		pkgs := MachinePackages(x.data)
		err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM vuln_machine_pkgs WHERE machine_id=$1`, x.id); err != nil {
				return err
			}
			if len(pkgs) > 0 {
				data := make([][]any, len(pkgs))
				for i, p := range pkgs {
					data[i] = []any{x.id, p.Ecosystem, p.Name, p.Version}
				}
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{"vuln_machine_pkgs"}, []string{"machine_id", "ecosystem", "name", "version"}, pgx.CopyFromRows(data)); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, `INSERT INTO vuln_machine_state(machine_id, inventory_at) VALUES ($1, $2)
				ON CONFLICT (machine_id) DO UPDATE SET inventory_at=EXCLUDED.inventory_at`, x.id, x.at)
			return err
		})
		if err != nil {
			return fmt.Errorf("machine %s : %w", x.id, err)
		}
	}
	return nil
}

// checkPackages interroge OSV pour les paquets jamais vus ou vus il y a plus d'un jour.
func (f *feature) checkPackages(ctx context.Context, deadline time.Time) (int, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT p.ecosystem, p.name, p.version
		FROM (SELECT DISTINCT p.ecosystem, p.name, p.version FROM vuln_machine_pkgs p JOIN machines m ON m.id=p.machine_id WHERE NOT m.revoked) p
		LEFT JOIN vuln_pkg_checks c ON c.ecosystem=p.ecosystem AND c.name=p.name AND c.version=p.version
		WHERE c.checked_at IS NULL OR c.checked_at < $1
		ORDER BY c.checked_at NULLS FIRST LIMIT 50000`, time.Now().Add(-recheckAfter))
	if err != nil {
		return 0, err
	}
	keys, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (PackageKey, error) {
		var k PackageKey
		err := r.Scan(&k.Ecosystem, &k.Name, &k.Version)
		return k, err
	})
	if err != nil {
		return 0, err
	}
	cl := newClient(f.d.Version)
	done := 0
	for start := 0; start < len(keys); start += batchSize {
		if time.Now().After(deadline) {
			break
		}
		chunk := keys[start:min(start+batchSize, len(keys))]
		refs, err := cl.QueryBatch(ctx, chunk)
		if err != nil {
			return done, err
		}
		recs, err := f.records(ctx, cl, refs)
		if err != nil {
			return done, err
		}
		if err := f.storeMatches(ctx, chunk, refs, recs); err != nil {
			return done, err
		}
		done += len(chunk)
	}
	// Ménage : paquets qui ne sont plus installés nulle part.
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM vuln_pkg_checks c WHERE NOT EXISTS (SELECT 1 FROM vuln_machine_pkgs p WHERE p.ecosystem=c.ecosystem AND p.name=c.name AND p.version=c.version)`)
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM vuln_matches c WHERE NOT EXISTS (SELECT 1 FROM vuln_machine_pkgs p WHERE p.ecosystem=c.ecosystem AND p.name=c.name AND p.version=c.version)`)
	return done, nil
}

// records : fiches nécessaires, depuis le cache ou OSV (si absentes ou modifiées).
func (f *feature) records(ctx context.Context, cl *osvClient, refs [][]Ref) (map[string]Record, error) {
	want := map[string]string{}
	for _, rs := range refs {
		for _, r := range rs {
			want[r.ID] = r.Modified
		}
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	out := map[string]Record{}
	rows, err := f.d.DB.Query(ctx, `SELECT id, modified, data FROM vuln_osv WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, mod string
		var raw []byte
		if err := rows.Scan(&id, &mod, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var rec Record
		if mod == want[id] && json.Unmarshal(raw, &rec) == nil {
			out[id] = rec
		}
	}
	rows.Close()
	var missing []string
	for _, id := range ids {
		if _, ok := out[id]; !ok {
			missing = append(missing, id)
		}
	}
	var mu sync.Mutex
	var firstErr error
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range fetchWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				raw, err := cl.Get(ctx, id)
				var rec Record
				if err == nil {
					err = json.Unmarshal(raw, &rec)
				}
				if err == nil {
					_, err = f.d.DB.Exec(ctx, `INSERT INTO vuln_osv(id, modified, data) VALUES ($1,$2,$3)
						ON CONFLICT (id) DO UPDATE SET modified=EXCLUDED.modified, data=EXCLUDED.data, fetched_at=now()`, id, rec.Modified, []byte(raw))
				}
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
				} else {
					out[id] = rec
				}
				mu.Unlock()
			}
		}()
	}
	for _, id := range missing {
		mu.Lock()
		stop := firstErr != nil
		mu.Unlock()
		if stop || ctx.Err() != nil {
			break
		}
		jobs <- id
	}
	close(jobs)
	wg.Wait()
	if firstErr == nil && ctx.Err() != nil {
		firstErr = ctx.Err()
	}
	return out, firstErr
}

// storeMatches remplace les CVE connues de chaque paquet et marque le paquet vérifié.
func (f *feature) storeMatches(ctx context.Context, keys []PackageKey, refs [][]Ref, recs map[string]Record) error {
	return pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		for i, k := range keys {
			if _, err := tx.Exec(ctx, `DELETE FROM vuln_matches WHERE ecosystem=$1 AND name=$2 AND version=$3`, k.Ecosystem, k.Name, k.Version); err != nil {
				return err
			}
			for _, ref := range refs[i] {
				rec, ok := recs[ref.ID]
				if !ok {
					return errors.New("fiche OSV manquante : " + ref.ID)
				}
				fixed, sev := rec.Fixed(k.Ecosystem, k.Name)
				if len(sev) == 0 {
					sev = rec.Severity
				}
				score, level := Score(sev)
				var sc *float64
				if score >= 0 {
					sc = &score
				}
				for _, cve := range rec.CVEs() {
					if _, err := tx.Exec(ctx, `INSERT INTO vuln_matches(ecosystem, name, version, cve, osv_id, fixed) VALUES ($1,$2,$3,$4,$5,$6)
						ON CONFLICT (ecosystem, name, version, cve) DO UPDATE SET fixed = CASE WHEN vuln_matches.fixed='' THEN EXCLUDED.fixed ELSE vuln_matches.fixed END`,
						k.Ecosystem, k.Name, k.Version, cve, rec.ID, fixed); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, `INSERT INTO vuln_cves(cve, summary, score, severity) VALUES ($1,$2,$3,$4)
						ON CONFLICT (cve) DO UPDATE SET
							summary = CASE WHEN EXCLUDED.summary<>'' THEN EXCLUDED.summary ELSE vuln_cves.summary END,
							severity = CASE WHEN EXCLUDED.score IS NOT NULL AND (vuln_cves.score IS NULL OR EXCLUDED.score > vuln_cves.score) THEN EXCLUDED.severity
							                WHEN vuln_cves.severity='' THEN EXCLUDED.severity ELSE vuln_cves.severity END,
							score = GREATEST(vuln_cves.score, EXCLUDED.score), updated_at=now()`,
						cve, rec.Title(), sc, level); err != nil {
						return err
					}
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO vuln_pkg_checks(ecosystem, name, version) VALUES ($1,$2,$3)
				ON CONFLICT (ecosystem, name, version) DO UPDATE SET checked_at=now()`, k.Ecosystem, k.Name, k.Version); err != nil {
				return err
			}
		}
		return nil
	})
}
