package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Moteur de règles (1.6) : « quand … si … alors … ». Garde-fous : profondeur de
// chaîne, plafond horaire par ticket, journal de chaque exécution.

type chainKey struct{}

// chain : enchaînement en cours, porté par le contexte.
type chain struct {
	depth int
	actor string // personne à l'origine de l'enchaînement (assign « actor »)
}

func chainOf(ctx context.Context) chain {
	if c, ok := ctx.Value(chainKey{}).(chain); ok {
		return c
	}
	return chain{actor: core.ActorFrom(ctx).UserID}
}

// run : exécution à consigner.
type run struct {
	source    string // rule | transition | sla
	key       string
	label     string
	versionID string
	publisher string // compte dont les actions machine prennent les droits
	event     string
	anchor    *time.Time
	message   string // événement décrit, pour les modèles
}

// actionResult : résultat d'une action.
type actionResult struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// system : contexte d'une action automatique, sans les droits de la personne connectée.
func system(ctx context.Context, name string) context.Context {
	return core.WithActor(rbac.With(context.WithoutCancel(ctx), nil), core.Actor{Username: name})
}

// fire soumet un événement aux règles, dans leur ordre.
func (f *feature) fire(ctx context.Context, ticketID string, ev tc.Event) {
	c := f.cfg()
	if !slices.ContainsFunc(c.Rules.Rules, func(r tc.Rule) bool { return r.Enabled && r.Trigger.Hits(ev) }) {
		return
	}
	t, facts, err := f.snapshot(ctx, ticketID)
	if err != nil {
		return
	}
	for i := range c.Rules.Rules {
		r := &c.Rules.Rules[i]
		if ok, _ := r.Matches(ev, facts); !ok {
			continue
		}
		done, ok := f.runRule(ctx, c, r, t, facts, ev.Name, nil)
		if done && r.Stop {
			return
		}
		if !ok {
			return // garde-fou atteint
		}
		if t, facts, err = f.snapshot(ctx, ticketID); err != nil {
			return
		}
	}
}

func (f *feature) snapshot(ctx context.Context, ticketID string) (Ticket, tc.Facts, error) {
	t, err := f.load(ctx, nil, ticketID)
	if err != nil {
		return t, nil, err
	}
	facts, err := f.facts(ctx, t)
	return t, facts, err
}

// runRule exécute une règle. ok = false quand un garde-fou coupe la chaîne.
func (f *feature) runRule(ctx context.Context, c *tc.Config, r *tc.Rule, t Ticket, facts tc.Facts, event string, anchor *time.Time) (done, ok bool) {
	meta := c.Meta[tc.DocKey(tc.DomRules, "")]
	rn := run{source: "rule", key: r.Key, label: r.Label, versionID: meta.ID, publisher: meta.PublisherID, event: event, anchor: anchor}
	if why := f.guard(ctx, c, t.ID); why != "" {
		f.log(ctx, rn, t, facts, nil, why)
		f.d.Log.Warn("règle de ticketing coupée", "ticket", t.Ref, "règle", r.Label, "motif", why)
		return false, false
	}
	return true, f.perform(ctx, rn, t, facts, r.Actions)
}

