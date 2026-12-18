// Package rbac : contrôle d'accès par rôle, limité à des groupes de machines.
package rbac

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/core"
)

// Principal : utilisateur authentifié et ses droits.
type Principal struct {
	UserID      string   `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Role        string   `json:"role"`
	Permissions []string `json:"permissions"`
	AllGroups   bool     `json:"all_groups"`
	GroupIDs    []string `json:"group_ids"`
}

type key struct{}

// With attache le principal au contexte.
func With(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, key{}, p)
}

// From retourne le principal (nil si anonyme).
func From(ctx context.Context) *Principal {
	p, _ := ctx.Value(key{}).(*Principal)
	return p
}

// Can : la permission est-elle accordée ? "*" donne tout.
func (p *Principal) Can(perm string) bool {
	if p == nil {
		return false
	}
	return slices.Contains(p.Permissions, "*") || slices.Contains(p.Permissions, perm)
}

// IsAdmin : rôle administrateur.
func (p *Principal) IsAdmin() bool { return p != nil && slices.Contains(p.Permissions, "*") }

// Unrestricted : voit toutes les machines.
func (p *Principal) Unrestricted() bool { return p != nil && (p.AllGroups || p.IsAdmin()) }

// Require refuse la requête si la permission manque.
func Require(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := From(r.Context())
			if p == nil {
				core.Fail(w, r, core.ErrUnauthorized("Authentification requise"))
				return
			}
			if !p.Can(perm) {
				core.Fail(w, r, core.ErrForbidden("Permission manquante : "+perm))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAny refuse la requête si aucune des permissions n'est accordée.
func RequireAny(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := From(r.Context())
			switch {
			case p == nil:
				core.Fail(w, r, core.ErrUnauthorized("Authentification requise"))
			case !slices.ContainsFunc(perms, p.Can):
				core.Fail(w, r, core.ErrForbidden("Permission manquante : "+strings.Join(perms, " ou ")))
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// Scope ajoute à args la liste des groupes autorisés et retourne une condition SQL
// sur la colonne de groupe donnée (ex. "m.group_id"). Les machines sans groupe ne sont
// visibles que des utilisateurs sans restriction.
func (p *Principal) Scope(col string, args *[]any) string {
	if p.Unrestricted() {
		return "TRUE"
	}
	*args = append(*args, core.NonNil(p.GroupIDs))
	return fmt.Sprintf("(%s::text = ANY($%d::text[]))", col, len(*args))
}

// CanGroup : le groupe est-il dans le périmètre ?
func (p *Principal) CanGroup(groupID string) bool {
	if p.Unrestricted() {
		return true
	}
	return groupID != "" && slices.Contains(p.GroupIDs, groupID)
}

// CheckMachine vérifie que la machine existe et est dans le périmètre (404 sinon,
// pour ne pas révéler l'existence d'une machine hors périmètre).
func CheckMachine(ctx context.Context, db *pgxpool.Pool, p *Principal, machineID string) error {
	var group *string
	err := db.QueryRow(ctx, `SELECT group_id::text FROM machines WHERE id::text = $1`, machineID).Scan(&group)
	if err != nil {
		if core.IsNoRows(err) {
			return core.ErrNotFound("Machine introuvable")
		}
		return err
	}
	if p.Unrestricted() {
		return nil
	}
	if group == nil || !slices.Contains(p.GroupIDs, *group) {
		return core.ErrNotFound("Machine introuvable")
	}
	return nil
}

// CheckMachines vérifie un ensemble de machines (ex. cibles d'un job).
func CheckMachines(ctx context.Context, db *pgxpool.Pool, p *Principal, ids []string) error {
	if p.Unrestricted() || len(ids) == 0 {
		return nil
	}
	var outside int
	err := db.QueryRow(ctx, `SELECT count(*) FROM machines WHERE id::text = ANY($1::text[])
		AND (group_id IS NULL OR NOT (group_id::text = ANY($2::text[])))`, ids, core.NonNil(p.GroupIDs)).Scan(&outside)
	if err != nil {
		return err
	}
	if outside > 0 {
		return core.ErrForbidden(fmt.Sprintf("%d machine(s) ciblée(s) hors de votre périmètre", outside))
	}
	return nil
}

// CheckTargets vérifie un ciblage avant résolution : groupes et sites doivent être
// dans le périmètre ; « toutes les machines » est réservé aux utilisateurs sans restriction.
func CheckTargets(ctx context.Context, db *pgxpool.Pool, p *Principal, t core.Targets) error {
	if p.Unrestricted() {
		return nil
	}
	if t.All {
		return core.ErrForbidden("Cibler tout le parc est réservé aux comptes sans restriction de groupe")
	}
	for _, g := range t.GroupIDs {
		if !p.CanGroup(g) {
			return core.ErrForbidden("Groupe hors de votre périmètre")
		}
	}
	if len(t.SiteIDs) > 0 {
		// Un site n'est ciblable que si tous ses groupes sont autorisés.
		var outside int
		err := db.QueryRow(ctx, `SELECT count(*) FROM groups WHERE site_id::text = ANY($1::text[]) AND NOT (id::text = ANY($2::text[]))`,
			t.SiteIDs, core.NonNil(p.GroupIDs)).Scan(&outside)
		if err != nil {
			return err
		}
		if outside > 0 {
			return core.ErrForbidden("Site partiellement hors de votre périmètre")
		}
	}
	return CheckMachines(ctx, db, p, t.MachineIDs)
}

// AllPermissions : liste de référence (affichage de l'écran des rôles).
var AllPermissions = []string{
	"machines.read", "machines.write", "jobs.read", "jobs.run",
	"scripts.read", "scripts.write", "scripts.run",
	"terminal.use", "files.read", "files.write",
	"discovery.read", "discovery.run", "credentials.write",
	"catalog.read", "catalog.write", "catalog.deploy",
	"config.read", "config.write", "config.apply", "laps.read",
	"remote.use", "monitoring.read", "alerts.read", "alerts.write",
	"patch.read", "patch.approve", "audit.read",
	"users.admin", "settings.admin", "agents.enroll",
	"cmdb.read", "cmdb.write", "tickets.read", "tickets.write", "tickets.assign",
	"changes.approve", "topology.edit", "updatepolicy.read", "updatepolicy.manage",
	"kb.read", "kb.write", "announcements.write", "reports.read", "reports.manage", "diskkeys.read", "power.use",
	"tickets.config.workflows", "tickets.config.priorities", "tickets.config.queues", "tickets.config.forms", "tickets.config.publish",
}
