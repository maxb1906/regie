package topology

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
)

// CI-groupes (1.5.1) : un CI marqué « groupe » (topo_containers) s'affiche dans
// les vues comme une boîte qui contient les CI qu'il héberge (relation
// « héberge »), par exemple un hôte Proxmox et ses VM / LXC.
//
// Depuis la 1.7, un hôte est encadré d'office dans Physique et Services, autour
// des CI hébergés déjà présents, sauf refus (topo_containers.enabled = false).

const maxNestedHosts = 4

// withGroups ajoute aux nœuds d'une vue les CI placés à la main (added) et le
// contenu des CI-groupes, en rattachant chaque CI hébergé à son hôte.
func (f *feature) withGroups(ctx context.Context, kind string, nodes []*Node, added []string, site string) ([]*Node, error) {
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
	rows, err := f.d.DB.Query(ctx, `SELECT ci_id::text FROM topo_containers WHERE enabled`)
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
			if host == nil || guest == nil || ancestor(byID, guest.ID, host.ID) {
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
	if kind == "logical" { // le cadre y est déjà le sous-réseau
		return nodes, nil
	}
	return nodes, f.autoFrames(ctx, byID)
}

// ancestor : vrai si a est b ou un parent (CI-groupe) de b.
func ancestor(byID map[string]*Node, a, b string) bool {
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

// autoFrames encadre les hôtes présents autour de leurs CI hébergés présents.
func (f *feature) autoFrames(ctx context.Context, byID map[string]*Node) error {
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	rows, err := f.d.DB.Query(ctx, `SELECT r.source_id::text, r.target_id::text FROM ci_relations r
		WHERE r.type='hosts' AND r.source_id::text = ANY($1) AND r.target_id::text = ANY($1)
		AND NOT EXISTS (SELECT 1 FROM topo_containers t WHERE t.ci_id=r.source_id AND NOT t.enabled) ORDER BY r.created_at, r.id`, ids)
	if err != nil {
		return err
	}
	pairs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (hosting, error) {
		var p hosting
		err := row.Scan(&p.host, &p.guest)
		return p, err
	})
	if err != nil {
		return err
	}
	attachGuests(byID, pairs)
	for _, n := range byID {
		if host := byID[n.Parent]; host != nil && host.Kind == "ci" {
			host.AutoContainer = true
		}
	}
	return nil
}

// hosting : relation « héberge ».
type hosting struct{ host, guest string }

// attachGuests rattache à son hôte chaque CI hébergé sans cadre. Une boucle
// « héberge » est coupée, et les cadres s'imbriquent sur maxNestedHosts niveaux
// au plus ; au-delà, le CI reste dehors, relié par son trait.
func attachGuests(byID map[string]*Node, pairs []hosting) {
	children := map[string][]string{}
	for id, n := range byID {
		if n.Parent != "" {
			children[n.Parent] = append(children[n.Parent], id)
		}
	}
	var height func(id string, limit int) int // cadres imbriqués sous ce CI
	height = func(id string, limit int) int {
		h := 0
		if limit > 0 {
			for _, c := range children[id] {
				h = max(h, 1+height(c, limit-1))
			}
		}
		return h
	}
	for _, p := range pairs {
		host, guest := byID[p.host], byID[p.guest]
		if host == nil || guest == nil || guest.Parent != "" || ancestor(byID, p.guest, p.host) {
			continue
		}
		depth := 1
		for cur := byID[host.Parent]; cur != nil && depth <= maxNestedHosts; cur = byID[cur.Parent] {
			depth++
		}
		if depth+height(p.guest, maxNestedHosts) > maxNestedHosts {
			continue
		}
		guest.Parent = p.host
		children[p.host] = append(children[p.host], p.guest)
	}
}

func (n *Node) isContainer() bool { return n != nil && n.Container }

func (f *feature) listContainers(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT t.ci_id::text, c.name, t.created_by, t.created_at,
		(SELECT count(*) FROM ci_relations x WHERE x.type='hosts' AND x.source_id=t.ci_id)
		FROM topo_containers t JOIN cis c ON c.id=t.ci_id WHERE t.enabled ORDER BY c.name`)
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
	// Un refus se garde : sans ligne, l'hôte serait encadré d'office.
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO topo_containers(ci_id, created_by, enabled) VALUES ($1,$2,$3)
		ON CONFLICT (ci_id) DO UPDATE SET enabled=EXCLUDED.enabled`, ci, core.ActorFrom(ctx).Username, in.Enabled); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.container", name, "", map[string]any{"ci": ci, "enabled": in.Enabled})
	core.OK(w, map[string]any{"ok": true})
}

// drawnRelations : relations CMDB tracées dans chaque vue, entre CI présents.
// L'emplacement est un texte (Node.Location), jamais un trait. Les relations
// administratives (« couvert par », « fourni par ») n'y figurent pas.
var drawnRelations = map[string][]string{
	"physical": {"hosts", "connected_to", "depends_on", "installed_on"},
	"logical":  {"hosts", "connected_to"},
	"services": {"hosts", "depends_on", "connected_to", "installed_on"},
}

// physicalRelations : relations qui amènent un CI dans la vue Physique.
var physicalRelations = []string{"hosts", "connected_to", "located_in"}

// relatedCIs : CI en service reliés entre eux par une relation de ces types.
// « situé dans » amène le CI situé, pas la baie ni le local.
func (f *feature) relatedCIs(ctx context.Context, types []string) ([]string, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT CASE WHEN r.type='located_in' AND ka.family='emplacement' THEN '' ELSE r.source_id::text END,
		CASE WHEN r.type='located_in' AND kb.family='emplacement' THEN '' ELSE r.target_id::text END FROM ci_relations r
		JOIN cis a ON a.id=r.source_id JOIN cis b ON b.id=r.target_id
		JOIN cmdb_classes ka ON ka.id=a.class_id JOIN cmdb_classes kb ON kb.id=b.class_id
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
		for _, id := range []string{a, b} {
			if id != "" {
				ids = append(ids, id)
			}
		}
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
// présents (types de drawnRelations). Un CI ajouté à la main ou sorti de son
// CI-groupe reste ainsi relié. « branché sur » s'efface devant un lien réseau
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
	rows, err := f.d.DB.Query(ctx, `SELECT id::text, source_id::text, target_id::text, type, source_port, target_port, note, verify_dir FROM ci_relations
		WHERE source_id::text = ANY($1) AND target_id::text = ANY($1) AND type = ANY($2) ORDER BY id`, ids, drawnRelations[kind])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e Edge
		if err := rows.Scan(&e.ID, &e.Source, &e.Target, &e.Kind, &e.SourcePort, &e.TargetPort, &e.Note, &e.Verify); err != nil {
			return nil, err
		}
		if have[e.ID] || (e.Kind == "connected_to" && linked[pairKey(e.Source, e.Target)]) {
			continue
		}
		if e.Kind == "connected_to" {
			e.Upstream = "target" // source branchée sur cible
		}
		e.Label = cmdb.RelationTypes[e.Kind][0]
		have[e.ID] = true
		edges = append(edges, e)
	}
	return edges, rows.Err()
}
