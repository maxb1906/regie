package monitoring

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"strings"
	"time"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
)

// Notification : message d'alerte.
type Notification struct {
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Severity  string    `json:"severity"` // info | warning | critical
	Machine   string    `json:"machine,omitempty"`
	MachineID string    `json:"machine_id,omitempty"`
	State     string    `json:"state"` // open | resolved
	URL       string    `json:"url,omitempty"`
	Time      time.Time `json:"time"`
}

// ChannelConfig : configuration d'un canal (stockée chiffrée).
type ChannelConfig struct {
	URL        string   `json:"url,omitempty"`
	Token      string   `json:"token,omitempty"`
	Recipients []string `json:"recipients,omitempty"`
	From       string   `json:"-"` // expéditeur propre (file de tickets), sinon celui du serveur SMTP
}

// SMTPSettings : serveur d'envoi des e-mails.
type SMTPSettings struct {
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"` // chiffré en base (password_enc)
	PasswordEnc []byte `json:"password_enc,omitempty"`
	From        string `json:"from"`
	Security    string `json:"security"` // starttls | tls | none
}

// Notifier envoie les notifications vers les canaux configurés.
type Notifier struct {
	d      *deps.Deps
	client *http.Client
}

func newNotifier(d *deps.Deps) *Notifier {
	return &Notifier{d: d, client: &http.Client{Timeout: 15 * time.Second}}
}

// SendToChannels envoie à une liste de canaux (erreurs journalisées).
func (n *Notifier) SendToChannels(ctx context.Context, ids []string, msg Notification) {
	if len(ids) == 0 {
		return
	}
	rows, err := n.d.DB.Query(ctx, `SELECT id::text, name, kind, config_enc FROM alert_channels WHERE enabled AND id::text = ANY($1::text[])`, ids)
	if err != nil {
		return
	}
	type ch struct {
		id, name, kind string
		enc            []byte
	}
	var list []ch
	for rows.Next() {
		var c ch
		if rows.Scan(&c.id, &c.name, &c.kind, &c.enc) == nil {
			list = append(list, c)
		}
	}
	rows.Close()
	for _, c := range list {
		var cfg ChannelConfig
		if err := n.d.Secrets.OpenJSON(c.enc, &cfg); err != nil {
			continue
		}
		if err := n.Send(ctx, c.kind, cfg, msg); err != nil {
			n.d.Log.Warn("notification non envoyée", "canal", c.name, "err", err)
		}
	}
}

// Send envoie une notification sur un canal.
func (n *Notifier) Send(ctx context.Context, kind string, cfg ChannelConfig, msg Notification) error {
	if msg.Time.IsZero() {
		msg.Time = time.Now()
	}
	prefix := map[string]string{"critical": "🔴", "warning": "🟠", "info": "🔵"}[msg.Severity]
	if msg.State == "resolved" {
		prefix = "✅"
	}
	title := strings.TrimSpace(prefix + " " + msg.Title)
	switch kind {
	case "email":
		return n.sendEmail(ctx, cfg.From, cfg.Recipients, title, msg)
	case "teams":
		color := map[string]string{"critical": "D13438", "warning": "FFAA44", "info": "0078D4"}[msg.Severity]
		if msg.State == "resolved" {
			color = "107C10"
		}
		body := map[string]any{
			"@type": "MessageCard", "@context": "https://schema.org/extensions",
			"summary": title, "themeColor": color, "title": title,
			"text": strings.ReplaceAll(msg.Message, "\n", "<br>"),
		}
		if msg.URL != "" {
			body["potentialAction"] = []any{map[string]any{"@type": "OpenUri", "name": "Ouvrir dans Régie", "targets": []any{map[string]string{"os": "default", "uri": msg.URL}}}}
		}
		return n.postJSON(ctx, cfg.URL, cfg.Token, body)
	case "ntfy":
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, strings.NewReader(msg.Message))
		if err != nil {
			return err
		}
		req.Header.Set("Title", asciiHeader(title))
		req.Header.Set("Priority", map[string]string{"critical": "urgent", "warning": "high", "info": "default"}[msg.Severity])
		req.Header.Set("Tags", map[bool]string{true: "white_check_mark", false: "warning"}[msg.State == "resolved"])
		if msg.URL != "" {
			req.Header.Set("Click", msg.URL)
		}
		if cfg.Token != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Token)
		}
		return n.do(req)
	case "homeassistant", "webhook":
		return n.postJSON(ctx, cfg.URL, cfg.Token, msg)
	default:
		return fmt.Errorf("type de canal inconnu : %s", kind)
	}
}

