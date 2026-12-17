package vuln

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// CVE des logiciels tiers d'après l'API NVD 2.0 (1.5). Le serveur demande à
// NVD les CVE d'un produit (vendor:product) seulement : ni nom de machine, ni
// version installée. Les versions sont comparées localement ; le résultat est
// « probable » (le nom du logiciel est rapproché d'un produit par des règles).

var nvdBase = "https://services.nvd.nist.gov/rest/json/cves/2.0"

const nvdPage = 2000

// CPEMatch : critère de version vulnérable d'une CVE pour un produit.
type CPEMatch struct {
	Version   string // version exacte, ou « * » pour une plage
	StartIncl string
	StartExcl string
	EndIncl   string
	EndExcl   string
}

// segments découpe une version en blocs numériques et alphabétiques.
func segments(v string) []string {
	var out []string
	cur := ""
	kind := 0 // 1 chiffre, 2 lettre
	flush := func() {
		if cur != "" {
			out = append(out, cur)
		}
		cur = ""
	}
	for _, r := range strings.ToLower(strings.TrimSpace(v)) {
		k := 0
		switch {
		case unicode.IsDigit(r):
			k = 1
		case unicode.IsLetter(r):
			k = 2
		}
		if k == 0 {
			flush()
			kind = 0
			continue
		}
		if k != kind {
			flush()
		}
		kind = k
		cur += string(r)
	}
	flush()
	return out
}

// CompareVersions compare deux versions : -1, 0 ou 1. Les blocs numériques
// sont comparés comme des nombres (« 4.10 » > « 4.9 »), un bloc manquant vaut
// 0 (« 1.2 » = « 1.2.0 ») et un suffixe alphabétique (« 1.2beta ») précède la
// version finale.
func CompareVersions(a, b string) int {
	sa, sb := segments(a), segments(b)
	n := max(len(sa), len(sb))
	for i := 0; i < n; i++ {
		x, y := "0", "0"
		if i < len(sa) {
			x = sa[i]
		}
		if i < len(sb) {
			y = sb[i]
		}
		dx, dy := isDigits(x), isDigits(y)
		switch {
		case dx && dy:
			if c := compareNum(x, y); c != 0 {
				return c
			}
		case dx: // nombre contre lettres : « 1.0 » > « 1.0rc1 »
			return -letterVsNumber(y, i >= len(sa))
		case dy:
			return letterVsNumber(x, i >= len(sb))
		default:
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		}
	}
	return 0
}

var preRelease = map[string]bool{"a": true, "alpha": true, "b": true, "beta": true, "c": true, "rc": true, "pre": true, "preview": true, "dev": true, "snapshot": true}

