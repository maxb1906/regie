package topology

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
)

var normMAC = cmdb.NormMAC

var viewKinds = []string{"physical", "logical", "services"}

// Node : nœud d'une vue, avec ses indicateurs (supervision, tickets, patchs).
type Node struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Kind        string  `json:"kind"` // ci | subnet | gateway
	ClassID     string  `json:"class_id,omitempty"`
	ClassLabel  string  `json:"class_label,omitempty"`
	Family      string  `json:"family,omitempty"`
	DeviceType  string  `json:"device_type,omitempty"`
	IP          string  `json:"ip,omitempty"`
	Status      string  `json:"status,omitempty"`
	Criticality string  `json:"criticality,omitempty"`
	Parent      string  `json:"parent,omitempty"`
	MachineID   *string `json:"machine_id,omitempty"`
	Online      *bool   `json:"online,omitempty"`
	Alerts      int     `json:"alerts"`
	Incidents   int     `json:"incidents"`
	Patches     int     `json:"patches"`
	Collected   bool    `json:"collected,omitempty"`
	PollError   string  `json:"poll_error,omitempty"`
	Count       int     `json:"count,omitempty"`
	Container   bool    `json:"container,omitempty"` // CI affiché comme un groupe (1.5.1)
	Added       bool    `json:"added,omitempty"`     // placé à la main sur la vue (1.5.1)
	// Cadre automatique : contient au moins un CI présent, et n'est pas refusé (1.7).
	AutoContainer bool   `json:"auto_container"`
	Location      string `json:"location"` // « Baie A · U12 », « Local technique » (1.7)
}

// Edge : arête d'une vue.
type Edge struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	Target     string `json:"target"`
	SourcePort string `json:"source_port,omitempty"`
	TargetPort string `json:"target_port,omitempty"`
	Kind       string `json:"kind"`
	Label      string `json:"label,omitempty"`
	Manual     bool   `json:"manual,omitempty"`
	Hidden     bool   `json:"hidden,omitempty"`
	Conflict   string `json:"conflict,omitempty"`
	Note       string `json:"note,omitempty"`
	LinkID     string `json:"link_id,omitempty"`
	Upstream   string `json:"upstream,omitempty"` // source | target : l'amont d'une connexion réseau (1.7)
	Verify     bool   `json:"verify"`             // sens à confirmer (1.7)
}

// Layout : mise en forme enregistrée d'une vue.
type Layout struct {
	Positions   map[string]map[string]float64 `json:"positions"`
	Groups      json.RawMessage               `json:"groups"`
	Annotations json.RawMessage               `json:"annotations"`
	Hidden      []string                      `json:"hidden"`
	Parents     map[string]string             `json:"parents"` // nœud -> groupe choisi par l'opérateur ("" : hors groupe)
	Added       []string                      `json:"added"`   // CI placés à la main
	UpdatedBy   string                        `json:"updated_by"`
	UpdatedAt   *time.Time                    `json:"updated_at"`
}

func (f *feature) layout(ctx context.Context, kind, site string) Layout {
	l := Layout{Positions: map[string]map[string]float64{}, Groups: json.RawMessage("[]"), Annotations: json.RawMessage("[]"), Hidden: []string{},
		Parents: map[string]string{}, Added: []string{}}
	var pos, hidden, parents, added []byte
	var at time.Time
	err := f.d.DB.QueryRow(ctx, `SELECT positions, groups, annotations, hidden, parents, added, updated_by, updated_at FROM topo_views
		WHERE kind=$1 AND coalesce(site_id::text,'')=$2`, kind, site).Scan(&pos, &l.Groups, &l.Annotations, &hidden, &parents, &added, &l.UpdatedBy, &at)
	if err == nil {
		_ = json.Unmarshal(pos, &l.Positions)
		_ = json.Unmarshal(hidden, &l.Hidden)
		_ = json.Unmarshal(parents, &l.Parents)
		_ = json.Unmarshal(added, &l.Added)
		l.UpdatedAt = &at
	}
	if l.Positions == nil {
		l.Positions = map[string]map[string]float64{}
	}
	if l.Parents == nil {
		l.Parents = map[string]string{}
	}
	l.Hidden = core.NonNil(l.Hidden)
	l.Added = core.NonNil(l.Added)
	return l
}