// asciiHeader : les en-têtes HTTP doivent rester en ASCII (ntfy accepte aussi l'encodage RFC 2047).
func asciiHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + b64(s) + "?="
		}
	}
	return s
}

func (n *Notifier) postJSON(ctx context.Context, url, token string, v any) error {
	if url == "" {
		return fmt.Errorf("URL manquante")
	}
	b, _ := json.Marshal(v)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return n.do(req)
}

func (n *Notifier) do(req *http.Request) error {
	resp, err := n.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("HTTP %d : %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (n *Notifier) smtpSettings(ctx context.Context) (SMTPSettings, error) {
	var s SMTPSettings
	found, err := core.GetSetting(ctx, n.d.DB, "smtp", &s)
	if err != nil {
		return s, err
	}
	if !found || s.Host == "" {
		return s, fmt.Errorf("serveur SMTP non configuré (Paramètres > E-mail)")
	}
	if len(s.PasswordEnc) > 0 {
		if p, err := n.d.Secrets.Open(s.PasswordEnc); err == nil {
			s.Password = string(p)
		}
	}
	return s, nil
}

func (n *Notifier) sendEmail(ctx context.Context, from string, to []string, subject string, msg Notification) error {
	if len(to) == 0 {
		return fmt.Errorf("aucun destinataire")
	}
	s, err := n.smtpSettings(ctx)
	if err != nil {
		return err
	}
	if s.Port == 0 {
		s.Port = 587
	}
	if from != "" {
		s.From = from
	}
	var body strings.Builder
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\nDate: %s\r\n\r\n",
		s.From, strings.Join(to, ", "), b64(subject), time.Now().Format(time.RFC1123Z))
	body.WriteString(msg.Message)
	if msg.Machine != "" {
		body.WriteString("\r\n\r\nMachine : " + msg.Machine)
	}
	if msg.URL != "" {
		body.WriteString("\r\n" + msg.URL)
	}
	body.WriteString("\r\n\r\n-- \r\nRégie\r\n")
	return n.deliver(ctx, s, to, []byte(body.String()))
}

// deliver remet un message déjà formé au serveur SMTP configuré.
func (n *Notifier) deliver(ctx context.Context, s SMTPSettings, to []string, msg []byte) error {
	var err error
	addr := net.JoinHostPort(s.Host, fmt.Sprint(s.Port))
	var auth smtp.Auth
	if s.Username != "" {
		auth = smtp.PlainAuth("", s.Username, s.Password, s.Host)
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if s.Security == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	if s.Security == "starttls" || s.Security == "" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}); err != nil {
				return err
			}
		} else if s.Security == "starttls" {
			return fmt.Errorf("le serveur SMTP ne propose pas STARTTLS")
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(extractAddr(s.From)); err != nil {
		return err
	}
	for _, rcpt := range to {
		if err := c.Rcpt(strings.TrimSpace(rcpt)); err != nil {
			return err
		}
	}
	wc, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(msg); err != nil {
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func extractAddr(from string) string {
	if i := strings.Index(from, "<"); i >= 0 {
		return strings.Trim(from[i:], "<> ")
	}
	return strings.TrimSpace(from)
}
