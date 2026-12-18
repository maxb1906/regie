package tickets

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

// 1.6 : compteurs SLA multiples (table ticket_sla). Les compteurs système de
// prise en charge et de résolution restent projetés sur les colonnes historiques
// du ticket, que lisent la liste, les rapports et l'API.

type rowsQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func loadClocks(ctx context.Context, q rowsQuerier, ticketID string) ([]tc.Clock, error) {
	rows, err := q.Query(ctx, `SELECT counter, minutes, calendar, started_at, paused_at, paused_minutes, stopped_at, due, breached, fired
		FROM ticket_sla WHERE ticket_id=$1 ORDER BY counter`, ticketID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []tc.Clock{}
	for rows.Next() {
		var k tc.Clock
		if err := rows.Scan(&k.Counter, &k.Minutes, &k.Calendar, &k.StartedAt, &k.PausedAt, &k.PausedMinutes, &k.StoppedAt, &k.Due, &k.Breached, &k.Fired); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// saveClocks enregistre les compteurs et projette les compteurs système.
func (f *feature) saveClocks(ctx context.Context, tx pgx.Tx, ticketID string, clocks []tc.Clock, p *tc.Policy, reason string) error {
	policy := ""
	if p != nil {
		policy = p.Key
	}
	if _, err := tx.Exec(ctx, `UPDATE tickets SET sla_policy=$2, sla_reason=$3 WHERE id=$1 AND (sla_policy<>$2 OR sla_reason<>$3)`, ticketID, policy, reason); err != nil {
		return err
	}
	for i := range clocks {
		k := &clocks[i]
		if _, err := tx.Exec(ctx, `INSERT INTO ticket_sla(ticket_id, counter, minutes, calendar, started_at, paused_at, paused_minutes, stopped_at, due, breached, fired, next_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (ticket_id, counter) DO UPDATE SET minutes=EXCLUDED.minutes, calendar=EXCLUDED.calendar,
			started_at=EXCLUDED.started_at, paused_at=EXCLUDED.paused_at, paused_minutes=EXCLUDED.paused_minutes, stopped_at=EXCLUDED.stopped_at,
			due=EXCLUDED.due, breached=EXCLUDED.breached, fired=EXCLUDED.fired, next_at=EXCLUDED.next_at`,
			ticketID, k.Counter, k.Minutes, k.Calendar, k.StartedAt, k.PausedAt, k.PausedMinutes, k.StoppedAt, k.Due, k.Breached, core.NonNil(k.Fired), k.NextAt(p)); err != nil {
			return err
		}
		cn := f.cfg().Counter(k.Counter)
		if cn == nil {
			continue
		}
		var err error
		switch cn.Builtin {
		case "respond":
			_, err = tx.Exec(ctx, `UPDATE tickets SET respond_due=$2, responded_at=$3, sla_respond_breached=$4 WHERE id=$1`, ticketID, k.Due, k.StoppedAt, k.Breached)
		case "resolve":
			_, err = tx.Exec(ctx, `UPDATE tickets SET resolve_due=$2, paused_at=$3, paused_minutes=$4, sla_resolve_breached=$5 WHERE id=$1`, ticketID, k.Due, k.PausedAt, k.PausedMinutes, k.Breached)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// startClocks ouvre les compteurs d'un ticket qui vient d'être créé.
func (f *feature) startClocks(ctx context.Context, tx pgx.Tx, t Ticket, st *tc.Status, assigned bool) error {
	c := f.cfg()
	p, why := c.PolicyFor(t.Type, ptr(t.QueueKey))
	if p == nil {
		return nil
	}
	clocks := c.Retarget(nil, p, t.Type, ptr(t.QueueKey), t.PriorityKey, t.CreatedAt)
	clocks = c.Tick(clocks, tc.ClockEvent{Kind: "created", Status: st}, t.CreatedAt)
	if assigned {
		clocks = c.Tick(clocks, tc.ClockEvent{Kind: "assigned", Agent: true}, t.CreatedAt)
	}
	return f.saveClocks(ctx, tx, t.ID, clocks, p, why)
}

// advanceClocks applique aux compteurs les effets d'une modification. Le ticket
// doit être verrouillé par la transaction.
func (f *feature) advanceClocks(ctx context.Context, tx pgx.Tx, e *edit) error {
	retarget := slices.Contains(e.fields, "priority") || slices.Contains(e.fields, "queue")
	if !retarget && len(e.events) == 0 {
		return nil
	}
	c := f.cfg()
	clocks, err := loadClocks(ctx, tx, e.old.ID)
	if err != nil {
		return err
	}
	now := time.Now()
	p, why := c.Policy(e.old.SLAPolicy), e.old.SLAReason
	if retarget || p == nil {
		p, why = c.PolicyFor(e.next.Type, ptr(e.next.QueueKey))
	}
	if p == nil {
		// Aucune politique : les compteurs déjà ouverts suivent leur cours.
		if len(clocks) == 0 {
			return nil
		}
	} else if retarget {
		known := len(clocks)
		clocks = c.Retarget(clocks, p, e.next.Type, ptr(e.next.QueueKey), e.next.PriorityKey, now)
		if len(clocks) > known {
			// Compteurs apportés par la nouvelle politique : ils courent depuis la création.
			added := c.Tick(clocks[known:], tc.ClockEvent{Kind: "created", Status: f.workflow(ctx, &e.old).Initial()}, e.old.CreatedAt)
			clocks = append(clocks[:known:known], added...)
		}
	}
	for _, ev := range e.events {
		clocks = c.Tick(clocks, ev, now)
	}
	return f.saveClocks(ctx, tx, e.old.ID, clocks, p, why)
}

// tick applique un événement isolé : première réponse, action lancée.
func (f *feature) tick(ctx context.Context, t Ticket, kind string) {
	e := newEdit(t)
	e.events = []tc.ClockEvent{{Kind: kind, Agent: true}}
	if err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM tickets WHERE id=$1 FOR UPDATE`, t.ID); err != nil {
			return err
		}
		return f.advanceClocks(ctx, tx, e)
	}); err != nil {
		f.d.Log.Warn("compteurs SLA non mis à jour", "ticket", t.Ref, "err", err)
	}
}

// slaClocks : compteurs du ticket avec leur libellé, pour la fiche.
func (f *feature) slaClocks(ctx context.Context, ticketID string) []tc.Clock {
	l, err := loadClocks(ctx, f.d.DB, ticketID)
	if err != nil {
		return []tc.Clock{}
	}
	for i := range l {
		l[i].Label = l[i].Counter
		if cn := f.cfg().Counter(l[i].Counter); cn != nil {
			l[i].Label = cn.Label
		}
	}
	return l
}

// watchSLA traite les seuils atteints : dépassement, note, actions de la politique.
func (f *feature) watchSLA(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT s.ticket_id::text FROM ticket_sla s JOIN tickets t ON t.id=s.ticket_id
		WHERE s.next_at <= now() AND `+openSQL+` GROUP BY 1 ORDER BY min(s.next_at) LIMIT 500`)
	if err != nil {
		return
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return
	}
	type hit struct {
		counter *tc.Counter
		pct     int
	}
	for _, id := range ids {
		t, err := f.load(ctx, nil, id)
		if err != nil {
			continue
		}
		c := f.cfg()
		p, why := c.Policy(t.SLAPolicy), t.SLAReason
		if p == nil {
			p, why = c.PolicyFor(t.Type, ptr(t.QueueKey))
		}
		var hits []hit
		err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
			hits = nil
			if _, err := tx.Exec(ctx, `SELECT 1 FROM tickets WHERE id=$1 FOR UPDATE`, id); err != nil {
				return err
			}
			clocks, err := loadClocks(ctx, tx, id)
			if err != nil {
				return err
			}
			now := time.Now()
			for i := range clocks {
				if pct := clocks[i].Fire(p, now); pct > 0 {
					if cn := c.Counter(clocks[i].Counter); cn != nil {
						hits = append(hits, hit{cn, pct})
					}
				}
			}
			return f.saveClocks(ctx, tx, id, clocks, p, why)
		})
		if err != nil {
			f.d.Log.Warn("surveillance SLA", "ticket", t.Ref, "err", err)
			continue
		}
		for _, h := range hits {
			msg := slaMessage(h.counter, h.pct)
			_ = addComment(ctx, f.d.DB, id, "system", "SLA : "+msg, "", nil)
			if list := p.ActionsAt(h.counter.Key, h.pct); len(list) > 0 {
				f.runSLAActions(ctx, t, h.counter, h.pct, msg, list)
			}
			f.fire(ctx, id, tc.Event{Name: "sla", Counter: h.counter.Key, Pct: h.pct})
		}
	}
}

func slaMessage(c *tc.Counter, pct int) string {
	what := map[string]string{"respond": "de prise en charge", "resolve": "de résolution"}[c.Builtin]
	if what == "" {
		what = "« " + c.Label + " »"
	}
	if pct >= 100 {
		return "Délai " + what + " dépassé"
	}
	return fmt.Sprintf("%d %% du délai %s écoulé", pct, what)
}

// backfillSLA crée les compteurs des tickets de la 1.5 (au démarrage).
func (f *feature) backfillSLA(ctx context.Context) error {
	c := f.cfg()
	rows, err := f.d.DB.Query(ctx, `SELECT t.id::text, t.type, coalesce(q.key,''), t.priority_key, t.created_at, t.respond_due, t.resolve_due, t.responded_at,
			coalesce(t.resolved_at, t.closed_at), t.paused_at, t.paused_minutes, t.sla_respond_breached, t.sla_resolve_breached, t.sla_warned, t.status_category
		FROM tickets t LEFT JOIN ticket_queues q ON q.id=t.queue_id
		WHERE t.resolve_due IS NOT NULL AND NOT EXISTS (SELECT 1 FROM ticket_sla s WHERE s.ticket_id=t.id)`)
	if err != nil {
		return err
	}
	type old struct {
		id, typ, queue, prio, category string
		created                        time.Time
		respondDue, resolveDue         *time.Time
		responded, end, paused         *time.Time
		pausedMin                      int
		respondLate, resolveLate, warn bool
	}
	var list []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.typ, &o.queue, &o.prio, &o.created, &o.respondDue, &o.resolveDue, &o.responded, &o.end, &o.paused, &o.pausedMin,
			&o.respondLate, &o.resolveLate, &o.warn, &o.category); err != nil {
			rows.Close()
			return err
		}
		list = append(list, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range list {
		p, why := c.PolicyFor(o.typ, o.queue)
		done := !tc.OpenCategory(o.category)
		clocks := []tc.Clock{}
		for _, cn := range c.SLA.Counters {
			k := tc.Clock{Counter: cn.Key, StartedAt: &o.created, PausedAt: o.paused, PausedMinutes: o.pausedMin}
			if p != nil {
				k.Minutes, k.Calendar = c.Target(p, cn.Key, o.typ, o.queue, o.prio)
			}
			switch cn.Builtin {
			case "respond":
				k.Due, k.StoppedAt, k.Breached = o.respondDue, o.responded, o.respondLate
			case "resolve":
				k.Due, k.Breached = o.resolveDue, o.resolveLate
				if done {
					if k.StoppedAt = o.end; k.StoppedAt == nil {
						k.StoppedAt = &o.created
					}
				}
				if o.warn {
					k.Fired = append(k.Fired, c.SLA.WarnPct)
				}
			default:
				k.StoppedAt = o.responded
			}
			if k.StoppedAt != nil {
				k.PausedAt = nil
			}
			if k.Breached {
				k.Fired = append(k.Fired, 100)
			}
			clocks = append(clocks, k)
		}
		if err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error { return f.saveClocks(ctx, tx, o.id, clocks, p, why) }); err != nil {
			return err
		}
	}
	if len(list) > 0 {
		f.d.Log.Info("compteurs SLA repris de la 1.5", "tickets", len(list))
	}
	return nil
}

// slaState : état SLA affiché.
func slaState(tk *Ticket, warnPct int) string {
	if tk.ResolveDue == nil && tk.RespondDue == nil {
		return "none"
	}
	if tk.ResolveBreached || tk.RespondBreached {
		return "breached"
	}
	if !tk.Open() {
		return "met"
	}
	if tk.PausedAt != nil {
		return "paused"
	}
	now := time.Now()
	if (tk.ResolveDue != nil && now.After(*tk.ResolveDue)) || (tk.RespondedAt == nil && tk.RespondDue != nil && now.After(*tk.RespondDue)) {
		return "breached"
	}
	if tk.ResolveDue != nil {
		total := tk.ResolveDue.Sub(tk.CreatedAt)
		if total > 0 && now.Sub(tk.CreatedAt) >= total*time.Duration(warnPct)/100 {
			return "warning"
		}
	}
	return "ok"
}