// letterVsNumber : bloc alphabétique face à un bloc numérique. Une étiquette
// de préversion (« rc », « beta »…) précède toujours ; un autre suffixe
// (« 2.47.1.windows.1 ») suit la version sans suffixe mais précède un bloc
// numérique réel.
func letterVsNumber(letters string, padding bool) int {
	if preRelease[letters] || !padding {
		return -1
	}
	return 1
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// compareNum compare deux nombres écrits en chiffres, de longueur quelconque.
func compareNum(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// MatchCPE : la version installée est-elle couverte par le critère ?
func MatchCPE(m CPEMatch, version string) bool {
	version = strings.TrimSpace(version)
	if version == "" {
		return false
	}
	if m.Version != "*" && m.Version != "" {
		if m.Version == "-" {
			return false
		}
		return CompareVersions(version, m.Version) == 0
	}
	if m.StartIncl != "" && CompareVersions(version, m.StartIncl) < 0 {
		return false
	}
	if m.StartExcl != "" && CompareVersions(version, m.StartExcl) <= 0 {
		return false
	}
	if m.EndIncl != "" && CompareVersions(version, m.EndIncl) > 0 {
		return false
	}
	if m.EndExcl != "" && CompareVersions(version, m.EndExcl) >= 0 {
		return false
	}
	// Une plage sans aucune borne (« toutes les versions ») n'est pas retenue :
	// trop de faux positifs sur des fiches anciennes ou incomplètes.
	return m.StartIncl != "" || m.StartExcl != "" || m.EndIncl != "" || m.EndExcl != ""
}

type nvdResponse struct {
	ResultsPerPage  int `json:"resultsPerPage"`
	StartIndex      int `json:"startIndex"`
	TotalResults    int `json:"totalResults"`
	Vulnerabilities []struct {
		CVE struct {
			ID           string `json:"id"`
			VulnStatus   string `json:"vulnStatus"`
			Descriptions []struct {
				Lang  string `json:"lang"`
				Value string `json:"value"`
			} `json:"descriptions"`
			Metrics map[string][]struct {
				Type     string `json:"type"`
				CVSSData struct {
					BaseScore float64 `json:"baseScore"`
				} `json:"cvssData"`
			} `json:"metrics"`
			Configurations []struct {
				Nodes []struct {
					Negate   bool `json:"negate"`
					CPEMatch []struct {
						Vulnerable bool   `json:"vulnerable"`
						Criteria   string `json:"criteria"`
						StartIncl  string `json:"versionStartIncluding"`
						StartExcl  string `json:"versionStartExcluding"`
						EndIncl    string `json:"versionEndIncluding"`
						EndExcl    string `json:"versionEndExcluding"`
					} `json:"cpeMatch"`
				} `json:"nodes"`
			} `json:"configurations"`
		} `json:"cve"`
	} `json:"vulnerabilities"`
}

// NVDCVE : CVE d'un produit avec ses critères de version.
type NVDCVE struct {
	CVE     string
	Summary string
	Score   float64
	Matches []CPEMatch
}

// parseNVD lit une page de résultats et garde, pour chaque CVE, les critères
// vulnérables du produit vendor:product demandé.
func parseNVD(r io.Reader, cpe string) ([]NVDCVE, int, error) {
	var res nvdResponse
	if err := json.NewDecoder(r).Decode(&res); err != nil {
		return nil, 0, fmt.Errorf("réponse NVD illisible : %w", err)
	}
	prefix := "cpe:2.3:a:" + cpe + ":"
	var out []NVDCVE
	for _, v := range res.Vulnerabilities {
		c := v.CVE
		if c.VulnStatus == "Rejected" {
			continue
		}
		x := NVDCVE{CVE: c.ID, Score: -1}
		for _, d := range c.Descriptions {
			if d.Lang == "en" {
				x.Summary = d.Value
			}
		}
		for _, key := range []string{"cvssMetricV40", "cvssMetricV31", "cvssMetricV30", "cvssMetricV2"} {
			for _, m := range c.Metrics[key] {
				if m.CVSSData.BaseScore > x.Score {
					x.Score = m.CVSSData.BaseScore
				}
			}
			if x.Score >= 0 {
				break
			}
		}
		for _, conf := range c.Configurations {
			for _, n := range conf.Nodes {
				if n.Negate {
					continue
				}
				for _, m := range n.CPEMatch {
					if !m.Vulnerable || !strings.HasPrefix(m.Criteria, prefix) {
						continue
					}
					parts := strings.Split(m.Criteria, ":")
					if len(parts) < 7 {
						continue
					}
					ver, upd := parts[5], parts[6]
					if upd != "*" && upd != "-" { // version préliminaire (beta, rc…)
						continue
					}
					x.Matches = append(x.Matches, CPEMatch{Version: ver, StartIncl: m.StartIncl, StartExcl: m.StartExcl, EndIncl: m.EndIncl, EndExcl: m.EndExcl})
				}
			}
		}
		if len(x.Matches) > 0 {
			out = append(out, x)
		}
	}
	return out, res.TotalResults, nil
}

// syncNVDProduct charge les CVE d'un produit : tout au premier passage, puis
// seulement les fiches modifiées depuis la dernière synchronisation (≤ 120 jours).
func (f *feature) syncNVDProduct(ctx context.Context, cpe, apiKey string, last *time.Time, pause time.Duration) (int, error) {
	q := url.Values{"virtualMatchString": {"cpe:2.3:a:" + cpe}, "resultsPerPage": {strconv.Itoa(nvdPage)}}
	now := time.Now().UTC()
	if last != nil && now.Sub(*last) < 119*24*time.Hour {
		q.Set("lastModStartDate", last.UTC().Add(-time.Hour).Format("2006-01-02T15:04:05.000Z"))
		q.Set("lastModEndDate", now.Format("2006-01-02T15:04:05.000Z"))
	}
	hdr := map[string]string{}
	if apiKey != "" {
		hdr["apiKey"] = apiKey
	}
	var all []NVDCVE
	for start := 0; ; {
		q.Set("startIndex", strconv.Itoa(start))
		res, err := f.httpGet(ctx, nvdBase+"?"+q.Encode(), hdr)
		if err != nil {
			return 0, err
		}
		items, total, err := parseNVD(res.Body, cpe)
		res.Body.Close()
		if err != nil {
			return 0, err
		}
		all = append(all, items...)
		start += nvdPage
		if start >= total {
			break
		}
		select { // débit public de NVD : 5 requêtes par 30 s sans clé
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(pause):
		}
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if last == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM vuln_nvd_matches WHERE cpe=$1`, cpe); err != nil {
				return err
			}
		}
		for _, c := range all {
			if last != nil {
				if _, err := tx.Exec(ctx, `DELETE FROM vuln_nvd_matches WHERE cpe=$1 AND cve=$2`, cpe, c.CVE); err != nil {
					return err
				}
			}
			for _, m := range c.Matches {
				if _, err := tx.Exec(ctx, `INSERT INTO vuln_nvd_matches(cpe, cve, version, start_incl, start_excl, end_incl, end_excl) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
					cpe, c.CVE, m.Version, m.StartIncl, m.StartExcl, m.EndIncl, m.EndExcl); err != nil {
					return err
				}
			}
			level := ""
			if c.Score >= 0 {
				level = Level(c.Score)
			}
			if err := upsertCVE(ctx, tx, c.CVE, c.Summary, c.Score, level); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO vuln_nvd_products(cpe, synced_at, cves, last_error) VALUES ($1, $2, (SELECT count(DISTINCT cve) FROM vuln_nvd_matches WHERE cpe=$1), '')
			ON CONFLICT (cpe) DO UPDATE SET synced_at=EXCLUDED.synced_at, cves=EXCLUDED.cves, last_error=''`, cpe, now)
		return err
	})
	return len(all), err
}
