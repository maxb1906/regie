package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// OpenDB ouvre le pool PostgreSQL.
func OpenDB(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("DSN invalide : %w", err)
	}
	if cfg.MaxConns < 20 {
		cfg.MaxConns = 20
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connexion PostgreSQL : %w", err)
	}
	return pool, nil
}

// Migrate applique les fichiers NNNN_*.sql non encore appliqués, dans l'ordre
// numérique. Chaque lot dispose de sa plage (voir CLAUDE.md).
func Migrate(ctx context.Context, db *pgxpool.Pool, files fs.FS, log *slog.Logger) error {
	if _, err := db.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	// Verrou consultatif : plusieurs instances ne migrent pas en même temps.
	if _, err := db.Exec(ctx, `SELECT pg_advisory_lock(7462001)`); err != nil {
		return err
	}
	defer db.Exec(context.Background(), `SELECT pg_advisory_unlock(7462001)`)

	entries, err := fs.Glob(files, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(entries)
	for _, name := range entries {
		var exists bool
		if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, name).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		sqlb, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sqlb)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES ($1)`, name)
			return err
		})
		if err != nil {
			return fmt.Errorf("migration %s : %w", name, err)
		}
		log.Info("migration appliquée", "fichier", name)
	}
	return nil
}

// IsUniqueViolation indique une violation de contrainte d'unicité.
func IsUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// IsNoRows indique une absence de résultat.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// LikePattern échappe une saisie utilisateur pour ILIKE.
func LikePattern(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}
