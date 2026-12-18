package tickets

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Actions des règles, des transitions et des seuils SLA (1.6). Elles passent par
// les mêmes fonctions que la console ; celles qui touchent le parc prennent les
// droits et le périmètre de la personne qui a publié la version.

// maxActionMachines : machines visées au plus par une action automatique.
const maxActionMachines = 20

type scriptRunner interface {
	RunLibraryScript(ctx context.Context, scriptID, machineID, source string) (jobID, name string, err error)
}

// hookSender : fourni par les webhooks (apitokens).
type hookSender interface {
	DeliverTo(ctx context.Context, name, event string, payload any) error
}

// summarizer : fourni par l'assistant IA.
type summarizer interface {
	SummarizeTicket(ctx context.Context, ticketID string) (string, error)
}

func (f *feature) act(ctx context.Context, rn run, t Ticket, a *tc.Action, actor string) (string, error) {
	c := f.cfg()
	vars := f.vars(t, rn.message)
	render := func(s string) string { return tc.Render(s, vars) }
	val := tc.Str(a.Value)
	up := func(in UpdateInput) error { return f.svc.Update(ctx, t, in) }
	switch a.Kind {
	case "set_field":
		in, err := fieldInput(a, render)
		if err != nil {
			return "", err
		}
		return "", up(in)
	case "transition":
		if t.Status == val {
			return "déjà dans ce statut", nil
		}
		return "", up(UpdateInput{Status: &val})
	case "assign":
		id, err := f.accountFor(ctx, t, val, actor)
		if err != nil {
			return "", err
		}
		return "", up(UpdateInput{AssigneeID: &id})
	case "unassign":
		none := ""
		return "", up(UpdateInput{AssigneeID: &none})
	case "queue":
		id := f.queueID(ctx, a.Queue)
		if id == nil {
			return "", fmt.Errorf("file inconnue : %s", a.Queue)
		}
		return "", up(UpdateInput{QueueID: id})
	case "priority":
		if val == "up" || val == "down" {
			val = c.Shift(t.PriorityKey, val)
		}
		if val == t.PriorityKey {
			return "priorité déjà à ce niveau", nil
		}
		return "", up(UpdateInput{Priority: &val, PriorityReason: core.ActorFrom(ctx).Username})
	case "comment":
		body := render(a.Body)
		if body == "" {
			return "", fmt.Errorf("message vide")
		}
		if err := addComment(ctx, f.d.DB, t.ID, "public", body, "", map[string]any{"auto": true}); err != nil {
			return "", err
		}
		go f.notify(context.WithoutCancel(ctx), t, "reply", []string{"requester"}, body)
		return "", nil
	case "note":
		return "", addComment(ctx, f.d.DB, t.ID, "internal", render(a.Body), "", nil)
	case "notify":
		if a.Template != "" {
			go f.notify(context.WithoutCancel(ctx), t, a.Template, a.To, rn.message)
		} else {
			go f.send(context.WithoutCancel(ctx), t, render(a.Title), render(a.Body), a.To)
		}
		return strings.Join(a.To, ", "), nil
	case "add_tag", "remove_tag":
		tags := slices.DeleteFunc(slices.Clone(t.Tags), func(x string) bool { return x == val })
		if a.Kind == "add_tag" {
			if slices.Contains(t.Tags, val) {
				return "déjà présente", nil
			}
			tags = append(tags, val)
		}
		return "", up(UpdateInput{Tags: &tags})
	case "child_ticket", "linked_change":
		return f.actCreate(ctx, t, a, render)
	case "task":
		title := render(a.Title)
		if title == "" {
			return "", fmt.Errorf("intitulé vide")
		}
		return "", f.insertTask(ctx, t.ID, title, f.queueID(ctx, a.Queue))
	case "link_kb":
		tag, err := f.d.DB.Exec(ctx, `INSERT INTO kb_ticket_links(article_id, ticket_id, linked_by) SELECT id, $2, $3 FROM kb_articles WHERE ref=$1 ON CONFLICT DO NOTHING`,
			a.Ref, t.ID, core.ActorFrom(ctx).Username)
		if err == nil && tag.RowsAffected() == 0 {
			return "article absent ou déjà lié", nil
		}
		return a.Ref, err
	case "run_script", "deploy_app", "apply_config":
		return f.actMachines(ctx, rn, t, a)
	case "webhook":
		h, ok := f.d.Service("apitokens").(hookSender)
		if !ok {
			return "", fmt.Errorf("webhooks indisponibles")
		}
		return a.Ref, h.DeliverTo(ctx, a.Ref, "ticket.rule", map[string]any{"ticket": t, "rule": rn.key, "event": rn.event})
	case "request_approval":
		if a.Approval == nil {
			return "", fmt.Errorf("approbation non décrite")
		}
		return "", f.askApproval(ctx, t, *a.Approval, rn.label)
	case "ai_summary":
		s, ok := f.d.Service("assistant").(summarizer)
		if !ok {
			return "", fmt.Errorf("assistant IA indisponible")
		}
		// Le modèle peut être lent : le résumé arrive en note interne.
		go func() {
			bg := context.WithoutCancel(ctx)
			text, err := s.SummarizeTicket(bg, t.ID)
			if err != nil {
				text = "Résumé automatique impossible : " + err.Error()
			} else {
				text = "Résumé de l'assistant :\n\n" + text
			}
			_ = addComment(bg, f.d.DB, t.ID, "internal", text, "", nil)
		}()
		return "demandé", nil
	}
	return "", fmt.Errorf("action inconnue : %s", a.Kind)
}

