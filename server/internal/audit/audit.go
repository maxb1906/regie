// Package audit tient le journal d'audit chaîné : chaque entrée contient le
// hachage de la précédente, ce qui rend toute modification a posteriori détectable.
package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/core"
)

// Genesis est le « hachage précédent » de la première entrée.
const Genesis = "0000000000000000000000000000000000000000000000000000000000000000"

// Log écrit et vérifie le journal.
type Log struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Log { return &Log{db: db} }

// Entry : une ligne du journal.
type Entry struct {
	ID        int64           `json:"id"`
	TS        time.Time       `json:"ts"`
	UserID    *string         `json:"user_id,omitempty"`
	Username  string          `json:"username"`
	IP        string          `json:"ip"`
	Action    string          `json:"action"`
	Target    string          `json:"target"`
	MachineID *string         `json:"machine_id,omitempty"`
	Detail    json.RawMessage `json:"detail"`
	PrevHash  string          `json:"prev_hash"`
	Hash      string          `json:"hash"`
}

// canonical normalise le JSON (clés triées) pour un hachage stable après stockage jsonb.
func canonical(detail any) ([]byte, error) {
	b, err := json.Marshal(detail)
	if err != nil {
		return nil, err
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	if v == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(v)
}

func computeHash(prev string, ts time.Time, username, ip, action, target, machineID string, detail []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%s|%s|%s|%s|%s|", prev, ts.UTC().Format(time.RFC3339Nano), username, ip, action, target, machineID)
	h.Write(detail)
	return hex.EncodeToString(h.Sum(nil))
}

// Record ajoute une entrée. L'acteur est lu dans le contexte (core.Actor).
// machineID peut être vide. Ne retourne une erreur que si l'écriture échoue :
// les appelants doivent la propager (une action non auditée ne doit pas réussir).
func (l *Log) Record(ctx context.Context, action, target, machineID string, detail any) error {
	a := core.ActorFrom(ctx)
	if detail == nil {
		detail = map[string]any{}
	}
	if a.Via != "" { // 1.5 : action faite avec un jeton d'API
		detail = map[string]any{"via": a.Via, "detail": detail}
	}
	det, err := canonical(detail)
	if err != nil {
		return err
	}
	ts := time.Now().UTC().Truncate(time.Microsecond)
	ctx = context.WithoutCancel(ctx) // une action engagée doit être tracée même si le client coupe
	return pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// Sérialise les écritures pour garantir une chaîne linéaire.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7462002)`); err != nil {
			return err
		}
		prev := Genesis
		err := tx.QueryRow(ctx, `SELECT hash FROM audit_log ORDER BY id DESC LIMIT 1`).Scan(&prev)
		if err != nil && !core.IsNoRows(err) {
			return err
		}
		hash := computeHash(prev, ts, a.Username, a.IP, action, target, machineID, det)
		var uid, mid any
		if a.UserID != "" {
			uid = a.UserID
		}
		if machineID != "" {
			mid = machineID
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_log(ts, user_id, username, ip, action, target, machine_id, detail, prev_hash, hash)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, ts, uid, a.Username, a.IP, action, target, mid, det, prev, hash)
		return err
	})
}

// VerifyResult : résultat de la vérification d'intégrité.
type VerifyResult struct {
	OK       bool   `json:"ok"`
	Checked  int    `json:"checked"`
	BrokenAt int64  `json:"broken_at,omitempty"`
	Message  string `json:"message"`
}

// Verify recalcule toute la chaîne.
func (l *Log) Verify(ctx context.Context) (VerifyResult, error) {
	rows, err := l.db.Query(ctx, `SELECT id, ts, username, ip, action, target, coalesce(machine_id::text,''), detail, prev_hash, hash
		FROM audit_log ORDER BY id`)
	if err != nil {
		return VerifyResult{}, err
	}
	defer rows.Close()
	prev := Genesis
	n := 0
	for rows.Next() {
		var (
			id                                         int64
			ts                                         time.Time
			username, ip, action, target, mid, ph, hsh string
			detail                                     []byte
		)
		if err := rows.Scan(&id, &ts, &username, &ip, &action, &target, &mid, &detail, &ph, &hsh); err != nil {
			return VerifyResult{}, err
		}
		var v any
		_ = json.Unmarshal(detail, &v)
		det, _ := canonical(v)
		if ph != prev {
			return VerifyResult{OK: false, Checked: n, BrokenAt: id, Message: fmt.Sprintf("Chaîne rompue à l'entrée %d : hachage précédent incohérent", id)}, nil
		}
		if computeHash(prev, ts, username, ip, action, target, mid, det) != hsh {
			return VerifyResult{OK: false, Checked: n, BrokenAt: id, Message: fmt.Sprintf("Entrée %d modifiée : hachage invalide", id)}, nil
		}
		prev = hsh
		n++
	}
	if err := rows.Err(); err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{OK: true, Checked: n, Message: fmt.Sprintf("%d entrées vérifiées, chaîne intègre", n)}, nil
}

// List retourne les entrées filtrées (plus récentes d'abord).
// restrict (facultatif) ajoute une condition SQL de périmètre ; il reçoit la liste
// des arguments pour y ajouter les siens.
func (l *Log) List(ctx context.Context, r *http.Request, restrict func(args *[]any) string) (core.Paged[Entry], error) {
	p := core.ParsePage(r)
	q := r.URL.Query()
	where := "WHERE TRUE"
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND "+cond, len(args))
	}
	if v := q.Get("machine_id"); v != "" {
		add("machine_id::text = $%d", v)
	}
	if v := q.Get("username"); v != "" {
		add("username ILIKE $%d", core.LikePattern(v))
	}
	if v := q.Get("action"); v != "" {
		add("action ILIKE $%d", core.LikePattern(v))
	}
	if v := q.Get("q"); v != "" {
		add("(action || ' ' || target || ' ' || detail::text) ILIKE $%d", core.LikePattern(v))
	}
	if restrict != nil {
		where += " AND " + restrict(&args)
	}
	var total int
	if err := l.db.QueryRow(ctx, "SELECT count(*) FROM audit_log "+where, args...).Scan(&total); err != nil {
		return core.Paged[Entry]{}, err
	}
	args = append(args, p.PerPage, p.Offset())
	rows, err := l.db.Query(ctx, `SELECT id, ts, user_id::text, username, ip, action, target, machine_id::text, detail, prev_hash, hash
		FROM audit_log `+where+` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return core.Paged[Entry]{}, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.TS, &e.UserID, &e.Username, &e.IP, &e.Action, &e.Target, &e.MachineID, &e.Detail, &e.PrevHash, &e.Hash); err != nil {
			return core.Paged[Entry]{}, err
		}
		out = append(out, e)
	}
	return core.NewPaged(out, total, p), rows.Err()
}