func (f *feature) guard(ctx context.Context, c *tc.Config, ticketID string) string {
	if chainOf(ctx).depth >= tc.MaxDepth {
		return fmt.Sprintf("chaîne coupée après %d enchaînements", tc.MaxDepth)
	}
	var n int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_rule_runs WHERE ticket_id::text=$1 AND error='' AND created_at > now() - interval '1 hour'`, ticketID).Scan(&n)
	if limit := max(c.Rules.HourlyCap, 1); n >= limit {
		return fmt.Sprintf("plafond de %d exécutions par heure atteint", limit)
	}
	return ""
}

// perform exécute une suite d'actions et la consigne. Une action en échec
// n'empêche pas les suivantes.
func (f *feature) perform(ctx context.Context, rn run, t Ticket, facts tc.Facts, actions []tc.Action) bool {
	ch := chainOf(ctx)
	ch.depth++
	name := map[string]string{"rule": "règle « " + rn.label + " »", "transition": "transition « " + rn.label + " »", "sla": "SLA « " + rn.label + " »"}[rn.source]
	sys := context.WithValue(system(ctx, name), chainKey{}, ch)
	id, ok := f.claim(sys, rn, t, facts)
	if !ok {
		return true // déjà exécutée pour cet instant de référence
	}
	res := []actionResult{}
	for i := range actions {
		a := &actions[i]
		cur, err := f.load(sys, nil, t.ID)
		if err != nil {
			break
		}
		detail, err := f.act(sys, rn, cur, a, ch.actor)
		out := actionResult{Kind: a.Kind, Label: f.cfg().ActionLabel(a), OK: err == nil, Detail: detail}
		if err != nil {
			out.Detail = err.Error()
		}
		res = append(res, out)
	}
	raw, _ := json.Marshal(res)
	_, _ = f.d.DB.Exec(sys, `UPDATE ticket_rule_runs SET actions=$2 WHERE id=$1`, id, raw)
	if rn.source == "rule" {
		_ = f.d.Audit.Record(sys, "ticket.rule", t.Ref+" "+rn.label, firstMachine(sys, f, t.ID), map[string]any{"rule": rn.key, "event": rn.event, "actions": res})
	}
	return true
}

// claim inscrit l'exécution au journal. Une règle à délai ne s'exécute qu'une
// fois par instant de référence.
func (f *feature) claim(ctx context.Context, rn run, t Ticket, facts tc.Facts) (int64, bool) {
	raw, _ := json.Marshal(facts)
	var id int64
	err := f.d.DB.QueryRow(ctx, `INSERT INTO ticket_rule_runs(ticket_id, source, rule_key, rule_label, version_id, event, depth, facts, run_as, anchor)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING RETURNING id`,
		t.ID, rn.source, rn.key, rn.label, nullStr(rn.versionID), rn.event, chainOf(ctx).depth-1, raw, f.username(ctx, rn.publisher), rn.anchor).Scan(&id)
	if err != nil {
		if !core.IsNoRows(err) {
			f.d.Log.Warn("journal des règles", "ticket", t.Ref, "err", err)
		}
		return 0, false
	}
	return id, true
}

// log consigne une exécution refusée (garde-fou).
func (f *feature) log(ctx context.Context, rn run, t Ticket, facts tc.Facts, res []actionResult, why string) {
	raw, _ := json.Marshal(facts)
	acts, _ := json.Marshal(core.NonNil(res))
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO ticket_rule_runs(ticket_id, source, rule_key, rule_label, version_id, event, depth, facts, actions, error)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, t.ID, rn.source, rn.key, rn.label, nullStr(rn.versionID), rn.event, chainOf(ctx).depth, raw, acts, why)
}

func (f *feature) username(ctx context.Context, id string) string {
	var n string
	if id != "" {
		_ = f.d.DB.QueryRow(ctx, `SELECT username FROM users WHERE id::text=$1`, id).Scan(&n)
	}
	return n
}

// runTransitionActions : actions attachées à la transition empruntée.
func (f *feature) runTransitionActions(ctx context.Context, t Ticket, tr *tc.Transition) {
	if len(tr.Actions) == 0 {
		return
	}
	rn := run{source: "transition", key: tr.Key, label: tr.Label, versionID: ptr(t.WorkflowVersionID), event: "transition"}
	_ = f.d.DB.QueryRow(ctx, `SELECT coalesce(published_by::text,'') FROM ticket_config_versions WHERE id::text=$1`, rn.versionID).Scan(&rn.publisher)
	facts, err := f.facts(ctx, t)
	if err != nil {
		return
	}
	if why := f.guard(ctx, f.cfg(), t.ID); why != "" {
		f.log(ctx, rn, t, facts, nil, why)
		return
	}
	f.perform(ctx, rn, t, facts, tr.Actions)
}

// runSLAActions : actions d'un seuil de la politique SLA.
func (f *feature) runSLAActions(ctx context.Context, t Ticket, cn *tc.Counter, pct int, msg string, list []tc.Action) {
	meta := f.cfg().Meta[tc.DocKey(tc.DomSLA, "")]
	facts, err := f.facts(ctx, t)
	if err != nil {
		return
	}
	f.perform(ctx, run{source: "sla", key: cn.Key, label: fmt.Sprintf("%s %d %%", cn.Label, pct), versionID: meta.ID, publisher: meta.PublisherID, event: "sla", message: msg}, t, facts, list)
}

// ---------- Délais ----------

// sinceSQL : instant de référence d'une règle à délai.
var sinceSQL = map[string]string{
	"update": "t.updated_at", "status": "t.status_since", "created": "t.created_at",
	"requester_reply": "(SELECT max(ts) FROM ticket_comments m WHERE m.ticket_id=t.id AND m.kind='public' AND m.author_contact_id IS NOT NULL)",
	"agent_reply":     "(SELECT max(ts) FROM ticket_comments m WHERE m.ticket_id=t.id AND m.kind='public' AND m.author_user_id IS NOT NULL)",
}

// watchDelays : règles à délai, transitions à délai, relances et clôtures automatiques.
func (f *feature) watchDelays(ctx context.Context) {
	f.delayRules(ctx)
	f.delayTransitions(ctx)
	f.reminders(ctx)
}

func (f *feature) delayRules(ctx context.Context) {
	c := f.cfg()
	for i := range c.Rules.Rules {
		r := &c.Rules.Rules[i]
		if !r.Enabled || r.Trigger.Event != "delay" || r.Trigger.Hours <= 0 {
			continue
		}
		since := sinceSQL[r.Trigger.Since]
		if since == "" {
			since = sinceSQL["update"]
		}
		rows, err := f.d.DB.Query(ctx, `SELECT * FROM (SELECT t.id::text AS id, `+since+` AS at FROM tickets t
				WHERE t.status_category<>'closed' AND (cardinality($2::text[])=0 OR t.type=ANY($2))) x
			WHERE x.at <= now() - make_interval(hours => $1) AND NOT EXISTS (SELECT 1 FROM ticket_rule_runs y WHERE y.ticket_id::text=x.id AND y.rule_key=$3 AND y.anchor=x.at)
			ORDER BY x.at LIMIT 5000`, r.Trigger.Hours, core.NonNil(r.Types), r.Key)
		if err != nil {
			f.d.Log.Warn("règle à délai", "règle", r.Label, "err", err)
			continue
		}
		type due struct {
			ID string
			At time.Time
		}
		list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
		if err != nil {
			continue
		}
		for _, d := range list {
			t, facts, err := f.snapshot(ctx, d.ID)
			if err != nil {
				continue
			}
			if ok, _ := r.Matches(tc.Event{Name: "delay"}, facts); ok {
				f.runRule(ctx, c, r, t, facts, "delay", &d.At)
			}
		}
	}
}

// delayTransitions : transitions automatiques après N heures dans un statut.
func (f *feature) delayTransitions(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT DISTINCT coalesce(workflow_version_id::text,''), workflow_key, status FROM tickets WHERE status_category<>'closed'`)
	if err != nil {
		return
	}
	type place struct{ Version, Workflow, Status string }
	places, err := pgx.CollectRows(rows, pgx.RowToStructByPos[place])
	if err != nil {
		return
	}
	for _, pl := range places {
		w := f.conf.Workflow(ctx, pl.Version, pl.Workflow)
		if w == nil {
			continue
		}
		for i := range w.Transitions {
			tr := &w.Transitions[i]
			at := slices.IndexFunc(tr.Auto, func(a tc.AutoTrigger) bool { return a.Event == "delay" && a.Hours > 0 })
			if at < 0 || !tr.Applies(w, pl.Status) {
				continue
			}
			rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM tickets WHERE coalesce(workflow_version_id::text,'')=$1 AND workflow_key=$2 AND status=$3
				AND status_since <= now() - make_interval(hours => $4) AND approval_state<>'pending' ORDER BY status_since LIMIT 500`, pl.Version, pl.Workflow, pl.Status, tr.Auto[at].Hours)
			if err != nil {
				continue
			}
			ids, _ := pgx.CollectRows(rows, pgx.RowTo[string])
			for _, id := range ids {
				t, facts, err := f.snapshot(ctx, id)
				if err != nil || t.Status != pl.Status || !tr.Conditions.Match(facts) || len(tr.Missing(facts)) > 0 {
					continue
				}
				e := newEdit(t)
				e.notes = append(e.notes, fmt.Sprintf("%s (automatique après %d h)", tr.Label, tr.Auto[at].Hours))
				sys := system(ctx, "Régie")
				if err := f.take(sys, e, w, tr, false); err == nil {
					err = f.svc.save(sys, e)
				}
				if err != nil {
					f.d.Log.Warn("transition à délai refusée", "ticket", t.Ref, "transition", tr.Label, "err", err)
				}
			}
		}
	}
}

// awaits : le ticket attend-il une réponse du demandeur dans ce statut ?
func awaits(w *tc.Workflow, status string) bool {
	if w == nil {
		return false
	}
	return slices.ContainsFunc(w.Transitions, func(t tc.Transition) bool {
		return t.Applies(w, status) && slices.ContainsFunc(t.Auto, func(a tc.AutoTrigger) bool { return a.Event == "requester_reply" })
	})
}

// closing : statut de clôture ordinaire du workflow.
func closing(w *tc.Workflow) string {
	for _, s := range w.Statuses {
		if s.Category == tc.CatClosed && s.Purpose == "" && s.Approval == nil {
			return s.Key
		}
	}
	return ""
}

// reminders relance le demandeur d'un ticket en attente, puis clôt sans réponse.
func (f *feature) reminders(ctx context.Context) {
	d := f.cfg().Lists.Delays
	if d.RemindDays <= 0 {
		return
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, reminded_at IS NOT NULL FROM tickets WHERE status_category='waiting' AND approval_state<>'pending'
		AND requester_contact_id IS NOT NULL AND ((reminded_at IS NULL AND status_since <= now() - make_interval(days => $1))
			OR ($2 > 0 AND reminded_at <= now() - make_interval(days => $2))) LIMIT 500`, d.RemindDays, d.GiveUpDays)
	if err != nil {
		return
	}
	type due struct {
		ID       string
		Reminded bool
	}
	list, _ := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	sys := system(ctx, "Régie")
	for _, x := range list {
		t, err := f.load(sys, nil, x.ID)
		if err != nil {
			continue
		}
		w := f.workflow(sys, &t)
		if !awaits(w, t.Status) {
			continue
		}
		if x.Reminded {
			if to := closing(w); to != "" {
				_ = f.force(sys, t, to, fmt.Sprintf("Clôture automatique : sans réponse du demandeur %d jour(s) après la relance", d.GiveUpDays))
			}
			continue
		}
		if _, err := f.d.DB.Exec(sys, `UPDATE tickets SET reminded_at=now() WHERE id=$1`, t.ID); err == nil {
			_ = addComment(sys, f.d.DB, t.ID, "system", "Relance envoyée au demandeur", "", nil)
			f.notify(sys, t, "reminder", []string{"requester"}, "")
		}
	}
}

