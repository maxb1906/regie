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
}

func insertRelation(ctx context.Context, q querier, in RelationInput) (string, error) {
	if _, ok := RelationTypes[in.Type]; !ok {
		return "", core.ErrBadRequest("Type de relation inconnu : " + in.Type)
	}
	if in.SourceID == "" || in.TargetID == "" || in.SourceID == in.TargetID {
		return "", core.ErrBadRequest("Une relation relie deux CI différents")
	}
	var id string
	err := q.QueryRow(ctx, `INSERT INTO ci_relations(type, source_id, target_id, source_port, target_port, note, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id::text`,
		in.Type, in.SourceID, in.TargetID, strings.TrimSpace(in.SourcePort), strings.TrimSpace(in.TargetPort), strings.TrimSpace(in.Note),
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
		SELECT r.id::text, r.type, 'out', o.id::text, o.number, o.name, o.class_id, `+KindSQL("k", "o")+`, o.status, r.source_port, r.target_port, r.note, r.created_by
		  FROM ci_relations r JOIN cis o ON o.id=r.target_id JOIN cmdb_classes k ON k.id=o.class_id WHERE r.source_id=$1
		UNION ALL
		SELECT r.id::text, r.type, 'in', o.id::text, o.number, o.name, o.class_id, `+KindSQL("k", "o")+`, o.status, r.target_port, r.source_port, r.note, r.created_by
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
			&rel.Other.Status, &rel.LocalPort, &rel.RemotePort, &rel.Note, &rel.CreatedBy); err != nil {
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