// fieldInput traduit « modifier un champ » en modification de ticket.
func fieldInput(a *tc.Action, render func(string) string) (UpdateInput, error) {
	var in UpdateInput
	if k, ok := strings.CutPrefix(a.Field, "cf."); ok {
		v := a.Value
		if s, ok := v.(string); ok {
			v = render(s)
		}
		in.Custom = map[string]any{k: v}
		return in, nil
	}
	s := render(tc.Str(a.Value))
	num := func() (*int, error) {
		var n int
		if _, err := fmt.Sscan(s, &n); err != nil {
			return nil, fmt.Errorf("valeur numérique attendue : %s", s)
		}
		return &n, nil
	}
	var err error
	switch a.Field {
	case "title":
		in.Title = &s
	case "impact":
		in.Impact, err = num()
	case "urgency":
		in.Urgency, err = num()
	case "category":
		in.Category = &s
	case "risk":
		in.Risk = &s
	case "resolution":
		in.Resolution = &s
	case "closure_code":
		in.ClosureCode = &s
	case "hold_reason":
		in.HoldReason = &s
	case "reject_reason":
		in.RejectReason = &s
	case "justification":
		in.Justification = &s
	case "impl_plan":
		in.ImplPlan = &s
	case "backout_plan":
		in.BackoutPlan = &s
	case "test_plan":
		in.TestPlan = &s
	case "freeze_override":
		b := s == "true"
		in.FreezeOverride = &b
	default:
		err = fmt.Errorf("champ non modifiable : %s", a.Field)
	}
	return in, err
}