func (f *feature) saveView(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	if !slices.Contains(viewKinds, kind) {
		core.Fail(w, r, core.ErrBadRequest("Vue inconnue"))
		return
	}
	var in struct {
		Positions   map[string]map[string]float64 `json:"positions"`
		Groups      json.RawMessage               `json:"groups"`
		Annotations json.RawMessage               `json:"annotations"`
		Hidden      []string                      `json:"hidden"`
		Parents     map[string]string             `json:"parents"`
		Added       []string                      `json:"added"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(in.Groups) == 0 {
		in.Groups = json.RawMessage("[]")
	}
	if len(in.Annotations) == 0 {
		in.Annotations = json.RawMessage("[]")
	}
	var g, a []map[string]any
	if json.Unmarshal(in.Groups, &g) != nil || json.Unmarshal(in.Annotations, &a) != nil || len(g) > 200 || len(a) > 500 || len(in.Positions) > 20000 || len(in.Parents) > 20000 || len(in.Added) > 2000 {
		core.Fail(w, r, core.ErrBadRequest("Mise en forme invalide"))
		return
	}
	pos, _ := json.Marshal(core.NonNilMap(in.Positions))
	hid, _ := json.Marshal(core.NonNil(in.Hidden))
	if in.Parents == nil {
		in.Parents = map[string]string{}
	}
	par, _ := json.Marshal(in.Parents)
	add, _ := json.Marshal(core.NonNil(in.Added))
	ctx := r.Context()
	site := r.URL.Query().Get("site")
	var siteArg any
	if site != "" {
		siteArg = site
	}
	tag, err := f.d.DB.Exec(ctx, `UPDATE topo_views SET positions=$3, groups=$4, annotations=$5, hidden=$6, parents=$7, added=$8, updated_by=$9, updated_at=now()
		WHERE kind=$1 AND coalesce(site_id::text,'')=$2`, kind, site, pos, []byte(in.Groups), []byte(in.Annotations), hid, par, add, core.ActorFrom(ctx).Username)
	if err == nil && tag.RowsAffected() == 0 {
		_, err = f.d.DB.Exec(ctx, `INSERT INTO topo_views(kind, name, site_id, positions, groups, annotations, hidden, parents, added, updated_by) VALUES ($1,$1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			kind, siteArg, pos, []byte(in.Groups), []byte(in.Annotations), hid, par, add, core.ActorFrom(ctx).Username)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.view_save", kind, "", map[string]any{"site": site, "groups": len(g), "annotations": len(a)})
	core.OK(w, map[string]any{"ok": true})
}

// incidentTypes : types de tickets qui signalent une panne (créés par la supervision ou le portail).
func (f *feature) incidentTypes() []string { return tc.Of(f.d).Current().IncidentTypes() }

var nodeSQL = `SELECT c.id::text, c.name, c.class_id, ` + cmdb.KindSQL("cl", "c") + `, cl.family, coalesce(c.attrs->>'device_type',''), c.ip, c.status, c.criticality,
	c.machine_id::text, m.online,
	(SELECT count(*) FROM alerts al WHERE al.machine_id=c.machine_id AND al.state='open'),
	(SELECT count(*) FROM ticket_cis tc JOIN tickets t ON t.id=tc.ticket_id WHERE tc.ci_id=c.id AND t.type = ANY($2::text[]) AND t.status_category NOT IN ('resolved','closed')),
	(SELECT count(*) FROM patches_missing pm WHERE pm.machine_id=c.machine_id),
	d.ci_id IS NOT NULL, coalesce(d.last_error,''),
	coalesce((SELECT p.name || CASE WHEN p.class_id='rack' AND c.rack_u IS NOT NULL THEN ' · U' || c.rack_u ELSE '' END
		FROM ci_relations lr JOIN cis p ON p.id=lr.target_id WHERE lr.type='located_in' AND lr.source_id=c.id AND p.status <> 'retired'
		ORDER BY (p.class_id='rack') DESC, lr.created_at, lr.id LIMIT 1), '')
	FROM cis c JOIN cmdb_classes cl ON cl.id=c.class_id LEFT JOIN machines m ON m.id=c.machine_id LEFT JOIN topo_devices d ON d.ci_id=c.id`

// nodes charge les CI demandés (filtrés par site si indiqué).
func (f *feature) nodes(ctx context.Context, ids []string, site string) (map[string]*Node, error) {
	out := map[string]*Node{}
	if len(ids) == 0 {
		return out, nil
	}
	q := nodeSQL + ` WHERE c.id::text = ANY($1)`
	args := []any{ids, f.incidentTypes()}
	if site != "" {
		q += ` AND c.site_id::text=$3`
		args = append(args, site)
	}
	rows, err := f.d.DB.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		n := &Node{Kind: "ci"}
		if err := rows.Scan(&n.ID, &n.Label, &n.ClassID, &n.ClassLabel, &n.Family, &n.DeviceType, &n.IP, &n.Status, &n.Criticality, &n.MachineID, &n.Online,
			&n.Alerts, &n.Incidents, &n.Patches, &n.Collected, &n.PollError, &n.Location); err != nil {
			return nil, err
		}
		if n.MachineID == nil {
			n.Online = nil
		}
		out[n.ID] = n
	}
	return out, rows.Err()
}