// autoClose clôt les tickets résolus depuis assez longtemps.
func (f *feature) autoClose(ctx context.Context) {
	days := f.cfg().Lists.Delays.AutoCloseDays
	if days <= 0 {
		return
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM tickets WHERE status_category='resolved' AND resolved_at < now() - make_interval(days => $1) LIMIT 2000`, days)
	if err != nil {
		return
	}
	ids, _ := pgx.CollectRows(rows, pgx.RowTo[string])
	sys := system(ctx, "Régie")
	for _, id := range ids {
		t, err := f.load(sys, nil, id)
		if err != nil {
			continue
		}
		if to := closing(f.workflow(sys, &t)); to != "" {
			if err := f.force(sys, t, to, fmt.Sprintf("Clôture automatique %d jour(s) après la résolution", days)); err != nil {
				f.d.Log.Warn("clôture automatique", "ticket", t.Ref, "err", err)
			}
		}
	}
}

// ---------- Journal ----------

// ruleRuns : exécutions récentes d'un ticket, pour expliquer ce qui l'a modifié.
func (f *feature) ruleRuns(ctx context.Context, ticketID string) []map[string]any {
	out := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT r.id, r.source, r.rule_key, r.rule_label, coalesce(v.version,0), r.event, r.facts, r.actions, r.error, r.run_as, r.created_at
		FROM ticket_rule_runs r LEFT JOIN ticket_config_versions v ON v.id=r.version_id WHERE r.ticket_id=$1 ORDER BY r.created_at DESC, r.id DESC LIMIT 100`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var source, key, label, event, msg, as string
		var version int
		var facts, acts json.RawMessage
		var ts time.Time
		if rows.Scan(&id, &source, &key, &label, &version, &event, &facts, &acts, &msg, &as, &ts) == nil {
			out = append(out, map[string]any{"id": id, "source": source, "key": key, "label": label, "version": version, "event": event,
				"facts": facts, "actions": acts, "error": msg, "run_as": as, "ts": ts})
		}
	}
	return out
}