// accountFor : compte désigné par « assigner à ».
func (f *feature) accountFor(ctx context.Context, t Ticket, who, actor string) (string, error) {
	switch who {
	case "actor":
		if actor == "" {
			return "", fmt.Errorf("aucune personne connectée à l'origine de l'action")
		}
		return actor, nil
	case "lead":
		q := f.cfg().Queue(ptr(t.QueueKey))
		if q == nil || q.Lead == "" {
			return "", fmt.Errorf("la file n'a pas de responsable")
		}
		who = q.Lead
	}
	var id string
	if err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM users WHERE username=$1 AND NOT disabled`, who).Scan(&id); err != nil {
		return "", fmt.Errorf("compte inconnu ou désactivé : %s", who)
	}
	return id, nil
}

// actCreate : ticket enfant ou changement lié.
func (f *feature) actCreate(ctx context.Context, t Ticket, a *tc.Action, render func(string) string) (string, error) {
	ids, err := f.ciIDs(ctx, &t)
	if err != nil {
		return "", err
	}
	in := CreateInput{Type: a.Type, ChangeType: a.Variant, Title: render(a.Title), Description: render(a.Body), Category: firstNonEmpty(t.CategoryKey, t.Category), Source: "rule",
		RequesterContactID: t.RequesterContactID, RequesterName: t.RequesterName, CIIDs: ids, Impact: t.Impact, Urgency: t.Urgency}
	if a.Queue != "" {
		in.QueueID = f.queueID(ctx, a.Queue)
	}
	if a.Kind == "child_ticket" {
		in.ParentID = &t.ID
	} else {
		in.Type = firstNonEmpty(a.Type, f.cfg().Types.Integrations.Fix)
		in.Justification = "Ticket d'origine : " + t.Ref
	}
	n, err := f.svc.Create(ctx, in)
	if err != nil {
		return "", err
	}
	if a.Kind == "linked_change" {
		if err := f.svc.Link(ctx, t.ID, n.ID, "fix"); err != nil {
			return n.Ref, err
		}
		_ = addComment(ctx, f.d.DB, t.ID, "system", n.TypeLabel+" lié créé : "+n.Ref, "", nil)
	}
	return n.Ref, nil
}

// actMachines lance une action sur les machines liées au ticket, avec les droits
// de la personne qui a publié la règle, vérifiés à chaque exécution.
func (f *feature) actMachines(ctx context.Context, rn run, t Ticket, a *tc.Action) (string, error) {
	if rn.publisher == "" {
		return "", fmt.Errorf("refusé : la version ne porte pas d'auteur, republiez-la")
	}
	p, _, err := f.d.Auth.LoadPrincipal(ctx, rn.publisher)
	if err != nil || p == nil {
		return "", fmt.Errorf("refusé : le compte qui a publié la version n'existe plus ou est désactivé")
	}
	if perm := tc.MachineActions[a.Kind]; !p.Can(perm) {
		return "", fmt.Errorf("refusé : %s n'a plus le droit %s", p.Username, perm)
	}
	rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT c.machine_id::text FROM ticket_cis x JOIN cis c ON c.id=x.ci_id JOIN machines m ON m.id=c.machine_id
		WHERE x.ticket_id=$1 AND NOT m.revoked ORDER BY 1`, t.ID)
	if err != nil {
		return "", err
	}
	machines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	if len(machines) == 0 {
		return "", fmt.Errorf("aucune machine avec agent sur ce ticket")
	}
	if len(machines) > maxActionMachines {
		return "", fmt.Errorf("refusé : %d machines liées, %d au plus pour une action automatique", len(machines), maxActionMachines)
	}
	if err := rbac.CheckMachines(ctx, f.d.DB, p, machines); err != nil {
		return "", fmt.Errorf("refusé : machine hors du périmètre de %s", p.Username)
	}
	as := core.WithActor(rbac.With(ctx, p), core.Actor{UserID: p.UserID, Username: p.Username})
	source := "ticket:" + t.ID
	switch a.Kind {
	case "run_script":
		r, ok := f.d.Service("scripts").(scriptRunner)
		if !ok {
			return "", fmt.Errorf("scripts indisponibles")
		}
		var id string
		if err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM scripts WHERE name=$1`, a.Ref).Scan(&id); err != nil {
			return "", fmt.Errorf("script introuvable : %s", a.Ref)
		}
		for _, m := range machines {
			job, name, err := r.RunLibraryScript(as, id, m, source)
			if err != nil {
				return "", err
			}
			f.svc.RecordAction(ctx, t.ID, "script", job, m, name+" (automatique)")
		}
	case "deploy_app":
		d, ok := f.d.Service("catalog").(catalogDeployer)
		if !ok {
			return "", fmt.Errorf("catalogue d'applications indisponible")
		}
		var id string
		if err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM apps WHERE name||' '||version||' ('||os||')'=$1`, a.Ref).Scan(&id); err != nil {
			return "", fmt.Errorf("application introuvable : %s", a.Ref)
		}
		job, err := d.DeployApp(as, id, proto.SoftwareInstall, core.Targets{MachineIDs: machines})
		if err != nil {
			return "", err
		}
		f.svc.RecordAction(ctx, t.ID, "deploy", job, machines[0], "Installation automatique de "+a.Ref)
	case "apply_config":
		job, err := f.d.Jobs.Dispatch(as, jobs.Spec{Module: proto.ModuleConfig, Action: proto.ConfigApply, Description: "Application des politiques (" + t.Ref + ")",
			Targets: core.Targets{MachineIDs: machines}, TimeoutSeconds: 900, Source: source})
		if err != nil {
			return "", err
		}
		f.svc.RecordAction(ctx, t.ID, "config", job, machines[0], "Application automatique de la configuration")
	}
	f.tick(ctx, t, "action")
	return fmt.Sprintf("%d machine(s), droits de %s", len(machines), p.Username), nil
}