func sorted(m map[string]*Node) []*Node {
	out := make([]*Node, 0, len(m))
	for _, n := range m {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b *Node) int { return strings.Compare(a.Label, b.Label) })
	return out
}

func (f *feature) getView(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	kind := chi.URLParam(r, "kind")
	site := r.URL.Query().Get("site")
	var nodes []*Node
	var edges []Edge
	extra := map[string]any{}
	var err error
	switch kind {
	case "physical":
		nodes, edges, err = f.physical(ctx, site)
	case "logical":
		nodes, edges, extra, err = f.logical(ctx, site)
	case "services":
		nodes, err = f.services(ctx, site)
	default:
		core.Fail(w, r, core.ErrNotFound("Vue inconnue"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	lay := f.layout(ctx, kind, site)
	nodes, err = f.withGroups(ctx, kind, nodes, lay.Added, site)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	edges, err = f.withRelations(ctx, kind, nodes, edges)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"kind": kind, "nodes": core.NonNil(nodes), "edges": core.NonNil(edges), "layout": lay}
	for k, v := range extra {
		out[k] = v
	}
	core.OK(w, out)
}

// physical : équipements collectés, CI reliés et liens (masqués compris, signalés),
// plus les CI reliés dans la CMDB par une relation matérielle (1.6.5).
func (f *feature) physical(ctx context.Context, site string) ([]*Node, []Edge, error) {
	links, err := f.links(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	ids := []string{}
	rows, err := f.d.DB.Query(ctx, `SELECT ci_id::text FROM topo_devices`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, l := range links {
		ids = append(ids, l.A, l.B)
	}
	related, err := f.relatedCIs(ctx, physicalRelations)
	if err != nil {
		return nil, nil, err
	}
	ids = append(ids, related...)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	m, err := f.nodes(ctx, ids, site)
	if err != nil {
		return nil, nil, err
	}
	edges := []Edge{}
	for _, l := range links {
		if m[l.A] == nil || m[l.B] == nil {
			continue
		}
		upstream, verify := linkUpstream(l.upSide, l.relation, l.rank)
		edges = append(edges, Edge{ID: l.ID, LinkID: l.ID, Source: l.A, Target: l.B, SourcePort: l.APort, TargetPort: l.BPort, Kind: l.Kind,
			Manual: l.Manual, Hidden: l.Hidden, Conflict: l.Conflict, Note: l.Note, Upstream: upstream, Verify: verify})
	}
	return sorted(m), edges, nil
}

type invNet struct {
	Network []struct {
		IPs      []string `json:"ips"`
		Prefixes []int    `json:"prefixes"`
	} `json:"network"`
	Gateways []string `json:"gateways"`
}

// subnetOf : réseau d'une adresse IPv4 (préfixe connu, sinon /24).
func subnetOf(ip string, prefix int) string {
	p := net.ParseIP(ip).To4()
	if p == nil {
		return ""
	}
	if prefix <= 0 || prefix > 32 {
		prefix = 24
	}
	n := p.Mask(net.CIDRMask(prefix, 32))
	return fmt.Sprintf("%s/%d", n.String(), prefix)
}

// logical : CI regroupés par sous-réseau, passerelles et VLAN connus.
func (f *feature) logical(ctx context.Context, site string) ([]*Node, []Edge, map[string]any, error) {
	type member struct{ subnet string }
	ciSubnet := map[string]string{}
	gateways := map[string]map[string]bool{} // sous-réseau → IP de passerelle
	rows, err := f.d.DB.Query(ctx, `SELECT c.id::text, c.ip, i.data FROM cis c LEFT JOIN inventory i ON i.machine_id=c.machine_id
		WHERE c.status <> 'retired' AND (c.ip <> '' OR i.data IS NOT NULL)`)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var id, ip string
		var data []byte
		if rows.Scan(&id, &ip, &data) != nil {
			continue
		}
		sub := ""
		var inv invNet
		if data != nil && json.Unmarshal(data, &inv) == nil {
			for _, n := range inv.Network {
				for i, a := range n.IPs {
					pfx := 0
					if i < len(n.Prefixes) {
						pfx = n.Prefixes[i]
					}
					if s := subnetOf(a, pfx); s != "" && (ip == "" || a == ip || sub == "") {
						sub = s
					}
				}
			}
			for _, g := range inv.Gateways {
				if sub != "" && net.ParseIP(g).To4() != nil {
					if gateways[sub] == nil {
						gateways[sub] = map[string]bool{}
					}
					gateways[sub][g] = true
				}
			}
		}
		if sub == "" {
			sub = subnetOf(ip, 0)
		}
		if sub != "" {
			ciSubnet[id] = sub
		}
	}
	rows.Close()
	ids := make([]string, 0, len(ciSubnet))
	for id := range ciSubnet {
		ids = append(ids, id)
	}
	m, err := f.nodes(ctx, ids, site)
	if err != nil {
		return nil, nil, nil, err
	}
	byIP := map[string]string{}
	for _, n := range m {
		if n.IP != "" {
			byIP[n.IP] = n.ID
		}
	}
	subs := map[string]*Node{}
	for id, n := range m {
		s := ciSubnet[id]
		sid := "subnet:" + s
		if subs[sid] == nil {
			subs[sid] = &Node{ID: sid, Label: s, Kind: "subnet"}
		}
		subs[sid].Count++
		n.Parent = sid
	}
	edges := []Edge{}
	gwNodes := map[string]*Node{}
	for s, gws := range gateways {
		sid := "subnet:" + s
		if subs[sid] == nil {
			continue
		}
		for g := range gws {
			target := byIP[g]
			if target == "" {
				target = "gateway:" + g
				if gwNodes[target] == nil {
					gwNodes[target] = &Node{ID: target, Label: "Passerelle " + g, Kind: "gateway", IP: g}
				}
			}
			edges = append(edges, Edge{ID: sid + "→" + target, Source: sid, Target: target, Kind: "gateway", Label: "passerelle", Upstream: "target"})
		}
	}
	all := sorted(subs)
	all = append(all, sorted(gwNodes)...)
	all = append(all, sorted(m)...)
	vlans := []map[string]any{}
	vr, err := f.d.DB.Query(ctx, `SELECT v.vlan_id, max(v.name), array_agg(c.name ORDER BY c.name) FROM topo_vlans v JOIN cis c ON c.id=v.ci_id GROUP BY v.vlan_id ORDER BY v.vlan_id`)
	if err == nil {
		for vr.Next() {
			var id int
			var name string
			var sw []string
			if vr.Scan(&id, &name, &sw) == nil {
				vlans = append(vlans, map[string]any{"vlan_id": id, "name": name, "switches": sw})
			}
		}
		vr.Close()
	}
	return all, edges, map[string]any{"vlans": vlans}, nil
}

// services : services métier et applications, et ce dont ils dépendent, plus les
// CI qui dépendent l'un de l'autre sans qu'un service y mène (1.6.5). Suit les
// relations tracées dans cette vue ; withRelations ajoute les traits.
func (f *feature) services(ctx context.Context, site string) ([]*Node, error) {
	type rel struct{ src, dst string }
	var rels []rel
	rows, err := f.d.DB.Query(ctx, `SELECT source_id::text, target_id::text FROM ci_relations WHERE type = ANY($1)`, drawnRelations["services"])
	if err != nil {
		return nil, err
	}
	adj := map[string][]int{}
	for rows.Next() {
		var x rel
		if rows.Scan(&x.src, &x.dst) == nil {
			adj[x.src] = append(adj[x.src], len(rels))
			adj[x.dst] = append(adj[x.dst], len(rels))
			rels = append(rels, x)
		}
	}
	rows.Close()
	start := []string{}
	rows, err = f.d.DB.Query(ctx, `SELECT id::text FROM cis WHERE class_id IN ('service','application') AND status <> 'retired'`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			start = append(start, id)
		}
	}
	rows.Close()
	related, err := f.relatedCIs(ctx, []string{"depends_on", "installed_on"})
	if err != nil {
		return nil, err
	}
	seen := map[string]int{}
	queue := []string{}
	for _, s := range start {
		seen[s] = 0
		queue = append(queue, s)
	}
	for len(queue) > 0 && len(seen) < 600 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] >= 4 {
			continue
		}
		for _, i := range adj[cur] {
			x := rels[i]
			other := x.dst
			if other == cur {
				other = x.src
			}
			if _, ok := seen[other]; !ok {
				seen[other] = seen[cur] + 1
				queue = append(queue, other)
			}
		}
	}
	for _, id := range related {
		if _, ok := seen[id]; !ok {
			seen[id] = 0
		}
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	m, err := f.nodes(ctx, ids, site)
	if err != nil {
		return nil, err
	}
	return sorted(m), nil
}

// racks : baies et leur contenu (relation « situé dans » + position en U).
func (f *feature) racks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	site := r.URL.Query().Get("site")
	q := `SELECT c.id::text, c.name, coalesce(nullif(c.attrs->>'units','')::int, 42), c.site_id::text, s.name FROM cis c LEFT JOIN sites s ON s.id=c.site_id
		WHERE c.class_id='rack' AND c.status <> 'retired'`
	args := []any{}
	if site != "" {
		q += ` AND c.site_id::text=$1`
		args = append(args, site)
	}
	rows, err := f.d.DB.Query(ctx, q+` ORDER BY c.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	type rack struct {
		ID       string           `json:"id"`
		Name     string           `json:"name"`
		Units    int              `json:"units"`
		SiteID   *string          `json:"site_id"`
		Site     *string          `json:"site"`
		Items    []map[string]any `json:"items"`
		Unplaced []map[string]any `json:"unplaced"`
	}
	out := []*rack{}
	byID := map[string]*rack{}
	for rows.Next() {
		k := &rack{Items: []map[string]any{}, Unplaced: []map[string]any{}}
		if rows.Scan(&k.ID, &k.Name, &k.Units, &k.SiteID, &k.Site) == nil {
			out = append(out, k)
			byID[k.ID] = k
		}
	}
	rows.Close()
	ids := []string{}
	pos := map[string][3]any{}
	rows, err = f.d.DB.Query(ctx, `SELECT rel.target_id::text, c.id::text, c.rack_u, c.rack_height FROM ci_relations rel JOIN cis c ON c.id=rel.source_id
		WHERE rel.type='located_in' AND c.status <> 'retired'`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var rk, id string
		var u, h *int
		if rows.Scan(&rk, &id, &u, &h) == nil && byID[rk] != nil {
			ids = append(ids, id)
			pos[id] = [3]any{rk, u, h}
		}
	}
	rows.Close()
	nodes, err := f.nodes(ctx, ids, "")
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, n := range sorted(nodes) {
		p := pos[n.ID]
		k := byID[p[0].(string)]
		u, _ := p[1].(*int)
		h, _ := p[2].(*int)
		item := map[string]any{"node": n, "u": u, "height": 1}
		if h != nil && *h > 0 {
			item["height"] = *h
		}
		if u == nil {
			k.Unplaced = append(k.Unplaced, item)
		} else {
			k.Items = append(k.Items, item)
		}
	}
	core.OK(w, out)
}
