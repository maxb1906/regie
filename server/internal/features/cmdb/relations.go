package cmdb

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

type pgconnTag = pgconn.CommandTag

type querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// RelationInput : création d'une relation.
type RelationInput struct {
	Type       string `json:"type"`
	SourceID   string `json:"source_id"`
	TargetID   string `json:"target_id"`
	SourcePort string `json:"source_port"`
	TargetPort string `json:"target_port"`
	Note       string `json:"note"`
}

// Relation : relation vue depuis un CI.
type Relation struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Label     string `json:"label"`     // libellé dans le sens de lecture
	Direction string `json:"direction"` // out | in
	Other     struct {
		ID     string `json:"id"`
		Ref    string `json:"ref"`
		Name   string `json:"name"`
		Class  string `json:"class_id"`
		Label  string `json:"class_label"`
		Status string `json:"status"`
	} `json:"other"`
	LocalPort  string `json:"local_port"`
	RemotePort string `json:"remote_port"`
	Note       string `json:"note"`
	CreatedBy  string `json:"created_by"`
	Verify     bool   `json:"verify"` // sens à confirmer (« branché sur »)
}

func insertRelation(ctx context.Context, q querier, in RelationInput) (string, error) {
	if _, ok := RelationTypes[in.Type]; !ok {
		return "", core.ErrBadRequest("Type de relation inconnu : " + in.Type)
	}
	if in.SourceID == "" || in.TargetID == "" || in.SourceID == in.TargetID {
		return "", core.ErrBadRequest("Une relation relie deux CI différents")
	}
	in.SourcePort, in.TargetPort = strings.TrimSpace(in.SourcePort), strings.TrimSpace(in.TargetPort)
	if in.Type == "connected_to" {
		list, err := lockConnections(ctx, q, in.SourceID, in.TargetID)
		if err != nil {
			return "", err
		}
		for _, c := range list {
			if c.source == in.TargetID && reverseDuplicate([2]string{in.SourcePort, in.TargetPort}, c.ports) {
				return "", errReversed
			}
		}
	}
	var id string
	err := q.QueryRow(ctx, `INSERT INTO ci_relations(type, source_id, target_id, source_port, target_port, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id::text`,
		in.Type, in.SourceID, in.TargetID, in.SourcePort, in.TargetPort, strings.TrimSpace(in.Note),
		core.ActorFrom(ctx).Username).Scan(&id)
	if core.IsNoRows(err) {
		return "", core.ErrConflict("Cette relation existe déjà")
	}
	if err != nil {
		return "", err
	}
	label := RelationTypes[in.Type][0]
	for _, side := range [][2]string{{in.SourceID, in.TargetID}, {in.TargetID, in.SourceID}} {
		if _, err := q.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, new_value) VALUES ($1,$2,'relation',$3,
			(SELECT 'CI-'||lpad(number::text,6,'0')||' '||name FROM cis WHERE id=$4))`, side[0], core.ActorFrom(ctx).Username, label, side[1]); err != nil {
			return "", err
		}
		label = RelationTypes[in.Type][1]
	}
	return id, nil
}

func (f *feature) relations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out, err := f.svc.Relations(ctx, c.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// Relations : relations d'un CI dans les deux sens.
func (s *Service) Relations(ctx context.Context, ciID string) ([]Relation, error) {
	rows, err := s.d.DB.Query(ctx, `
		SELECT r.id::text, r.type, 'out', o.id::text, o.number, o.name, o.class_id, `+KindSQL("k", "o")+`, o.status, r.source_port, r.target_port, r.note, r.created_by, r.verify_dir
		  FROM ci_relations r JOIN cis o ON o.id=r.target_id JOIN cmdb_classes k ON k.id=o.class_id WHERE r.source_id=$1
		UNION ALL
		SELECT r.id::text, r.type, 'in', o.id::text, o.number, o.name, o.class_id, `+KindSQL("k", "o")+`, o.status, r.target_port, r.source_port, r.note, r.created_by, r.verify_dir
		  FROM ci_relations r JOIN cis o ON o.id=r.source_id JOIN cmdb_classes k ON k.id=o.class_id WHERE r.target_id=$1`, ciID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Relation{}
	for rows.Next() {
		var rel Relation
		var n int64
		if err := rows.Scan(&rel.ID, &rel.Type, &rel.Direction, &rel.Other.ID, &n, &rel.Other.Name, &rel.Other.Class, &rel.Other.Label,
			&rel.Other.Status, &rel.LocalPort, &rel.RemotePort, &rel.Note, &rel.CreatedBy, &rel.Verify); err != nil {
			return nil, err
		}
		rel.Other.Ref = Ref(n)
		labels := RelationTypes[rel.Type]
		if rel.Direction == "out" {
			rel.Label = labels[0]
		} else {
			rel.Label = labels[1]
		}
		out = append(out, rel)
	}
	slices.SortFunc(out, func(a, b Relation) int { return strings.Compare(a.Label+a.Other.Name, b.Label+b.Other.Name) })
	return out, rows.Err()
}

func (f *feature) createRelation(w http.ResponseWriter, r *http.Request) {
	var in RelationInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	p := rbac.From(ctx)
	for _, id := range []string{in.SourceID, in.TargetID} {
		if _, err := LoadCI(ctx, f.d, p, id); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	var id string
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var err error
		id, err = insertRelation(ctx, tx, in)
		return err
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.relation_create", in.Type, "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteRelation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var typ, src, dst string
	if err := f.d.DB.QueryRow(ctx, `SELECT type, source_id::text, target_id::text FROM ci_relations WHERE id::text=$1`, chi.URLParam(r, "id")).Scan(&typ, &src, &dst); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(ctx)
	for _, id := range []string{src, dst} {
		if _, err := LoadCI(ctx, f.d, p, id); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM ci_relations WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
			return err
		}
		for _, side := range [][2]string{{src, dst}, {dst, src}} {
			if _, err := tx.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, old_value) VALUES ($1,$2,'relation',$3,
				(SELECT 'CI-'||lpad(number::text,6,'0')||' '||name FROM cis WHERE id=$4))`, side[0], core.ActorFrom(ctx).Username, "relation retirée : "+RelationTypes[typ][0], side[1]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.relation_delete", typ, "", map[string]string{"source": src, "target": dst}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Sens des connexions (1.7) ----------
//
// « connected_to » se lit « source branché sur cible » : la cible est l'amont.
// Le rang réseau des CI est défini par cmdb_net_upstream (migration 3810).

var errReversed = core.ErrConflict("Ces deux CI sont déjà reliés dans l'autre sens")

// connection : une relation « branché sur ».
type connection struct {
	id, source, target string
	ports              [2]string // source, cible
}

// reverseDuplicate : A → B (ports a) et B → A (ports b) décrivent-ils la même
// connexion ? Oui si les ports sont les mêmes une fois échangés, ou si l'une des
// deux n'en a aucun. Des ports différents : deux câbles.
func reverseDuplicate(a, b [2]string) bool {
	none := [2]string{}
	return a == none || b == none || a == [2]string{b[1], b[0]}
}

// reversedPairs : paires (gardée, retirée) de connexions en double inversé, dans
// une liste triée de la plus ancienne à la plus récente. Mêmes règles que la
// migration 3810 : ports identiques d'abord, puis celle qui a des ports l'emporte,
// sinon la plus ancienne.
func reversedPairs(list []connection) [][2]int {
	out := [][2]int{}
	gone := map[int]bool{}
	for _, exact := range []bool{true, false} {
		for i, a := range list {
			for j := i + 1; j < len(list) && !gone[i]; j++ {
				b := list[j]
				if gone[j] || a.source != b.target || a.target != b.source || !reverseDuplicate(a.ports, b.ports) {
					continue
				}
				if exact && a.ports != [2]string{b.ports[1], b.ports[0]} {
					continue
				}
				keep, drop := i, j
				if a.ports == [2]string{} && b.ports != [2]string{} {
					keep, drop = j, i
				}
				gone[drop] = true
				out = append(out, [2]int{keep, drop})
			}
		}
	}
	return out
}

func connections(ctx context.Context, q querier, where string, args ...any) ([]connection, error) {
	rows, err := q.Query(ctx, `SELECT id::text, source_id::text, target_id::text, source_port, target_port FROM ci_relations
		WHERE type='connected_to' AND `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (connection, error) {
		var c connection
		err := row.Scan(&c.id, &c.source, &c.target, &c.ports[0], &c.ports[1])
		return c, err
	})
}

// lockConnections lit les connexions entre deux CI, dans les deux sens, et
// verrouille la paire jusqu'à la fin de la transaction.
func lockConnections(ctx context.Context, q querier, a, b string) ([]connection, error) {
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('connected_to|' || least($1::text, $2::text) || '|' || greatest($1::text, $2::text), 0))`, a, b); err != nil {
		return nil, err
	}
	return connections(ctx, q, `((source_id::text=$1 AND target_id::text=$2) OR (source_id::text=$2 AND target_id::text=$1))`, a, b)
}

// relationHistory écrit une ligne sur chacune des deux fiches ; le libellé suit
// le sens de lecture de chaque CI.
func relationHistory(ctx context.Context, q querier, prefix, src, dst string, removed bool) error {
	labels := RelationTypes["connected_to"]
	for i, side := range [][2]string{{src, dst}, {dst, src}} {
		var n int64
		var name string
		if err := q.QueryRow(ctx, `SELECT number, name FROM cis WHERE id::text=$1`, side[1]).Scan(&n, &name); err != nil {
			return err
		}
		oldV, newV := "", Ref(n)+" "+name
		if removed {
			oldV, newV = newV, oldV
		}
		if err := addHistory(ctx, q, side[0], "relation", prefix+labels[i], oldV, newV, "manuel"); err != nil {
			return err
		}
	}
	return nil
}

// dropReversed retire les connexions en double inversé d'un CI (après une fusion).
func dropReversed(ctx context.Context, q querier, ci string) error {
	list, err := connections(ctx, q, `(source_id::text=$1 OR target_id::text=$1)`, ci)
	if err != nil {
		return err
	}
	for _, p := range reversedPairs(list) {
		keep, drop := list[p[0]], list[p[1]]
		// Deux sens affirmés et contraires : celui qui reste est à vérifier.
		if _, err := q.Exec(ctx, `UPDATE ci_relations k SET note = CASE WHEN k.note='' THEN d.note ELSE k.note END, verify_dir = k.verify_dir OR NOT d.verify_dir
			FROM ci_relations d WHERE k.id::text=$1 AND d.id::text=$2`, keep.id, drop.id); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `DELETE FROM ci_relations WHERE id::text=$1`, drop.id); err != nil {
			return err
		}
		if err := relationHistory(ctx, q, "relation retirée (doublon) : ", drop.source, drop.target, true); err != nil {
			return err
		}
	}
	return nil
}

// relationDirection : lequel des deux CI alimente l'autre, d'après leur type.
func (f *feature) relationDirection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, b := r.URL.Query().Get("a"), r.URL.Query().Get("b")
	for _, id := range []string{a, b} {
		if _, err := LoadCI(ctx, f.d, rbac.From(ctx), id); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	var dir int
	if err := f.d.DB.QueryRow(ctx, `SELECT cmdb_net_upstream($1::text::uuid, $2::text::uuid)`, a, b).Scan(&dir); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]string{"upstream": map[int]string{1: "b", -1: "a"}[dir]})
}

// directRelation inverse ou confirme le sens d'une relation « branché sur ».
func (f *feature) directRelation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Invert *bool `json:"invert"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Invert == nil {
		core.Fail(w, r, core.ErrBadRequest("Indiquez s'il faut inverser le sens"))
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var typ, src, dst string
	if err := f.d.DB.QueryRow(ctx, `SELECT type, source_id::text, target_id::text FROM ci_relations WHERE id::text=$1`, id).Scan(&typ, &src, &dst); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(ctx)
	for _, ci := range []string{src, dst} {
		if _, err := LoadCI(ctx, f.d, p, ci); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if typ != "connected_to" {
		core.Fail(w, r, core.ErrBadRequest("Seule une relation « branché sur » a un sens à régler"))
		return
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		list, err := lockConnections(ctx, tx, src, dst)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(c connection) bool { return c.id == id })
		if i < 0 {
			return pgx.ErrNoRows
		}
		cur := list[i]
		src, dst = cur.source, cur.target
		if !*in.Invert {
			if _, err := tx.Exec(ctx, `UPDATE ci_relations SET verify_dir=false WHERE id::text=$1`, id); err != nil {
				return err
			}
			return relationHistory(ctx, tx, "sens confirmé : ", src, dst, false)
		}
		inverted := [2]string{cur.ports[1], cur.ports[0]}
		for _, c := range list {
			if c.id == id {
				continue
			}
			// Ports de l'autre connexion, lus dans le sens actuel de celle-ci.
			other := c.ports
			if c.source != src {
				other = [2]string{other[1], other[0]}
			}
			if reverseDuplicate(inverted, other) {
				return errReversed
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ci_relations SET source_id=target_id, target_id=source_id, source_port=target_port, target_port=source_port, verify_dir=false
			WHERE id::text=$1`, id); err != nil {
			return err
		}
		src, dst = dst, src
		return relationHistory(ctx, tx, "sens inversé : ", src, dst, false)
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	action := "cmdb.relation_confirm"
	if *in.Invert {
		action = "cmdb.relation_invert"
	}
	if err := f.d.Audit.Record(ctx, action, typ, "", map[string]string{"id": id, "source": src, "target": dst}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Analyse d'impact ----------

// ImpactItem : CI touché indirectement.
type ImpactItem struct {
	ID          string   `json:"id"`
	Ref         string   `json:"ref"`
	Name        string   `json:"name"`
	ClassID     string   `json:"class_id"`
	ClassLabel  string   `json:"class_label"`
	Family      string   `json:"family"`
	Criticality string   `json:"criticality"`
	Depth       int      `json:"depth"`
	Path        []string `json:"path"` // noms des CI depuis le CI touché
	Via         string   `json:"via"`  // libellé de la dernière relation
	MachineID   *string  `json:"machine_id"`
}

// Impact : résultat d'une analyse d'impact.
type Impact struct {
	Direct   []ImpactItem `json:"direct"`
	Impacted []ImpactItem `json:"impacted"`
	Services []ImpactItem `json:"services"` // services métier touchés (directement ou non)
	MaxCrit  string       `json:"max_criticality"`
}

type edge struct{ from, to, label string }

// ImpactEdges : un CI X touché touche Y si Y dépend de X, si X héberge Y,
// si Y est installé sur X ou si Y est situé dans X (baie, local).
func impactEdges(typ, src, dst string) (from, to, label string, ok bool) {
	switch typ {
	case "depends_on":
		return dst, src, "dépend de", true
	case "hosts":
		return src, dst, "est hébergé par", true
	case "installed_on":
		return dst, src, "est installé sur", true
	case "located_in":
		return dst, src, "est situé dans", true
	}
	return "", "", "", false
}

// ComputeImpact parcourt le graphe (fonction pure, testée) jusqu'à maxDepth.
func ComputeImpact(start []string, edges []edge, maxDepth int) map[string]struct {
	Depth int
	Prev  string
	Via   string
} {
	adj := map[string][]edge{}
	for _, e := range edges {
		adj[e.from] = append(adj[e.from], e)
	}
	type st = struct {
		Depth int
		Prev  string
		Via   string
	}
	seen := map[string]st{}
	queue := []string{}
	for _, s := range start {
		if _, ok := seen[s]; !ok {
			seen[s] = st{0, "", ""}
			queue = append(queue, s)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur].Depth >= maxDepth {
			continue
		}
		for _, e := range adj[cur] {
			if _, ok := seen[e.to]; ok {
				continue
			}
			seen[e.to] = st{seen[cur].Depth + 1, cur, e.label}
			queue = append(queue, e.to)
		}
	}
	return seen
}

// Impact calcule les CI et services métier touchés par une intervention sur ciIDs.
func (s *Service) Impact(ctx context.Context, ciIDs []string) (Impact, error) {
	out := Impact{Direct: []ImpactItem{}, Impacted: []ImpactItem{}, Services: []ImpactItem{}}
	if len(ciIDs) == 0 {
		return out, nil
	}
	rows, err := s.d.DB.Query(ctx, `SELECT type, source_id::text, target_id::text FROM ci_relations`)
	if err != nil {
		return out, err
	}
	var edges []edge
	for rows.Next() {
		var typ, src, dst string
		if rows.Scan(&typ, &src, &dst) == nil {
			if from, to, label, ok := impactEdges(typ, src, dst); ok {
				edges = append(edges, edge{from, to, label})
			}
		}
	}
	rows.Close()
	reached := ComputeImpact(ciIDs, edges, 8)
	ids := make([]string, 0, len(reached))
	for id := range reached {
		ids = append(ids, id)
	}
	info := map[string]ImpactItem{}
	rows, err = s.d.DB.Query(ctx, `SELECT c.id::text, c.number, c.name, c.class_id, `+KindSQL("k", "c")+`, k.family, c.criticality, c.machine_id::text
		FROM cis c JOIN cmdb_classes k ON k.id=c.class_id WHERE c.id::text = ANY($1) AND c.status <> 'retired'`, ids)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var it ImpactItem
		var n int64
		if rows.Scan(&it.ID, &n, &it.Name, &it.ClassID, &it.ClassLabel, &it.Family, &it.Criticality, &it.MachineID) == nil {
			it.Ref = Ref(n)
			info[it.ID] = it
		}
	}
	rows.Close()
	critRank := map[string]int{"low": 0, "medium": 1, "high": 2, "critical": 3}
	out.MaxCrit = "low"
	for id, st := range reached {
		it, ok := info[id]
		if !ok {
			continue
		}
		it.Depth = st.Depth
		it.Via = st.Via
		path := []string{}
		for cur := id; cur != ""; cur = reached[cur].Prev {
			path = append([]string{info[cur].Name}, path...)
		}
		it.Path = path
		if critRank[it.Criticality] > critRank[out.MaxCrit] {
			out.MaxCrit = it.Criticality
		}
		if st.Depth == 0 {
			out.Direct = append(out.Direct, it)
		} else {
			out.Impacted = append(out.Impacted, it)
		}
		if it.ClassID == "service" {
			out.Services = append(out.Services, it)
		}
	}
	sortItems := func(l []ImpactItem) {
		slices.SortFunc(l, func(a, b ImpactItem) int {
			if a.Depth != b.Depth {
				return a.Depth - b.Depth
			}
			return strings.Compare(a.Name, b.Name)
		})
	}
	sortItems(out.Direct)
	sortItems(out.Impacted)
	sortItems(out.Services)
	return out, nil
}

func (f *feature) impact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	imp, err := f.svc.Impact(ctx, []string{c.ID})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, imp)
}
