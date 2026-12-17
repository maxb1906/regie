package vuln

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Priorisation (1.5) : catalogue CISA des vulnérabilités exploitées (KEV) et
// probabilité d'exploitation EPSS (FIRST). Les deux fichiers sont téléchargés
// en entier une fois par jour : aucune CVE du parc n'est envoyée.

var (
	kevURL  = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"
	epssURL = "https://epss.empiricalsecurity.com/epss_scores-current.csv.gz"
)

// EPSSThreshold : probabilité d'exploitation à partir de laquelle une CVE passe devant.
const EPSSThreshold = 0.10

// CVEPriority : éléments de priorité d'une CVE.
type CVEPriority struct {
	KEV   bool
	EPSS  float64 // 0..1, -1 inconnu
	Score float64 // CVSS, -1 inconnu
}

// Priority : rang de traitement, le plus grand d'abord. Une CVE du catalogue
// KEV passe avant une CVE à EPSS ≥ 10 %, qui passe avant les autres ; à
// égalité, le score CVSS départage.
func Priority(c CVEPriority) int {
	tier := 0
	switch {
	case c.KEV:
		tier = 2
	case c.EPSS >= EPSSThreshold:
		tier = 1
	}
	return tier*1000 + int(max(c.Score, 0)*10)
}

// prioritySQL : expression de tri équivalente (k = vuln_kev, e = vuln_epss, c = vuln_cves).
const prioritySQL = `(CASE WHEN k.cve IS NOT NULL THEN 2 WHEN coalesce(e.epss,0) >= 0.10 THEN 1 ELSE 0 END) DESC, c.score DESC NULLS LAST`

func (f *feature) syncKEV(ctx context.Context) (int, error) {
	res, err := f.httpGet(ctx, kevURL, nil)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	var doc struct {
		Vulnerabilities []struct {
			CVE        string `json:"cveID"`
			Name       string `json:"vulnerabilityName"`
			DateAdded  string `json:"dateAdded"`
			DueDate    string `json:"dueDate"`
			Ransomware string `json:"knownRansomwareCampaignUse"`
		} `json:"vulnerabilities"`
	}
	if err := json.NewDecoder(res.Body).Decode(&doc); err != nil {
		return 0, fmt.Errorf("catalogue KEV illisible : %w", err)
	}
	if len(doc.Vulnerabilities) < 100 {
		return 0, errors.New("catalogue KEV incomplet")
	}
	date := func(s string) *time.Time {
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			return nil
		}
		return &t
	}
	err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM vuln_kev`); err != nil {
			return err
		}
		rows := make([][]any, 0, len(doc.Vulnerabilities))
		seen := map[string]bool{}
		for _, v := range doc.Vulnerabilities {
			if !strings.HasPrefix(v.CVE, "CVE-") || seen[v.CVE] {
				continue
			}
			seen[v.CVE] = true
			rows = append(rows, []any{v.CVE, v.Name, date(v.DateAdded), date(v.DueDate), strings.EqualFold(v.Ransomware, "Known")})
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"vuln_kev"}, []string{"cve", "name", "date_added", "due_date", "ransomware"}, pgx.CopyFromRows(rows))
		return err
	})
	return len(doc.Vulnerabilities), err
}

// ParseEPSS lit le fichier CSV d'EPSS (une ligne de commentaire, puis cve,epss,percentile).
func ParseEPSS(r io.Reader, each func(cve string, epss, pct float64) error) error {
	cr := csv.NewReader(r)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	header := true
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("fichier EPSS illisible : %w", err)
		}
		if header {
			header = false
			if len(rec) > 0 && rec[0] == "cve" {
				continue
			}
		}
		if len(rec) < 3 || !strings.HasPrefix(rec[0], "CVE-") {
			continue
		}
		e, err1 := strconv.ParseFloat(rec[1], 64)
		p, err2 := strconv.ParseFloat(rec[2], 64)
		if err1 != nil || err2 != nil {
			continue
		}
		if err := each(rec[0], e, p); err != nil {
			return err
		}
	}
}

func (f *feature) syncEPSS(ctx context.Context) (int, error) {
	res, err := f.httpGet(ctx, epssURL, nil)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	gz, err := gzip.NewReader(res.Body)
	if err != nil {
		return 0, fmt.Errorf("fichier EPSS : %w", err)
	}
	var rows [][]any
	if err := ParseEPSS(gz, func(cve string, e, p float64) error {
		rows = append(rows, []any{cve, float32(e), float32(p)})
		return nil
	}); err != nil {
		return 0, err
	}
	if len(rows) < 1000 {
		return 0, errors.New("fichier EPSS incomplet")
	}
	err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM vuln_epss`); err != nil {
			return err
		}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"vuln_epss"}, []string{"cve", "epss", "percentile"}, pgx.CopyFromRows(rows))
		return err
	})
	return len(rows), err
}
