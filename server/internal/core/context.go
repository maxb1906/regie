package core

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Actor : qui agit (utilisateur connecté ou système), propagé dans le contexte
// pour le journal d'audit.
type Actor struct {
	UserID   string
	Username string
	IP       string
	// Via (1.5) : jeton d'API utilisé, noté dans l'audit.
	Via string
}

type actorKey struct{}

// WithActor attache l'acteur au contexte.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, a)
}

// ActorFrom retourne l'acteur (ou "system").
func ActorFrom(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok {
		return a
	}
	return Actor{Username: "system"}
}

// Targets : ciblage commun à tous les lots (machine, groupe, site).
type Targets struct {
	MachineIDs []string `json:"machine_ids,omitempty"`
	GroupIDs   []string `json:"group_ids,omitempty"`
	SiteIDs    []string `json:"site_ids,omitempty"`
	All        bool     `json:"all,omitempty"`
}

// NormDN normalise un nom distinctif LDAP pour la comparaison.
func NormDN(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), ", ", ","))
}

// Empty indique l'absence de cible.
func (t Targets) Empty() bool {
	return !t.All && len(t.MachineIDs) == 0 && len(t.GroupIDs) == 0 && len(t.SiteIDs) == 0
}

// ResolveTargets retourne les machines (non révoquées) visées.
func ResolveTargets(ctx context.Context, db *pgxpool.Pool, t Targets) ([]string, error) {
	rows, err := db.Query(ctx, `
		SELECT DISTINCT m.id::text FROM machines m
		LEFT JOIN groups g ON g.id = m.group_id
		WHERE NOT m.revoked AND (
		      $4
		   OR m.id::text = ANY($1::text[])
		   OR m.group_id::text = ANY($2::text[])
		   OR g.site_id::text = ANY($3::text[]))`,
		NonNil(t.MachineIDs), NonNil(t.GroupIDs), NonNil(t.SiteIDs), t.All)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// MachineMatches indique si une machine est visée par un ciblage.
func MachineMatches(ctx context.Context, db *pgxpool.Pool, t Targets, machineID string) (bool, error) {
	if t.All {
		return true, nil
	}
	var ok bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM machines m LEFT JOIN groups g ON g.id = m.group_id
		WHERE m.id = $1 AND (m.id::text = ANY($2::text[]) OR m.group_id::text = ANY($3::text[]) OR g.site_id::text = ANY($4::text[])))`,
		machineID, NonNil(t.MachineIDs), NonNil(t.GroupIDs), NonNil(t.SiteIDs)).Scan(&ok)
	return ok, err
}

// GetSetting lit un réglage JSON (false si absent).
func GetSetting(ctx context.Context, db *pgxpool.Pool, key string, v any) (bool, error) {
	var raw []byte
	err := db.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&raw)
	if IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

// SetSetting écrit un réglage JSON.
func SetSetting(ctx context.Context, db *pgxpool.Pool, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO settings(key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, key, b)
	return err
}
