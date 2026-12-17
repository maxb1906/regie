package probes

import (
	"context"
	"strings"

	"github.com/maxb1906/regie/server/internal/features/monitoring"
)

// Parent : élément dont dépend une machine ou une sonde.
type Parent struct {
	Kind string `json:"kind"` // machine | probe
	ID   string `json:"id"`
	Name string `json:"name"`
	Down bool   `json:"down"`
}

// Decide : maintenance → aucune alerte ; un parent en panne → alerte masquée.
func Decide(maintenance bool, parents []Parent) monitoring.Suppression {
	if maintenance {
		return monitoring.Suppression{Maintenance: true}
	}
	var down []string
	for _, p := range parents {
		if p.Down {
			label := "machine " + p.Name
			if p.Kind == "probe" {
				label = "sonde " + p.Name
			}
			down = append(down, label)
		}
	}
	if len(down) == 0 {
		return monitoring.Suppression{}
	}
	return monitoring.Suppression{MaskedBy: "Dépend de : " + strings.Join(down, ", ") + " (en panne)"}
}

// inMaintenance : une maintenance active couvre-t-elle la machine (ou son
// groupe), ou la sonde (ou sa machine, ou son groupe) ?
func (f *feature) inMaintenance(ctx context.Context, kind, id string) bool {
	var q string
	switch kind {
	case "machine":
		q = `SELECT EXISTS(SELECT 1 FROM maintenances mt, machines m WHERE m.id::text=$1 AND now() BETWEEN mt.starts_at AND mt.ends_at
			AND ((mt.scope_kind='machine' AND mt.scope_id=m.id) OR (mt.scope_kind='group' AND mt.scope_id=m.group_id)))`
	case "probe":
		q = `SELECT EXISTS(SELECT 1 FROM maintenances mt, probes p LEFT JOIN machines m ON m.id=p.machine_id
			WHERE p.id::text=$1 AND now() BETWEEN mt.starts_at AND mt.ends_at
			AND ((mt.scope_kind='probe' AND mt.scope_id=p.id) OR (mt.scope_kind='machine' AND mt.scope_id=p.machine_id)
			  OR (mt.scope_kind='group' AND (mt.scope_id=p.group_id OR mt.scope_id=m.group_id))))`
	default:
		return false
	}
	var ok bool
	_ = f.d.DB.QueryRow(ctx, q, id).Scan(&ok)
	return ok
}

// parents : parents directs et leur état (sonde en échec confirmé, machine hors ligne).
func (f *feature) parents(ctx context.Context, kind, id string) []Parent {
	rows, err := f.d.DB.Query(ctx, `SELECT d.parent_kind, d.parent_id::text,
		coalesce(m.hostname, p.name, '?'),
		CASE WHEN d.parent_kind='machine' THEN coalesce(NOT m.online, false)
		     ELSE coalesce(p.enabled AND p.status='fail' AND p.failures >= p.failures_to_alert, false) END
		FROM monitor_dependencies d
		LEFT JOIN machines m ON d.parent_kind='machine' AND m.id=d.parent_id
		LEFT JOIN probes p ON d.parent_kind='probe' AND p.id=d.parent_id
		WHERE d.child_kind=$1 AND d.child_id::text=$2`, kind, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Parent
	for rows.Next() {
		var p Parent
		if rows.Scan(&p.Kind, &p.ID, &p.Name, &p.Down) == nil {
			out = append(out, p)
		}
	}
	return out
}

// suppression : décision pour une machine ou une sonde.
func (f *feature) suppression(ctx context.Context, kind, id string) monitoring.Suppression {
	return Decide(f.inMaintenance(ctx, kind, id), f.parents(ctx, kind, id))
}

// WouldCycle : ajouter parent → enfant créerait-il une boucle ? edges : enfant → parents.
func WouldCycle(edges map[string][]string, child, parent string) bool {
	seen := map[string]bool{}
	stack := []string{parent}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == child {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, edges[n]...)
	}
	return false
}
