package topology

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
)

// CI-groupes (1.5.1) : un CI marqué « groupe » (topo_containers) s'affiche dans
// les vues comme une boîte qui contient les CI qu'il héberge (relation
// « héberge »), par exemple un hôte Proxmox et ses VM / LXC.

const maxNestedHosts = 4

// withGroups ajoute aux nœuds d'une vue les CI placés à la main (added) et le
// contenu des CI-groupes, en rattachant chaque CI hébergé à son hôte.
func (f *feature) withGroups(ctx context.Context, nodes []*Node, added []string, site string) ([]*Node, error) {
	byID := map[string]*Node{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	missing := []string{}
	for _, id := range added {
		if byID[id] == nil {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		m, err := f.nodes(ctx, missing, site)
		if err != nil {
			return nil, err
		}
		for _, n := range sorted(m) {
			n.Added = true
			byID[n.ID] = n
			nodes = append(nodes, n)
		}
	}
	containers := map[string]bool{}
	rows, err := f.d.DB.Query(ctx, `SELECT ci_id::text FROM topo_containers`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			containers[id] = true
		}
	}
	rows.Close()
	if len(containers) == 0 {
		return nodes, nil
	}
	// ancestor : vrai si a est b ou un parent (CI-groupe) de b.
	ancestor := func(a, b string) bool {
		for i, cur := 0, b; cur != "" && i < 50; i++ {
			if cur == a {
				return true
			}
			n := byID[cur]
			if n == nil {
				return false
			}
			cur = n.Parent
		}
		return false
	}
	frontier := []string{}
	for id := range containers {
		if byID[id] != nil {
			frontier = append(frontier, id)
		}
	}
	for depth := 0; depth < maxNestedHosts && len(frontier) > 0; depth++ {
		type pair struct{ host, guest string }
		var pairs []pair
		rows, err := f.d.DB.Query(ctx, `SELECT r.source_id::text, r.target_id::text FROM ci_relations r JOIN cis c ON c.id=r.target_id
			WHERE r.type='hosts' AND r.source_id::text = ANY($1) AND c.status <> 'retired' ORDER BY c.name`, frontier)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p pair
			if rows.Scan(&p.host, &p.guest) == nil {
				pairs = append(pairs, p)
			}
		}
		rows.Close()
		load := []string{}
		for _, p := range pairs {
			if byID[p.guest] == nil {
				load = append(load, p.guest)
			}
		}
		if len(load) > 0 {
			m, err := f.nodes(ctx, load, site)
			if err != nil {
				return nil, err
			}
			for _, n := range sorted(m) {
				byID[n.ID] = n
				nodes = append(nodes, n)
			}
		}
		next := []string{}
		for _, p := range pairs {
			host, guest := byID[p.host], byID[p.guest]
			if host == nil || guest == nil || ancestor(guest.ID, host.ID) {
				continue
			}
			host.Container = true
			if guest.Parent == "" || !byID[guest.Parent].isContainer() {
				guest.Parent = host.ID
			}
			if containers[guest.ID] {
				next = append(next, guest.ID)
			}
		}
		frontier = next
	}
	for id := range containers {
		if n := byID[id]; n != nil {
			n.Container = true
		}
	}
	return nodes, nil
}

func (n *Node) isContainer() bool { return n != nil && n.Container }

func (f *feature) listContainers(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT t.ci_id::text, c.name, t.created_by, t.created_at,
		(SELECT count(*) FROM ci_relations x WHERE x.type='hosts' AND x.source_id=t.ci_id)
		FROM topo_containers t JOIN cis c ON c.id=t.ci_id ORDER BY c.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, by string
		var at any
		var hosted int
		if rows.Scan(&id, &name, &by, &at, &hosted) == nil {
			out = append(out, map[string]any{"ci_id": id, "name": name, "created_by": by, "created_at": at, "hosted": hosted})
		}
	}
	core.OK(w, out)
}

func (f *feature) setContainer(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	ci := chi.URLParam(r, "ci")
	var name string
	if err := f.d.DB.QueryRow(ctx, `SELECT name FROM cis WHERE id::text=$1`, ci).Scan(&name); err != nil {
		core.Fail(w, r, core.ErrNotFound("CI introuvable"))
		return
	}
	var err error
	if in.Enabled {
		_, err = f.d.DB.Exec(ctx, `INSERT INTO topo_containers(ci_id, created_by) VALUES ($1,$2) ON CONFLICT DO NOTHING`, ci, core.ActorFrom(ctx).Username)
	} else {
		_, err = f.d.DB.Exec(ctx, `DELETE FROM topo_containers WHERE ci_id::text=$1`, ci)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.container", name, "", map[string]any{"ci": ci, "enabled": in.Enabled})
	core.OK(w, map[string]any{"ok": true})
}

// viewRelations : relations CMDB tracées dans chaque vue. Les relations
// administratives (« couvert par », « fourni par ») n'y figurent pas.
var viewRelations = map[string][]string{
	"physical": {"hosts", "connected_to", "located_in"},
	"logical":  {"hosts", "connected_to"},
	"services": {"hosts", "depends_on", "connected_to", "installed_on", "located_in"},
}

// relatedCIs : CI en service reliés entre eux par une relation de ces types.
func (f *feature) relatedCIs(ctx context.Context, types []string) ([]string, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT r.source_id::text, r.target_id::text FROM ci_relations r
		JOIN cis a ON a.id=r.source_id JOIN cis b ON b.id=r.target_id
		WHERE r.type = ANY($1) AND a.status <> 'retired' AND b.status <> 'retired'`, types)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		ids = append(ids, a, b)
	}
	return ids, rows.Err()
}

// pairKey identifie deux CI sans tenir compte du sens.
func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// withRelations complète les arêtes avec les relations CMDB entre les CI déjà
// présents (types de viewRelations). Un CI ajouté à la main ou sorti de son
// CI-groupe reste ainsi relié. « connecté à » s'efface devant un lien réseau
// visible entre les deux mêmes CI : c'est la même connexion.
func (f *feature) withRelations(ctx context.Context, kind string, nodes []*Node, edges []Edge) ([]Edge, error) {
	ids := make([]string, 0, len(nodes))
	for _, n := range nodes {
		ids = append(ids, n.ID)
	}
	if len(ids) < 2 {
		return edges, nil
	}
	have := map[string]bool{}
	linked := map[string]bool{}
	for _, e := range edges {
		have[e.ID] = true
		if e.LinkID != "" && !e.Hidden {
			linked[pairKey(e.Source, e.Target)] = true
		}
	}
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, source_id::text, target_id::text, type, source_port, target_port, note FROM ci_relations
		WHERE source_id::text = ANY($1) AND target_id::text = ANY($1) AND type = ANY($2) ORDER BY id`, ids, viewRelations[kind])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Edge
		if err := rows.Scan(&e.ID, &e.Source, &e.Target, &e.Kind, &e.SourcePort, &e.TargetPort, &e.Note); err != nil {
			return nil, err
		}
		if have[e.ID] || (e.Kind == "connected_to" && linked[pairKey(e.Source, e.Target)]) {
			continue
		}
		e.Label = cmdb.RelationTypes[e.Kind][0]
		have[e.ID] = true
		edges = append(edges, e)
	}
	return edges, rows.Err()
}
