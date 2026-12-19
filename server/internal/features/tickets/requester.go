package tickets

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

// Fonctions utilisées par le portail utilisateur (L20) : le demandeur ne voit
// que ses tickets des types ouverts au portail, jamais les notes internes.

// hiddenTypes : types que le portail ne montre pas.
func (f *feature) hiddenTypes() []string {
	out := []string{}
	for _, t := range f.cfg().Types.Types {
		if t.Planned || !t.Portal {
			out = append(out, t.Key)
		}
	}
	return out
}

// RequesterTickets : tickets d'un contact (ouverts ou terminés).
func (s *Service) RequesterTickets(ctx context.Context, contactID string, open bool) ([]Ticket, error) {
	cond := openSQL
	if !open {
		cond = "NOT (" + openSQL + ")"
	}
	return s.f.query(ctx, ` WHERE t.requester_contact_id::text=$1 AND t.type<>ALL($2::text[]) AND `+cond+` ORDER BY t.updated_at DESC LIMIT 200`, contactID, s.f.hiddenTypes())
}

// RequesterTicket : un ticket du contact (introuvable s'il ne lui appartient pas).
func (s *Service) RequesterTicket(ctx context.Context, contactID, id string) (Ticket, error) {
	t, err := s.f.load(ctx, nil, id)
	if err != nil || contactID == "" || slices.Contains(s.f.hiddenTypes(), t.Type) || ptr(t.RequesterContactID) != contactID {
		return Ticket{}, core.ErrNotFound("Ticket introuvable")
	}
	return t, nil
}

// RequesterReply : réponse du demandeur. Le workflow dit ce qu'elle déclenche
// (reprise d'un ticket en attente, réouverture d'un ticket résolu).
func (s *Service) RequesterReply(ctx context.Context, t Ticket, contactID, body string) error {
	f := s.f
	body = strings.TrimSpace(body)
	if body == "" {
		return core.ErrBadRequest("Message vide")
	}
	if len(body) > 20000 {
		return core.ErrBadRequest("Message trop long")
	}
	if t.StatusCategory == tc.CatClosed {
		return core.ErrConflict("Ce ticket est clos : ouvrez un nouveau ticket")
	}
	if err := f.reopenable(t); err != nil {
		return err
	}
	if err := addComment(ctx, f.d.DB, t.ID, "public", body, contactID, nil); err != nil {
		return err
	}
	bg := context.WithoutCancel(ctx)
	note := "Réponse du demandeur"
	if t.StatusCategory == tc.CatResolved {
		note = "Rouvert par le demandeur"
	}
	f.auto(bg, t.ID, "requester_reply", note)
	go f.notify(bg, t, "requester_reply", []string{"assignee"}, body)
	f.fire(bg, t.ID, tc.Event{Name: "commented", Kind: "public", By: "requester"})
	return nil
}

// reopenable : un ticket résolu ne se rouvre que pendant le délai réglé.
func (f *feature) reopenable(t Ticket) error {
	days := f.cfg().Lists.Delays.ReopenDays
	if t.StatusCategory == tc.CatResolved && days > 0 && t.ResolvedAt != nil && time.Since(*t.ResolvedAt) > time.Duration(days)*24*time.Hour {
		return core.ErrConflict(fmt.Sprintf("Ce ticket est résolu depuis plus de %d jour(s) : ouvrez un nouveau ticket", days))
	}
	return nil
}

var asRequester = tc.Who{Requester: true}

// RequesterChoices : transitions ouvertes au demandeur.
func (s *Service) RequesterChoices(ctx context.Context, t Ticket) []tc.Choice {
	return slices.DeleteFunc(s.f.choices(ctx, t, asRequester), func(c tc.Choice) bool {
		return !c.Allowed || (tc.OpenCategory(c.Category) && s.f.reopenable(t) != nil)
	})
}

// AwaitsRequester : le ticket attend-il une réponse du demandeur ? Oui si une
// réponse de sa part le ferait sortir d'un statut d'attente.
func (s *Service) AwaitsRequester(ctx context.Context, t Ticket) bool {
	w := s.f.workflow(ctx, &t)
	if w == nil || t.StatusCategory != tc.CatWaiting {
		return false
	}
	return slices.ContainsFunc(w.Transitions, func(x tc.Transition) bool {
		return x.Applies(w, t.Status) && slices.ContainsFunc(x.Auto, func(a tc.AutoTrigger) bool { return a.Event == "requester_reply" })
	})
}

// RequesterMove : transition déclenchée par le demandeur.
func (s *Service) RequesterMove(ctx context.Context, t Ticket, key string) error {
	for _, c := range s.RequesterChoices(ctx, t) {
		if c.Key == key {
			note := c.Label + " (demandeur)"
			if !tc.OpenCategory(c.Category) {
				note = "Résolution confirmée par le demandeur"
			}
			return s.Update(ctx, t, UpdateInput{Transition: key, Note: note, who: &asRequester})
		}
	}
	return core.ErrConflict("Cette action n'est plus possible sur ce ticket")
}

// RequesterClose : le demandeur confirme la résolution.
func (s *Service) RequesterClose(ctx context.Context, t Ticket) error {
	for _, c := range s.RequesterChoices(ctx, t) {
		if c.Category == tc.CatClosed {
			return s.RequesterMove(ctx, t, c.Key)
		}
	}
	return core.ErrConflict("Seul un ticket résolu peut être clos par le demandeur")
}

// Mail envoie un courriel par le canal de notification « email » (portail).
func (s *Service) Mail(ctx context.Context, to []string, title, body, url string) {
	s.f.mail(ctx, "", to, title, body, url)
}