// runJournal : exécutions récentes d'une règle (ou de toutes), sur les tickets visibles.
func (f *feature) runJournal(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	args := []any{q.Get("rule"), q.Get("source"), q.Get("errors") == "1"}
	rows, err := f.d.DB.Query(ctx, `SELECT r.id, t.id::text, t.ref, t.title, r.source, r.rule_key, r.rule_label, r.event, r.actions, r.error, r.run_as, r.created_at
		FROM ticket_rule_runs r JOIN tickets t ON t.id=r.ticket_id
		WHERE ($1='' OR r.rule_key=$1) AND ($2='' OR r.source=$2) AND (NOT $3 OR r.error<>'') AND `+scopeSQL(rbac.From(ctx), &args)+`
		ORDER BY r.created_at DESC, r.id DESC LIMIT 200`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var ticket, ref, title, source, key, label, event, msg, as string
		var acts json.RawMessage
		var ts time.Time
		if err := rows.Scan(&id, &ticket, &ref, &title, &source, &key, &label, &event, &acts, &msg, &as, &ts); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "ticket_id": ticket, "ref": ref, "title": title, "source": source, "key": key, "label": label,
			"event": event, "actions": acts, "error": msg, "run_as": as, "ts": ts})
	}
	if err := rows.Err(); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}
