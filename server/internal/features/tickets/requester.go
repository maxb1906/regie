package tickets

import (
	"context"
	"fmt"
	"strings"

	"github.com/maxb1906/regie/server/internal/core"
)

// Fonctions utilisées par le portail utilisateur (L20) : le demandeur ne voit
// que ses incidents et demandes, jamais les notes internes.

// RequesterTickets : tickets d'un contact (ouverts ou terminés).
func (s *Service) RequesterTickets(ctx context.Context, contactID string, open bool) ([]Ticket, error) {
	f := s.f
	cond := `t.status NOT IN ('resolved','closed','rejected','cancelled')`
	if !open {
		cond = `t.status IN ('resolved','closed','rejected','cancelled')`
	}
	rows, err := f.d.DB.Query(ctx, `SELECT `+tCols+tFrom+` WHERE t.requester_contact_id::text=$1 AND t.type<>'change' AND `+cond+`
		ORDER BY t.updated_at DESC LIMIT 200`, contactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	warn := f.settings(ctx).WarnPct
	out := []Ticket{}
	for rows.Next() {
		t, err := scanTicket(rows, warn)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RequesterTicket : un ticket du contact (introuvable s'il ne lui appartient pas).
func (s *Service) RequesterTicket(ctx context.Context, contactID, id string) (Ticket, error) {
	t, err := s.f.load(ctx, nil, id)
	if err != nil || t.Type == "change" || ptr(t.RequesterContactID) != contactID {
		return Ticket{}, core.ErrNotFound("Ticket introuvable")
	}
	return t, nil
}

// RequesterReply : réponse du demandeur. Elle relance un ticket en attente du
// demandeur et rouvre un ticket résolu.
func (s *Service) RequesterReply(ctx context.Context, t Ticket, contactID, body string) error {
	f := s.f
	body = strings.TrimSpace(body)
	if body == "" {
		return core.ErrBadRequest("Message vide")
	}
	if len(body) > 20000 {
		return core.ErrBadRequest("Message trop long")
	}
	if t.Status == "closed" || t.Status == "rejected" || t.Status == "cancelled" {
		return core.ErrConflict("Ce ticket est clos : ouvrez un nouveau ticket")
	}
	if err := addComment(ctx, f.d.DB, t.ID, "public", body, contactID, nil); err != nil {
		return err
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE tickets SET updated_at=now() WHERE id=$1`, t.ID)
	if t.Status == "waiting_requester" || t.Status == "resolved" {
		st := "in_progress"
		if t.AssigneeID == nil {
			st = "new"
		}
		note := "Réponse du demandeur"
		if t.Status == "resolved" {
			note = "Rouvert par le demandeur"
		}
		if err := s.Update(ctx, t, UpdateInput{Status: &st, Note: note}); err != nil {
			return err
		}
	}
	if t.AssigneeID != nil {
		go f.mail(context.WithoutCancel(ctx), f.userEmails(ctx, *t.AssigneeID), fmt.Sprintf("[%s] Réponse du demandeur : %s", t.Ref, t.Title),
			body, f.consoleURL(t.ID))
	}
	return nil
}

// RequesterClose : le demandeur confirme la résolution.
func (s *Service) RequesterClose(ctx context.Context, t Ticket) error {
	if t.Status != "resolved" {
		return core.ErrConflict("Seul un ticket résolu peut être clos par le demandeur")
	}
	st := "closed"
	return s.Update(ctx, t, UpdateInput{Status: &st, Note: "Résolution confirmée par le demandeur"})
}

// Mail envoie un courriel par le canal de notification « email » (portail).
func (s *Service) Mail(ctx context.Context, to []string, title, body, url string) {
	s.f.mail(ctx, to, title, body, url)
}
