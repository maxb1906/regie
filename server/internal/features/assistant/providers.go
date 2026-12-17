package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/maxb1906/regie/server/internal/core"
)

// Fournisseurs pris en charge.
const (
	ProviderOllama    = "ollama"
	ProviderAnthropic = "anthropic"
	ProviderOpenAI    = "openai"
	ProviderCompat    = "openai_compat"
)

// Providers : libellés affichés et modèle proposé par défaut.
var Providers = map[string]struct{ Label, DefaultURL, DefaultModel string }{
	ProviderOllama:    {"Ollama (local)", "http://localhost:11434", "llama3.1"},
	ProviderAnthropic: {"Anthropic (Claude)", "", "claude-opus-5-5"},
	ProviderOpenAI:    {"OpenAI", "https://api.openai.com/v1", ""},
	ProviderCompat:    {"Compatible OpenAI", "", ""},
}

// Config : fournisseur choisi par l'administrateur (clé déjà déchiffrée).
type Config struct {
	Provider string
	URL      string
	Model    string
	Key      string
}

// Prompt : consigne système et contenu envoyé.
type Prompt struct {
	System string
	User   string
}

// Timeout : durée maximale d'un appel (les modèles qui réfléchissent peuvent être lents).
var Timeout = 4 * time.Minute

const maxTokens = 16000

// Complete envoie la demande au fournisseur et renvoie le texte de la réponse.
func Complete(ctx context.Context, c Config, p Prompt) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	var (
		out string
		err error
	)
	switch c.Provider {
	case ProviderOllama:
		out, err = ollama(ctx, c, p)
	case ProviderAnthropic:
		out, err = claude(ctx, c, p)
	case ProviderOpenAI, ProviderCompat:
		out, err = openAI(ctx, c, p)
	default:
		return "", fmt.Errorf("fournisseur inconnu : %q", c.Provider)
	}
	if err != nil {
		return "", err
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return "", errors.New("réponse vide du fournisseur")
	}
	return out, nil
}

// ---------- Anthropic (SDK officiel) ----------

// fallbackModels : modèles qui acceptent le repli côté serveur en cas de refus.
var fallbackModels = []string{"claude-opus-5", "claude-sonnet-5-5", "claude-fable-5"}

func supportsFallback(model string) bool {
	for _, p := range fallbackModels {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}

func claude(ctx context.Context, c Config, p Prompt) (string, error) {
	if c.Key == "" {
		return "", errors.New("clé d'API Anthropic manquante")
	}
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(c.Key),
		option.WithMaxRetries(2),
	}
	if c.URL != "" {
		opts = append(opts, option.WithBaseURL(c.URL))
	}
	client := anthropic.NewClient(opts...)
	model := c.Model
	if model == "" {
		model = Providers[ProviderAnthropic].DefaultModel
	}
	params := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: maxTokens,
		Messages:  []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(p.User))},
	}
	if p.System != "" {
		params.System = []anthropic.BetaTextBlockParam{{Text: p.System}}
	}
	if supportsFallback(model) {
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
	}
	msg, err := client.Beta.Messages.New(ctx, params)
	if err != nil {
		var apierr *anthropic.Error
		if errors.As(err, &apierr) {
			switch apierr.StatusCode {
			case 401, 403:
				return "", errors.New("Anthropic : clé d'API refusée")
			case 404:
				return "", fmt.Errorf("Anthropic : modèle %q inconnu", model)
			case 429:
				return "", errors.New("Anthropic : limite de débit atteinte, réessayez plus tard")
			case 402:
				return "", errors.New("Anthropic : crédit insuffisant sur le compte")
			default:
				return "", fmt.Errorf("Anthropic : erreur %d", apierr.StatusCode)
			}
		}
		return "", fmt.Errorf("Anthropic injoignable : %s", short(err))
	}
	if msg.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("le modèle a refusé de répondre à cette demande")
	}
	var b strings.Builder
	for _, block := range msg.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String(), nil
}

// ---------- Ollama ----------

type chatMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func messages(p Prompt) []chatMsg {
	m := []chatMsg{}
	if p.System != "" {
		m = append(m, chatMsg{"system", p.System})
	}
	return append(m, chatMsg{"user", p.User})
}

func ollama(ctx context.Context, c Config, p Prompt) (string, error) {
	base := c.URL
	if base == "" {
		base = Providers[ProviderOllama].DefaultURL
	}
	if c.Model == "" {
		return "", errors.New("Ollama : modèle non renseigné")
	}
	var out struct {
		Message chatMsg `json:"message"`
		Error   string  `json:"error"`
	}
	body := map[string]any{"model": c.Model, "messages": messages(p), "stream": false}
	if err := postJSON(ctx, "Ollama", strings.TrimRight(base, "/")+"/api/chat", nil, body, &out); err != nil {
		return "", err
	}
	if out.Error != "" {
		return "", fmt.Errorf("Ollama : %s", out.Error)
	}
	return out.Message.Content, nil
}

// ---------- OpenAI et compatibles ----------

func openAI(ctx context.Context, c Config, p Prompt) (string, error) {
	name := "OpenAI"
	base := c.URL
	if c.Provider == ProviderOpenAI && base == "" {
		base = Providers[ProviderOpenAI].DefaultURL
	}
	if c.Provider == ProviderCompat {
		name = "Serveur compatible OpenAI"
		if base == "" {
			return "", errors.New("adresse du serveur compatible OpenAI manquante")
		}
	}
	if c.Model == "" {
		return "", fmt.Errorf("%s : modèle non renseigné", name)
	}
	if c.Provider == ProviderOpenAI && c.Key == "" {
		return "", errors.New("clé d'API OpenAI manquante")
	}
	body := map[string]any{"model": c.Model, "messages": messages(p)}
	if c.Provider == ProviderOpenAI {
		body["max_completion_tokens"] = maxTokens
	} else {
		body["max_tokens"] = 4096
	}
	hdr := map[string]string{}
	if c.Key != "" {
		hdr["Authorization"] = "Bearer " + c.Key
	}
	var out struct {
		Choices []struct {
			Message      chatMsg `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := postJSON(ctx, name, strings.TrimRight(base, "/")+"/chat/completions", hdr, body, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("%s : aucune réponse", name)
	}
	if out.Choices[0].FinishReason == "content_filter" {
		return "", errors.New("le modèle a refusé de répondre à cette demande")
	}
	return out.Choices[0].Message.Content, nil
}

// ---------- HTTP commun ----------

var httpClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func postJSON(ctx context.Context, name, endpoint string, hdr map[string]string, body, out any) error {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s : adresse invalide", name)
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s injoignable : %s", name, short(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("%s : lecture de la réponse : %s", name, short(err))
	}
	switch {
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		return fmt.Errorf("%s : clé d'API refusée", name)
	case resp.StatusCode == 404:
		return fmt.Errorf("%s : modèle ou adresse introuvable", name)
	case resp.StatusCode == 429:
		return fmt.Errorf("%s : limite de débit atteinte, réessayez plus tard", name)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%s : erreur %d %s", name, resp.StatusCode, apiMessage(data))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s : réponse illisible", name)
	}
	return nil
}

// apiMessage extrait le message d'erreur d'une réponse JSON (sans la recopier entière).
func apiMessage(data []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil {
		switch v := e.Error.(type) {
		case string:
			return trunc(v, 160)
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				return trunc(m, 160)
			}
		}
	}
	return ""
}

func short(err error) string { return core.ShortNetError(err) }

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
