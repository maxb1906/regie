package monitoring

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"
	"time"
)

func TestBuildMessageAttachment(t *testing.T) {
	pdf := bytes.Repeat([]byte("%PDF-1.4 é"), 50)
	raw := BuildMessage("Régie <regie@exemple.be>", []string{"a@exemple.be"}, "Rapport du parc", "Bonjour,\nci-joint.", []Attachment{{Name: "parc-2026-12-17.pdf", ContentType: "application/pdf", Data: pdf}}, time.Unix(0, 0))
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		t.Fatalf("type %q %v", mt, err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	p, _ := mr.NextPart()
	txt, _ := io.ReadAll(p)
	if string(txt) != "Bonjour,\r\nci-joint." {
		t.Fatalf("texte %q", txt)
	}
	p, err = mr.NextPart()
	if err != nil || p.FileName() != "parc-2026-12-17.pdf" {
		t.Fatalf("pièce jointe : %v %q", err, p.FileName())
	}
	enc, _ := io.ReadAll(p)
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, pdf) {
		t.Fatalf("contenu altéré (%d octets)", len(got))
	}
}
