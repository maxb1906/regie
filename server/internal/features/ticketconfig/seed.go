package ticketconfig

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
)

// lockKey : verrou consultatif des écritures de configuration.
const lockKey = 7462016

// seed génère la version 1 à partir des réglages de la 1.5, une seule fois.
func (s *Service) seed(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ticket_config_versions WHERE state='published'`).Scan(&n); err != nil || n > 0 {
			return err
		}
		l, err := legacy(ctx, tx)
		if err != nil {
			return err
		}
		docs := Preset(l)
		for _, i := range Validate(FromDocs(docs), nil) {
			s.d.Log.Warn("configuration du ticketing reprise de la 1.5", "niveau", i.Level, "domaine", i.Domain, "message", i.Message)
		}
		for _, d := range docs {
			raw, err := json.Marshal(d.Doc)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO ticket_config_versions(domain, key, version, state, doc, comment, author, published_by_name, published_at)
				VALUES ($1,$2,1,'published',$3,'Préréglage « ITIL Régie » et réglages existants','Régie','Régie',now())`, d.Domain, d.Key, raw); err != nil {
				return err
			}
			if c, ok := d.Doc.(*CategoriesDoc); ok {
				for _, x := range c.Categories {
					if _, err := tx.Exec(ctx, `UPDATE tickets SET category_key=$1 WHERE lower(category)=lower($2)`, x.Key, x.Label); err != nil {
						return err
					}
				}
			}
			if q, ok := d.Doc.(*QueuesDoc); ok {
				if err := projectQueues(ctx, tx, q); err != nil {
					return err
				}
			}
		}
		// Tickets existants : version 1 de leur workflow.
		_, err = tx.Exec(ctx, `UPDATE tickets t SET workflow_version_id=v.id FROM ticket_config_versions v
			WHERE v.domain='workflow' AND v.key=t.workflow_key AND v.version=1 AND t.workflow_version_id IS NULL`)
		return err
	})
}

// legacy relit les réglages de la 1.5 et donne une clé aux files existantes.
func legacy(ctx context.Context, tx pgx.Tx) (Legacy, error) {
	l := DefaultLegacy()
	setting := func(key string, v any) error {
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&raw)
		if core.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return json.Unmarshal(raw, v)
	}
	var old struct {
		AutoCloseDays *int       `json:"auto_close_days"`
		Matrix        *[3][3]int `json:"matrix"`
		Categories    []string   `json:"categories"`
		WarnPct       int        `json:"warn_pct"`
		DefaultQueue  string     `json:"default_queue_id"`
	}
	if err := setting("tickets", &old); err != nil {
		return l, err
	}
	if old.AutoCloseDays != nil {
		l.AutoCloseDays = min(max(*old.AutoCloseDays, 0), 365)
	}
	if old.Matrix != nil {
		l.Matrix = *old.Matrix
	}
	if old.Categories != nil {
		l.Categories = old.Categories
	}
	if old.WarnPct > 0 && old.WarnPct < 100 {
		l.WarnPct = old.WarnPct
	}
	cab := struct {
		ApproverIDs     []string `json:"approver_ids"`
		Quorum          int      `json:"quorum"`
		EmergencyQuorum int      `json:"emergency_quorum"`
		Veto            bool     `json:"veto"`
	}{Quorum: 1, EmergencyQuorum: 1, Veto: true}
	if err := setting("cab", &cab); err != nil {
		return l, err
	}
	l.Quorum, l.EmergencyQuorum, l.Veto = min(max(cab.Quorum, 1), 20), min(max(cab.EmergencyQuorum, 1), 20), cab.Veto
	each := func(q string, args []any, scan func(pgx.Rows) error) error {
		rows, err := tx.Query(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	if len(cab.ApproverIDs) > 0 {
		if err := each(`SELECT username FROM users WHERE id::text=ANY($1) ORDER BY username`, []any{cab.ApproverIDs}, func(r pgx.Rows) error {
			var u string
			err := r.Scan(&u)
			l.CABUsers = append(l.CABUsers, u)
			return err
		}); err != nil {
			return l, err
		}
	}

	// Calendriers : identifiant 1.5 → clé.
	cals, used := map[string]string{}, map[string]bool{}
	l.Calendars = nil
	if err := each(`SELECT id::text, name, timezone, hours, belgian_holidays, extra_holidays::text[] FROM sla_calendars ORDER BY (name='Heures ouvrées') DESC, name`, nil, func(r pgx.Rows) error {
		var id string
		var c CalendarDef
		var hours []byte
		if err := r.Scan(&id, &c.Label, &c.Timezone, &hours, &c.Belgian, &c.Extra); err != nil {
			return err
		}
		c.Key = Slug(c.Label, used)
		cals[id] = c.Key
		err := json.Unmarshal(hours, &c.Hours)
		l.Calendars = append(l.Calendars, c)
		return err
	}); err != nil {
		return l, err
	}
	l.Targets = nil
	if err := each(`SELECT type, priority, respond_minutes, resolve_minutes, coalesce(calendar_id::text,'') FROM sla_targets ORDER BY type, priority`, nil, func(r pgx.Rows) error {
		var t LegacyTarget
		var cal string
		err := r.Scan(&t.Type, &t.Priority, &t.Respond, &t.Resolve, &cal)
		t.Calendar = cals[cal]
		l.Targets = append(l.Targets, t)
		return err
	}); err != nil {
		return l, err
	}

	// Files : la table garde les identifiants, le document les clés.
	ids := []string{}
	queues := []Queue{}
	used = map[string]bool{}
	if err := each(`SELECT q.id::text, q.name, q.description, q.email, coalesce(array_agg(u.username ORDER BY u.username) FILTER (WHERE u.id IS NOT NULL),'{}')
		FROM ticket_queues q LEFT JOIN ticket_queue_members m ON m.queue_id=q.id LEFT JOIN users u ON u.id=m.user_id GROUP BY q.id ORDER BY q.name`, nil, func(r pgx.Rows) error {
		var id string
		var q Queue
		var members []string
		if err := r.Scan(&id, &q.Label, &q.Description, &q.Email, &members); err != nil {
			return err
		}
		q.Key = Slug(q.Label, used)
		for _, u := range members {
			q.Members = append(q.Members, Member{Kind: "user", Value: u})
		}
		ids, queues = append(ids, id), append(queues, q)
		return nil
	}); err != nil {
		return l, err
	}
	if len(queues) > 0 {
		l.Queues, l.DefaultQueue = queues, queues[0].Key
		for i, q := range queues {
			if ids[i] == old.DefaultQueue {
				l.DefaultQueue = q.Key
			}
			if _, err := tx.Exec(ctx, `UPDATE ticket_queues SET key=$2 WHERE id::text=$1`, ids[i], q.Key); err != nil {
				return l, err
			}
		}
	}
	return l, nil
}
