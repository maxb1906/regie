package vuln

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Faux OSV : chaque paquet « big » a 3 fiches réparties sur 3 pages.
func TestQueryBatchPagination(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/querybatch" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		calls++
		var in struct{ Queries []osvQuery }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		type res struct {
			Vulns         []Ref  `json:"vulns"`
			NextPageToken string `json:"next_page_token,omitempty"`
		}
		out := []res{}
		for _, q := range in.Queries {
			switch {
			case q.Package.Name != "big":
				out = append(out, res{})
			case q.PageToken == "":
				out = append(out, res{Vulns: []Ref{{ID: "V-1"}}, NextPageToken: "p2"})
			case q.PageToken == "p2":
				out = append(out, res{Vulns: []Ref{{ID: "V-2"}}, NextPageToken: "p3"})
			default:
				out = append(out, res{Vulns: []Ref{{ID: "V-3"}}})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": out})
	}))
	defer srv.Close()
	old := osvBase
	osvBase = srv.URL
	defer func() { osvBase = old }()

	keys := []PackageKey{}
	for i := range batchSize + 2 {
		name := fmt.Sprintf("p%d", i)
		if i == 1 || i == batchSize+1 {
			name = "big"
		}
		keys = append(keys, PackageKey{"Debian:13", name, "1"})
	}
	got, err := newClient("test").QueryBatch(context.Background(), keys)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(keys) {
		t.Fatalf("%d résultats pour %d paquets", len(got), len(keys))
	}
	for _, i := range []int{1, batchSize + 1} {
		if len(got[i]) != 3 || got[i][2].ID != "V-3" {
			t.Errorf("paquet %d : %v", i, got[i])
		}
	}
	if len(got[0]) != 0 {
		t.Errorf("paquet 0 : %v", got[0])
	}
	// 2 lots, chacun avec 2 pages supplémentaires.
	if calls != 6 {
		t.Errorf("%d appels, attendu 6", calls)
	}
}

func TestQueryBatchHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "quota", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	old := osvBase
	osvBase = srv.URL
	defer func() { osvBase = old }()
	if _, err := newClient("test").QueryBatch(context.Background(), []PackageKey{{"Debian:13", "a", "1"}}); err == nil {
		t.Fatal("erreur attendue")
	}
}
