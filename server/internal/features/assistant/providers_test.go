package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type seen struct {
	path   string
	header http.Header
	body   map[string]any
}

func fake(t *testing.T, status int, reply string, got *seen) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path = r.URL.Path
		got.header = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got.body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return srv
}

var prompt = Prompt{System: "Tu es un assistant.", User: "Résume ce ticket."}

func TestProviders(t *testing.T) {
	ctx := context.Background()

	t.Run("ollama", func(t *testing.T) {
		var got seen
		srv := fake(t, 200, `{"message":{"role":"assistant","content":"  Résumé Ollama \n"},"done":true}`, &got)
		out, err := Complete(ctx, Config{Provider: ProviderOllama, URL: srv.URL, Model: "llama3.1"}, prompt)
		if err != nil || out != "Résumé Ollama" {
			t.Fatalf("out=%q err=%v", out, err)
		}
		if got.path != "/api/chat" || got.body["model"] != "llama3.1" || got.body["stream"] != false {
			t.Fatalf("requête inattendue : %s %v", got.path, got.body)
		}
		msgs := got.body["messages"].([]any)
		if len(msgs) != 2 || msgs[0].(map[string]any)["role"] != "system" {
			t.Fatalf("messages : %v", msgs)
		}
	})

	t.Run("openai", func(t *testing.T) {
		var got seen
		srv := fake(t, 200, `{"choices":[{"message":{"role":"assistant","content":"Résumé OpenAI"},"finish_reason":"stop"}]}`, &got)
		out, err := Complete(ctx, Config{Provider: ProviderOpenAI, URL: srv.URL + "/v1", Model: "gpt-x", Key: "sk-test"}, prompt)
		if err != nil || out != "Résumé OpenAI" {
			t.Fatalf("out=%q err=%v", out, err)
		}
		if got.path != "/v1/chat/completions" || got.header.Get("Authorization") != "Bearer sk-test" {
			t.Fatalf("requête inattendue : %s %v", got.path, got.header)
		}
		if _, ok := got.body["max_completion_tokens"]; !ok {
			t.Fatalf("max_completion_tokens absent : %v", got.body)
		}
	})

	t.Run("compatible sans clé", func(t *testing.T) {
		var got seen
		srv := fake(t, 200, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`, &got)
		if _, err := Complete(ctx, Config{Provider: ProviderCompat, URL: srv.URL, Model: "local"}, prompt); err != nil {
			t.Fatal(err)
		}
		if got.header.Get("Authorization") != "" {
			t.Fatal("aucune clé ne doit être envoyée")
		}
	})

	t.Run("anthropic", func(t *testing.T) {
		var got seen
		srv := fake(t, 200, `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5",
			"content":[{"type":"thinking","thinking":"","signature":"x"},{"type":"text","text":"Résumé Claude"}],
			"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":4}}`, &got)
		out, err := Complete(ctx, Config{Provider: ProviderAnthropic, URL: srv.URL, Key: "sk-ant-test"}, prompt)
		if err != nil || out != "Résumé Claude" {
			t.Fatalf("out=%q err=%v", out, err)
		}
		if got.path != "/v1/messages" || (got.header.Get("X-Api-Key") != "sk-ant-test" && got.header.Get("Authorization") != "Bearer sk-ant-test") || got.header.Get("Anthropic-Version") == "" {
			t.Fatalf("requête inattendue : %s %v", got.path, got.header)
		}
		if got.body["model"] != "claude-opus-5-5" || got.body["fallbacks"] != "default" ||
			!strings.Contains(got.header.Get("Anthropic-Beta"), "server-side-fallback") {
			t.Fatalf("modèle ou repli : %v %v", got.body, got.header)
		}
		if _, ok := got.body["thinking"]; ok {
			t.Fatal("thinking ne doit pas être envoyé")
		}
	})

	t.Run("anthropic refus", func(t *testing.T) {
		var got seen
		srv := fake(t, 200, `{"id":"msg_2","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[],
			"stop_reason":"refusal","usage":{"input_tokens":3,"output_tokens":0}}`, &got)
		_, err := Complete(ctx, Config{Provider: ProviderAnthropic, URL: srv.URL, Key: "k", Model: "claude-haiku-5-5"}, prompt)
		if err == nil || !strings.Contains(err.Error(), "refusé") {
			t.Fatalf("refus attendu : %v", err)
		}
		if _, ok := got.body["fallbacks"]; ok {
			t.Fatal("pas de repli pour Haiku")
		}
	})

	t.Run("clé refusée", func(t *testing.T) {
		var got seen
		srv := fake(t, 401, `{"error":{"message":"bad key sk-secret"}}`, &got)
		_, err := Complete(ctx, Config{Provider: ProviderOpenAI, URL: srv.URL, Model: "m", Key: "sk-secret"}, prompt)
		if err == nil || !strings.Contains(err.Error(), "clé") || strings.Contains(err.Error(), "sk-secret") {
			t.Fatalf("erreur : %v", err)
		}
	})

	t.Run("adresse invalide", func(t *testing.T) {
		if _, err := Complete(ctx, Config{Provider: ProviderOllama, URL: "file:///etc", Model: "m"}, prompt); err == nil {
			t.Fatal("adresse file:// acceptée")
		}
	})
}

func TestCleanScript(t *testing.T) {
	in := "Voici le script :\n```powershell\nGet-Service\n```\nBonne journée"
	if got := CleanScript(in); got != "Get-Service" {
		t.Fatalf("got %q", got)
	}
	if got := CleanScript("echo ok"); got != "echo ok" {
		t.Fatalf("got %q", got)
	}
}

func TestMatchCategory(t *testing.T) {
	cats := []string{"Matériel", "Réseau", "Accès et comptes"}
	for in, want := range map[string]string{"réseau": "Réseau", "Catégorie : Accès et comptes.": "Accès et comptes", "Cuisine": ""} {
		if got := MatchCategory(in, cats); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}
