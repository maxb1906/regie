package monitoring

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"mime"
	"strings"
	"time"
)

// Attachment : pièce jointe d'un e-mail (1.5, rapports PDF).
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// SendMail envoie un e-mail texte, avec pièces jointes éventuelles, par le
// serveur SMTP configuré (Paramètres > E-mail).
func (n *Notifier) SendMail(ctx context.Context, to []string, subject, text string, att []Attachment) error {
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
	return n.deliver(ctx, s, to, BuildMessage(s.From, to, subject, text, att, time.Now()))
}

// BuildMessage forme un message MIME (texte UTF-8, pièces jointes en base64).
func BuildMessage(from string, to []string, subject, text string, att []Attachment, now time.Time) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nDate: %s\r\n",
		from, strings.Join(to, ", "), b64(subject), now.Format(time.RFC1123Z))
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	if len(att) == 0 {
		b.WriteString("Content-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n")
		b.WriteString(text)
		b.WriteString("\r\n")
		return b.Bytes()
	}
	rnd := make([]byte, 12)
	_, _ = rand.Read(rnd)
	boundary := "regie-" + hex.EncodeToString(rnd)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n", boundary)
	fmt.Fprintf(&b, "--%s\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", boundary, text)
	for _, a := range att {
		ct := a.ContentType
		if ct == "" {
			ct = "application/octet-stream"
		}
		name := mime.QEncoding.Encode("UTF-8", a.Name)
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", boundary, ct, name, name)
		enc := base64.StdEncoding.EncodeToString(a.Data)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes()
}
