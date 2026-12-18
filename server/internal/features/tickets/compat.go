package tickets

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Routes de la 1.5 conservées pour les intégrations : elles lisent la
// configuration publiée et la rendent dans leur ancien format.

// ---------- Réglages du CAB ----------

// CABSettings : composition et règles de décision du CAB.
type CABSettings struct {
	ApproverIDs     []string `json:"approver_ids"`     // vide = comptes ayant changes.approve
	Quorum          int      `json:"quorum"`           // accords nécessaires (changement normal)
	EmergencyQuorum int      `json:"emergency_quorum"` // accords nécessaires (urgence)
	Veto            bool     `json:"veto"`             // un refus suffit à rejeter
}

// cabWorkflows : workflows du préréglage qui portent une étape CAB.
const cabNormal, cabEmergency = "changement_normal", "changement_urgent"

// cabStep : première étape d'approbation d'un workflow.
func cabStep(w *tc.Workflow) *tc.ApprovalStep {
	if s := w.ApprovalStatus(); s != nil && s.Approval != nil && len(s.Approval.Steps) > 0 {
		return &s.Approval.Steps[0]
	}
	return nil
}

func (f *feature) cabSettings(ctx context.Context) (CABSettings, error) {
	out := CABSettings{ApproverIDs: []string{}, Quorum: 1, EmergencyQuorum: 1, Veto: true}
	c := f.cfg()
	if s := cabStep(c.Workflows[cabEmergency]); s != nil {
		out.EmergencyQuorum = max(s.Quorum, 1)
	}
	s := cabStep(c.Workflows[cabNormal])
	if s == nil {
		return out, nil
	}
	out.Quorum, out.Veto = max(s.Quorum, 1), s.Veto
	names := []string{}
	for _, a := range s.Approvers {
		if a.Kind == "user" {
			names = append(names, a.Value)
		}
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM users WHERE username = ANY($1) ORDER BY 1`, names)
	if err != nil {
		return out, err
	}
	out.ApproverIDs, err = pgx.CollectRows(rows, pgx.RowTo[string])
	out.ApproverIDs = core.NonNil(out.ApproverIDs)
	return out, err
}

func (f *feature) getCABSettings(w http.ResponseWriter, r *http.Request) {
	s, err := f.cabSettings(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, s)
}

// putCABSettings publie une version des workflows de changement avec la nouvelle
// composition du CAB.
func (f *feature) putCABSettings(w http.ResponseWriter, r *http.Request) {
	var in CABSettings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Quorum < 1 || in.EmergencyQuorum < 1 || in.Quorum > 20 || in.EmergencyQuorum > 20 {
		core.Fail(w, r, core.ErrBadRequest("Le quorum va de 1 à 20"))
		return
	}
	ctx := r.Context()
	in.ApproverIDs = core.NonNil(in.ApproverIDs)
	approvers := []tc.Approver{}
	rows, err := f.d.DB.Query(ctx, `SELECT username FROM users WHERE id::text = ANY($1) ORDER BY 1`, in.ApproverIDs)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, n := range names {
		approvers = append(approvers, tc.Approver{Kind: "user", Value: n})
	}
	if len(approvers) == 0 {
		approvers = append(approvers, tc.Approver{Kind: "permission", Value: "changes.approve"})
	}
	var busy bool
	if err := f.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ticket_config_versions WHERE domain='workflow' AND key = ANY($1) AND state='draft')`,
		[]string{cabNormal, cabEmergency}).Scan(&busy); err != nil || busy {
		if err == nil {
			err = core.ErrConflict("Un brouillon des workflows de changement est en cours : publiez-le ou abandonnez-le d'abord")
		}
		core.Fail(w, r, err)
		return
	}
	items := []tc.PublishItem{}
	for key, quorum := range map[string]int{cabNormal: in.Quorum, cabEmergency: in.EmergencyQuorum} {
		src := f.cfg().Workflows[key]
		if cabStep(src) == nil {
			continue
		}
		raw, err := json.Marshal(src)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		doc, err := tc.DecodeDoc(tc.DomWorkflow, raw)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		s := cabStep(doc.(*tc.Workflow))
		s.Approvers, s.Rule, s.Quorum, s.Veto = approvers, "quorum", quorum, in.Veto
		items = append(items, tc.PublishItem{Domain: tc.DomWorkflow, Key: key, Doc: doc})
	}
	if len(items) == 0 {
		core.Fail(w, r, core.ErrConflict("Aucun workflow de changement ne prévoit d'approbation"))
		return
	}
	if err := f.conf.Publish(ctx, items, rbac.From(ctx), "Réglages du CAB"); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "change.cab_settings", "CAB", "", in)
	core.OK(w, in)
}

// ---------- SLA ----------

func (f *feature) getSLA(w http.ResponseWriter, r *http.Request) {
	c := f.cfg()
	respond, resolve := "", ""
	for _, k := range c.SLA.Counters {
		switch k.Builtin {
		case "respond":
			respond = k.Key
		case "resolve":
			resolve = k.Key
		}
	}
	targets := []map[string]any{}
	for _, t := range c.Types.Types {
		p, _ := c.PolicyFor(t.Key, "")
		if p == nil || t.Archived {
			continue
		}
		for _, l := range c.Priorities.Levels {
			if l.Archived {
				continue
			}
			r1, _ := c.Target(p, respond, t.Key, "", l.Key)
			r2, cal := c.Target(p, resolve, t.Key, "", l.Key)
			targets = append(targets, map[string]any{"type": t.Key, "priority": c.Rank(l.Key), "respond_minutes": r1, "resolve_minutes": r2, "calendar_id": cal})
		}
	}
	cals := []map[string]any{}
	for _, k := range c.SLA.Calendars {
		if !k.Archived {
			cals = append(cals, map[string]any{"id": k.Key, "name": k.Label, "timezone": k.Timezone, "hours": k.Hours, "belgian_holidays": k.Belgian, "extra_holidays": core.NonNil(k.Extra)})
		}
	}
	y := time.Now().Year()
	hol := []map[string]string{}
	for _, yy := range []int{y, y + 1} {
		for d, n := range tc.BelgianHolidays(yy) {
			hol = append(hol, map[string]string{"date": d, "name": n})
		}
	}
	slices.SortFunc(hol, func(a, b map[string]string) int { return strings.Compare(a["date"], b["date"]) })
	core.OK(w, map[string]any{"targets": targets, "calendars": cals, "holidays": hol})
}
