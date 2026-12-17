package tickets

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"context"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

type pgconnTag = pgconn.CommandTag

// MaxAttachment : taille maximale d'une pièce jointe.
const MaxAttachment = 20 << 20

// Attachment : pièce jointe d'un ticket.
type Attachment struct {
	ID         string    `json:"id"`
	FileName   string    `json:"file_name"`
	SizeBytes  int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
	Internal   bool      `json:"internal"`
	UploadedBy string    `json:"uploaded_by"`
	CreatedAt  time.Time `json:"created_at"`
}

func (f *feature) attachments(ctx context.Context, ticketID string, internal bool) []Attachment {
	out := []Attachment{}
	q := `SELECT id::text, file_name, size_bytes, sha256, internal, uploaded_by, created_at FROM ticket_attachments WHERE ticket_id=$1`
	if !internal {
		q += ` AND NOT internal`
	}
	rows, err := f.d.DB.Query(ctx, q+` ORDER BY created_at`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a Attachment
		if rows.Scan(&a.ID, &a.FileName, &a.SizeBytes, &a.SHA256, &a.Internal, &a.UploadedBy, &a.CreatedAt) == nil {
			out = append(out, a)
		}
	}
	return out
}

func safeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, `\`, "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n)
	if n == "" || n == "." || n == ".." {
		n = "fichier"
	}
	if len(n) > 180 {
		n = n[:180]
	}
	return n
}

// StoreAttachment enregistre une pièce jointe (console et portail).
func (s *Service) StoreAttachment(ctx context.Context, ticketID string, r *http.Request, internal bool, uploader string) (Attachment, error) {
	f := s.f
	r.Body = http.MaxBytesReader(nil, r.Body, MaxAttachment+(1<<20))
	file, hdr, err := r.FormFile("file")
	if err != nil {
		return Attachment{}, core.ErrBadRequest("Fichier manquant ou trop volumineux (20 Mio max.)")
	}
	defer file.Close()
	dir := f.d.Cfg.Path("tickets", ticketID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return Attachment{}, err
	}
	name := core.RandomToken(16)
	path := filepath.Join(dir, name)
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return Attachment{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(file, MaxAttachment+1))
	out.Close()
	if err != nil || n > MaxAttachment {
		os.Remove(path)
		return Attachment{}, core.ErrBadRequest("Fichier trop volumineux (20 Mio max.)")
	}
	a := Attachment{FileName: safeName(hdr.Filename), SizeBytes: n, SHA256: hex.EncodeToString(h.Sum(nil)), Internal: internal, UploadedBy: uploader, CreatedAt: time.Now()}
	if err := f.d.DB.QueryRow(ctx, `INSERT INTO ticket_attachments(ticket_id, file_name, size_bytes, sha256, storage_path, internal, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id::text`, ticketID, a.FileName, a.SizeBytes, a.SHA256, path, internal, uploader).Scan(&a.ID); err != nil {
		os.Remove(path)
		return a, err
	}
	kind := "public"
	if internal {
		kind = "internal"
	}
	_ = addComment(ctx, f.d.DB, ticketID, kind, "Pièce jointe : "+a.FileName, "", map[string]any{"attachment_id": a.ID})
	return a, nil
}

// ServeAttachment envoie le fichier (contrôle d'accès fait par l'appelant).
func (s *Service) ServeAttachment(w http.ResponseWriter, r *http.Request, ticketID, attID string, allowInternal bool) {
	var name, path string
	var internal bool
	if err := s.f.d.DB.QueryRow(r.Context(), `SELECT file_name, storage_path, internal FROM ticket_attachments WHERE id::text=$1 AND ticket_id::text=$2`,
		attID, ticketID).Scan(&name, &path, &internal); err != nil || (internal && !allowInternal) {
		core.Fail(w, r, core.ErrNotFound("Pièce jointe introuvable"))
		return
	}
	fh, err := os.Open(path)
	if err != nil {
		core.Fail(w, r, core.ErrNotFound("Fichier absent du serveur"))
		return
	}
	defer fh.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, fh)
}

func (f *feature) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	internal := r.URL.Query().Get("internal") == "1"
	a, err := f.svc.StoreAttachment(ctx, t.ID, r, internal, core.ActorFrom(ctx).Username)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "ticket.attachment", t.Ref+" "+a.FileName, "", map[string]any{"size": a.SizeBytes, "sha256": a.SHA256})
	core.OK(w, a)
}

func (f *feature) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t, err := f.load(ctx, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	f.svc.ServeAttachment(w, r, t.ID, chi.URLParam(r, "aid"), true)
}
