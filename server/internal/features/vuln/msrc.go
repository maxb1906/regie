package vuln

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// CVE des mises à jour Windows d'après l'API publique MSRC CVRF (1.5). Le
// serveur télécharge les documents mensuels des 24 derniers mois et garde la
// table KB → CVE ; aucune donnée du parc n'est envoyée.

var msrcBase = "https://api.msrc.microsoft.com/cvrf/v3.0"

// KBCVE : CVE corrigée par un KB.
type KBCVE struct {
	KB       string
	CVE      string
	Title    string
	Score    float64 // -1 : inconnu
	Severity string  // critical | high | medium | low | ''
}

type cvrfDoc struct {
	Vulnerability []struct {
		CVE   string `json:"CVE"`
		Title struct {
			Value string `json:"Value"`
		} `json:"Title"`
		Threats []struct {
			Type        int `json:"Type"`
			Description struct {
				Value string `json:"Value"`
			} `json:"Description"`
		} `json:"Threats"`
		CVSSScoreSets []struct {
			BaseScore float64 `json:"BaseScore"`
		} `json:"CVSSScoreSets"`
		Remediations []struct {
			Type        int `json:"Type"`
			Description struct {
				Value string `json:"Value"`
			} `json:"Description"`
		} `json:"Remediations"`
	} `json:"Vulnerability"`
}

var kbNumber = regexp.MustCompile(`^\d{6,8}$`)

// msrcSeverity : gravité Microsoft → niveau Régie.
func msrcSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return "critical"
	case "important":
		return "high"
	case "moderate":
		return "medium"
	case "low":
		return "low"
	}
	return ""
}

var sevRank = map[string]int{"": 0, "low": 1, "medium": 2, "high": 3, "critical": 4}

// ParseCVRF lit un document CVRF (JSON) et renvoie les couples KB → CVE.
// Seules les corrections éditeur (Remediations de type 2) dont la description
// est un numéro de KB sont retenues.
func ParseCVRF(r io.Reader) ([]KBCVE, error) {
	var doc cvrfDoc
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, fmt.Errorf("document CVRF illisible : %w", err)
	}
	var out []KBCVE
	for _, v := range doc.Vulnerability {
		if !strings.HasPrefix(v.CVE, "CVE-") {
			continue
		}
		score := -1.0
		for _, s := range v.CVSSScoreSets {
			if s.BaseScore > score {
				score = s.BaseScore
			}
		}
		sev := ""
		for _, t := range v.Threats {
			if t.Type == 3 {
				if l := msrcSeverity(t.Description.Value); sevRank[l] > sevRank[sev] {
					sev = l
				}
			}
		}
		if sev == "" && score >= 0 {
			sev = Level(score)
		}
		seen := map[string]bool{}
		for _, rem := range v.Remediations {
			kb := strings.TrimSpace(rem.Description.Value)
			if rem.Type != 2 || !kbNumber.MatchString(kb) || seen[kb] {
				continue
			}
			seen[kb] = true
			out = append(out, KBCVE{KB: kb, CVE: v.CVE, Title: v.Title.Value, Score: score, Severity: sev})
		}
	}
	return out, nil
}

var msrcMonth = regexp.MustCompile(`^\d{4}-[A-Z][a-z]{2}$`)

func (f *feature) httpGet(ctx context.Context, url string, header map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Regie/"+f.d.Version)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s : HTTP %d", url, res.StatusCode)
	}
	return res, nil
}

// syncMSRC relit les documents mensuels des 24 derniers mois qui ont changé.
func (f *feature) syncMSRC(ctx context.Context) (int, error) {
	res, err := f.httpGet(ctx, msrcBase+"/updates", map[string]string{"Accept": "application/json"})
	if err != nil {
		return 0, err
	}
	var list struct {
		Value []struct {
			ID                 string    `json:"ID"`
			InitialReleaseDate time.Time `json:"InitialReleaseDate"`
			CurrentReleaseDate string    `json:"CurrentReleaseDate"`
		} `json:"value"`
	}
	err = json.NewDecoder(res.Body).Decode(&list)
	res.Body.Close()
	if err != nil {
		return 0, fmt.Errorf("liste MSRC illisible : %w", err)
	}
	since := time.Now().AddDate(-2, 0, 0)
	n := 0
	for _, d := range list.Value {
		if !msrcMonth.MatchString(d.ID) || d.InitialReleaseDate.Before(since) {
			continue
		}
		var cur string
		_ = f.d.DB.QueryRow(ctx, `SELECT current_release FROM vuln_msrc_docs WHERE id=$1`, d.ID).Scan(&cur)
		if cur == d.CurrentReleaseDate {
			continue
		}
		if err := f.loadMSRCDoc(ctx, d.ID, d.CurrentReleaseDate); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (f *feature) loadMSRCDoc(ctx context.Context, id, release string) error {
	res, err := f.httpGet(ctx, msrcBase+"/cvrf/"+id, map[string]string{"Accept": "application/json"})
	if err != nil {
		return err
	}
	items, err := ParseCVRF(res.Body)
	res.Body.Close()
	if err != nil {
		return fmt.Errorf("%s : %w", id, err)
	}
	return pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM vuln_kb_cves WHERE doc_id=$1`, id); err != nil {
			return err
		}
		kbs := map[string]bool{}
		cves := map[string]KBCVE{}
		for _, it := range items {
			kbs[it.KB] = true
			if _, err := tx.Exec(ctx, `INSERT INTO vuln_kb_cves(kb, cve, doc_id) VALUES ($1,$2,$3) ON CONFLICT (kb, cve) DO UPDATE SET doc_id=EXCLUDED.doc_id`, it.KB, it.CVE, id); err != nil {
				return err
			}
			cves[it.CVE] = it
		}
		for _, it := range cves {
			if err := upsertCVE(ctx, tx, it.CVE, it.Title, it.Score, it.Severity); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO vuln_msrc_docs(id, current_release, kbs) VALUES ($1,$2,$3)
			ON CONFLICT (id) DO UPDATE SET current_release=EXCLUDED.current_release, kbs=EXCLUDED.kbs, fetched_at=now()`, id, release, len(kbs))
		return err
	})
}

// upsertCVE enregistre la description et la gravité d'une CVE ; la note la plus haute l'emporte.
func upsertCVE(ctx context.Context, tx pgx.Tx, cve, summary string, score float64, level string) error {
	var sc *float64
	if score >= 0 {
		sc = &score
	}
	_, err := tx.Exec(ctx, `INSERT INTO vuln_cves(cve, summary, score, severity) VALUES ($1,$2,$3,$4)
		ON CONFLICT (cve) DO UPDATE SET
			summary = CASE WHEN vuln_cves.summary='' THEN EXCLUDED.summary ELSE vuln_cves.summary END,
			severity = CASE WHEN EXCLUDED.score IS NOT NULL AND (vuln_cves.score IS NULL OR EXCLUDED.score > vuln_cves.score) THEN EXCLUDED.severity
			                WHEN vuln_cves.severity='' THEN EXCLUDED.severity ELSE vuln_cves.severity END,
			score = GREATEST(vuln_cves.score, EXCLUDED.score), updated_at=now()`, cve, summary, sc, level)
	return err
}
