package tickets

import (
	"context"

	"github.com/maxb1906/regie/server/internal/rbac"
)

// Digest : contenu d'un ticket transmis à l'assistant IA (1.5).
type Digest struct {
	ID          string
	Ref         string
	Type        string
	Title       string
	Description string
	Category    string
	Status      string
	Requester   string
	Resolution  string
	// Comments : fil complet (public, interne, système), du plus ancien au plus récent.
	Comments []Comment
	// Categories : catégories configurées dans le ticketing.
	Categories []string
}

// Digest lit un ticket dans le périmètre du principal, avec tout son fil.
func (s *Service) Digest(ctx context.Context, p *rbac.Principal, id string) (Digest, error) {
	t, err := s.f.load(ctx, p, id)
	if err != nil {
		return Digest{}, err
	}
	return Digest{
		ID: t.ID, Ref: t.Ref, Type: t.TypeLabel, Title: t.Title, Description: t.Description,
		Category: t.Category, Status: t.StatusLabel, Requester: t.RequesterName, Resolution: t.Resolution,
		Comments:   s.f.comments(ctx, t.ID, true),
		Categories: s.f.settings(ctx).Categories,
	}, nil
}
