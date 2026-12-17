package vuln

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// osvBase : adresse de l'API OSV (remplacée dans les tests).
var osvBase = "https://api.osv.dev"

// batchSize : requêtes par appel à /v1/querybatch.
const batchSize = 500

type osvClient struct {
	http *http.Client
	ua   string
}

func newClient(version string) *osvClient {
	return &osvClient{http: &http.Client{Timeout: 90 * time.Second}, ua: "Regie/" + version}
}

// Ref : fiche OSV touchant un paquet (identifiant et date de modification).
type Ref struct {
	ID       string `json:"id"`
	Modified string `json:"modified"`
}

func (c *osvClient) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, osvBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return fmt.Errorf("OSV %s : HTTP %d %s", path, res.StatusCode, bytes.TrimSpace(msg))
	}
	return json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(out)
}

type osvQuery struct {
	Package struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	} `json:"package"`
	Version   string `json:"version"`
	PageToken string `json:"page_token,omitempty"`
}

// QueryBatch : fiches touchant chaque paquet (même ordre que keys), pages suivies.
func (c *osvClient) QueryBatch(ctx context.Context, keys []PackageKey) ([][]Ref, error) {
	out := make([][]Ref, len(keys))
	for start := 0; start < len(keys); start += batchSize {
		end := min(start+batchSize, len(keys))
		idx := make([]int, 0, end-start)
		qs := make([]osvQuery, 0, end-start)
		for i := start; i < end; i++ {
			var q osvQuery
			q.Package.Name, q.Package.Ecosystem, q.Version = keys[i].Name, keys[i].Ecosystem, keys[i].Version
			idx = append(idx, i)
			qs = append(qs, q)
		}
		for round := 0; len(qs) > 0; round++ {
			if round > 50 {
				return nil, fmt.Errorf("OSV : pagination interrompue (trop de pages)")
			}
			var res struct {
				Results []struct {
					Vulns         []Ref  `json:"vulns"`
					NextPageToken string `json:"next_page_token"`
				} `json:"results"`
			}
			if err := c.do(ctx, http.MethodPost, "/v1/querybatch", map[string]any{"queries": qs}, &res); err != nil {
				return nil, err
			}
			if len(res.Results) != len(qs) {
				return nil, fmt.Errorf("OSV : %d réponses pour %d requêtes", len(res.Results), len(qs))
			}
			var nidx []int
			var nqs []osvQuery
			for j, r := range res.Results {
				out[idx[j]] = append(out[idx[j]], r.Vulns...)
				if r.NextPageToken != "" {
					q := qs[j]
					q.PageToken = r.NextPageToken
					nidx = append(nidx, idx[j])
					nqs = append(nqs, q)
				}
			}
			idx, qs = nidx, nqs
		}
	}
	return out, nil
}

// Get : fiche complète (brute, pour le cache).
func (c *osvClient) Get(ctx context.Context, id string) (json.RawMessage, error) {
	var raw json.RawMessage
	err := c.do(ctx, http.MethodGet, "/v1/vulns/"+url.PathEscape(id), nil, &raw)
	return raw, err
}
