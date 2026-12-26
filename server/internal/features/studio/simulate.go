package studio

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// « Et si ça tombe ? » (1.7, lot 2) : ce qui s'arrête quand on coupe des
// appareils, des câbles ou le secteur. Rien n'est écrit : la route lit la scène
// du parc entier et les relations de la CMDB, puis appelle le cœur pur simulate.

// maxSimTargets : nombre maximal d'appareils, puis de câbles, dans une demande.
const maxSimTargets = 500

// mainsCause : la cause affichée quand le secteur est coupé (« à cause de … »).
const mainsCause = "la coupure du secteur"

// warnNames : nombre de noms cités dans un avertissement.
const warnNames = 5

func init() {
	routes = append(routes, func(r chi.Router, d *deps.Deps) {
		r.With(rbac.Require("cmdb.read")).Post("/api/topology/studio/simulate", func(w http.ResponseWriter, r *http.Request) {
			res, err := runSimulation(r, d)
			if err != nil {
				core.Fail(w, r, err)
				return
			}
			core.OK(w, res)
		})
	})
}

// Relation : une relation de la CMDB (type, source, cible), telle que stockée
// dans ci_relations.
type Relation struct{ Type, Source, Target string }

// ciInfo : un CI hors de la scène (VM, LXC, application, service…) que la
// propagation peut atteindre. Le cœur pur n'en connaît pas d'autres.
type ciInfo struct{ ID, Label, ClassID, ClassLabel, Criticality string }

// simRelationTypes : relations suivies par la propagation.
var simRelationTypes = []string{"depends_on", "hosts", "installed_on", "located_in"}

// serviceClasses : classes rendues dans « services » plutôt que dans « lost ».
var serviceClasses = []string{"service", "application"}

// dependencyEdge : même règle que l'analyse d'impact de la CMDB (impactEdges,
// dans features/cmdb/relations.go). Un CI X qui tombe fait tomber Y si Y dépend
// de X, si X héberge Y, si Y est installé sur X ou si Y est situé dans X.
func dependencyEdge(r Relation) (from, to string, ok bool) {
	switch r.Type {
	case "depends_on":
		return r.Target, r.Source, true
	case "hosts":
		return r.Source, r.Target, true
	case "installed_on":
		return r.Target, r.Source, true
	case "located_in":
		return r.Target, r.Source, true
	}
	return "", "", false
}

func emptySimulation() SimulationResult {
	return SimulationResult{Lost: []SimulationLoss{}, Services: []SimulationLoss{}, UPS: []SimulationUPS{}, Warnings: []string{}}
}

func simInputEmpty(in SimulationInput) bool {
	return !in.Mains && len(in.Devices) == 0 && len(in.Cables) == 0
}

// runSimulation lit la demande, puis la scène et les relations, sans rien écrire.
func runSimulation(r *http.Request, d *deps.Deps) (SimulationResult, error) {
	var in SimulationInput
	if err := core.Decode(r, &in); err != nil {
		return SimulationResult{}, err
	}
	if len(in.Devices) > maxSimTargets || len(in.Cables) > maxSimTargets {
		return SimulationResult{}, core.ErrBadRequest(fmt.Sprintf("Trop d'éléments à couper : %d appareils et %d câbles au plus", maxSimTargets, maxSimTargets))
	}
	if simInputEmpty(in) {
		return emptySimulation(), nil
	}
	ctx := r.Context()
	// Une panne traverse les sites : toujours le parc entier.
	s, err := loadScene(ctx, d, "")
	if err != nil {
		return SimulationResult{}, err
	}
	if err := checkSimInput(s, in); err != nil {
		return SimulationResult{}, err
	}
	rels, infos, err := loadSimGraph(ctx, d)
	if err != nil {
		return SimulationResult{}, err
	}
	return simulate(s, rels, infos, in), nil
}

// checkSimInput : chaque appareil et chaque câble demandé existe dans la scène (404 sinon).
func checkSimInput(s Scene, in SimulationInput) error {
	devices := map[string]bool{}
	for _, d := range s.Devices {
		devices[d.ID] = true
	}
	cables := map[string]bool{}
	for _, c := range s.Cables {
		cables[c.ID] = true
	}
	for _, id := range in.Devices {
		if !devices[id] {
			return core.ErrNotFound("Appareil introuvable dans le studio : " + id)
		}
	}
	for _, id := range in.Cables {
		if !cables[id] {
			return core.ErrNotFound("Câble introuvable dans le studio : " + id)
		}
	}
	return nil
}

// loadSimGraph lit les relations suivies et les CI non retirés qu'elles relient.
func loadSimGraph(ctx context.Context, d *deps.Deps) ([]Relation, []ciInfo, error) {
	rows, err := d.DB.Query(ctx, `SELECT type, source_id::text, target_id::text FROM ci_relations WHERE type = ANY($1) ORDER BY created_at, id`, simRelationTypes)
	if err != nil {
		return nil, nil, err
	}
	rels := []Relation{}
	for rows.Next() {
		var rel Relation
		if err := rows.Scan(&rel.Type, &rel.Source, &rel.Target); err != nil {
			rows.Close()
			return nil, nil, err
		}
		rels = append(rels, rel)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = d.DB.Query(ctx, `SELECT c.id::text, c.name, c.class_id, `+cmdb.KindSQL("k", "c")+`, c.criticality
		FROM cis c JOIN cmdb_classes k ON k.id=c.class_id
		WHERE c.status <> 'retired' AND c.id IN (
			SELECT source_id FROM ci_relations WHERE type = ANY($1)
			UNION SELECT target_id FROM ci_relations WHERE type = ANY($1))`, simRelationTypes)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	infos := []ciInfo{}
	for rows.Next() {
		var c ciInfo
		if err := rows.Scan(&c.ID, &c.Label, &c.ClassID, &c.ClassLabel, &c.Criticality); err != nil {
			return nil, nil, err
		}
		infos = append(infos, c)
	}
	return rels, infos, rows.Err()
}

// ---------- Cœur pur ----------

// simScene : la scène indexée pour la simulation.
type simScene struct {
	devices  []*Device          // ordre de la scène
	byID     map[string]*Device // appareils de la scène
	infos    map[string]ciInfo  // CI hors scène atteignables par les relations
	powerIn  map[string][]Cable // appareil → câbles qui l'alimentent
	powerOut map[string][]Cable // source → câbles qu'elle alimente
	net      map[string][]Cable // appareil → câbles réseau visibles
	exits    []string           // sorties du réseau, triées
}

func newSimScene(s Scene, infos []ciInfo) *simScene {
	g := &simScene{byID: map[string]*Device{}, infos: map[string]ciInfo{},
		powerIn: map[string][]Cable{}, powerOut: map[string][]Cable{}, net: map[string][]Cable{}}
	for i := range s.Devices {
		d := &s.Devices[i]
		g.devices = append(g.devices, d)
		g.byID[d.ID] = d
	}
	for _, c := range infos {
		if g.byID[c.ID] == nil {
			g.infos[c.ID] = c
		}
	}
	for _, c := range s.Cables {
		if g.byID[c.A.CI] == nil || g.byID[c.B.CI] == nil {
			continue
		}
		switch c.Layer {
		case LayerPower:
			g.powerOut[c.A.CI] = append(g.powerOut[c.A.CI], c)
			g.powerIn[c.B.CI] = append(g.powerIn[c.B.CI], c)
		case LayerNetwork:
			if c.Hidden || c.A.CI == c.B.CI {
				continue
			}
			g.net[c.A.CI] = append(g.net[c.A.CI], c)
			g.net[c.B.CI] = append(g.net[c.B.CI], c)
		}
	}
	g.exits = networkExits(g.devices)
	return g
}

// networkExits : box opérateur, modems, accès 4G/5G et liens WAN ; à défaut, routeurs et pare-feu.
func networkExits(devices []*Device) []string {
	var wan, routers []string
	for _, d := range devices {
		if d.ClassID != "network" {
			continue
		}
		switch {
		case slices.Contains([]string{"box opérateur", "lien WAN", "modem/ONT", "point d'accès 4G/5G"}, d.DeviceType):
			wan = append(wan, d.ID)
		case d.DeviceType == "routeur" || d.DeviceType == "pare-feu" || d.Face.Form == FormRouter || d.Face.Form == FormFirewall:
			routers = append(routers, d.ID)
		}
	}
	if len(wan) == 0 {
		wan = routers
	}
	slices.Sort(wan)
	return wan
}

func isUPS(d *Device) bool {
	return d.Face.Form == FormUPS || (d.BatteryWh != nil && *d.BatteryWh > 0)
}

// passive : forme qui ne consomme rien de notable, ou qui ne fait que transmettre.
// Sa consommation n'est jamais comptée, même saisie.
func passive(d *Device) bool {
	return d.Face.Form == FormUPS || d.Face.Form == FormPDU || d.Face.Form == FormPatch
}

func needsPower(d *Device) bool {
	for _, p := range d.Face.Ports {
		if p.Media == MediaPowerIn {
			return true
		}
	}
	return false
}

func (g *simScene) label(id string) string {
	if d := g.byID[id]; d != nil {
		return d.Label
	}
	if c, ok := g.infos[id]; ok {
		return c.Label
	}
	return id
}

// cableText : « SW-01 · 2 → NAS-01 · LAN 1 », comme la console.
func (g *simScene) cableText(c Cable) string {
	end := func(e CableEnd) string {
		d := g.byID[e.CI]
		if d == nil {
			return e.CI
		}
		port := e.Port
		if p := d.Face.port(e.Port); p != nil && p.Label != "" {
			port = p.Label
		}
		if port == "" {
			return d.Label
		}
		return d.Label + " · " + port
	}
	return end(c.A) + " → " + end(c.B)
}

// livePower : le câble est intact et sa source alimentée.
func livePower(c Cable, on map[string]bool, cutCables map[string]bool) bool {
	return !cutCables[c.ID] && on[c.A.CI]
}

// power rend les appareils alimentés (plus petit point fixe, donc une boucle
// sans source extérieure reste éteinte). Règles :
//   - un appareil coupé est éteint ; un onduleur coupé ne protège rien ;
//   - un onduleur non coupé tient toujours : sur le réseau électrique ou sur batterie ;
//   - un appareil à sources déclarées tient si une seule d'entre elles est active ;
//   - sans source déclarée : la tête d'une chaîne (elle alimente d'autres
//     appareils) est branchée au mur et tombe avec le secteur ; un appareil hors
//     de toute chaîne n'est jamais privé de courant.
func (g *simScene) power(cutDevices, cutCables map[string]bool, mains bool) map[string]bool {
	on := map[string]bool{}
	queue := []string{}
	for _, d := range g.devices {
		if cutDevices[d.ID] {
			continue
		}
		ins := g.powerIn[d.ID]
		if isUPS(d) || (len(ins) == 0 && !(mains && len(g.powerOut[d.ID]) > 0)) {
			on[d.ID] = true
			queue = append(queue, d.ID)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range g.powerOut[cur] {
			t := c.B.CI
			if on[t] || cutDevices[t] || cutCables[c.ID] {
				continue
			}
			on[t] = true
			queue = append(queue, t)
		}
	}
	return on
}

// powerCause : ce qui prive d'alimentation un appareil éteint et non coupé.
func (g *simScene) powerCause(id string, on, cutCables map[string]bool) string {
	ins := g.powerIn[id]
	if len(ins) == 0 {
		return mainsCause
	}
	for _, c := range ins {
		if !on[c.A.CI] {
			return g.label(c.A.CI)
		}
	}
	for _, c := range ins {
		if cutCables[c.ID] {
			return g.cableText(c)
		}
	}
	return ""
}

// netHop : comment le parcours en largeur a atteint un appareil.
type netHop struct {
	prev  string
	cable Cable
}

// reach : appareils qui atteignent une sortie, par des câbles intacts et des
// appareils alimentés. hops donne le chemin vers la sortie.
func (g *simScene) reach(on, cutCables map[string]bool) map[string]netHop {
	hops := map[string]netHop{}
	queue := []string{}
	for _, e := range g.exits {
		if on[e] {
			hops[e] = netHop{}
			queue = append(queue, e)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range g.net[cur] {
			if cutCables[c.ID] {
				continue
			}
			next := c.B.CI
			if next == cur {
				next = c.A.CI
			}
			if _, seen := hops[next]; seen || !on[next] {
				continue
			}
			hops[next] = netHop{prev: cur, cable: c}
			queue = append(queue, next)
		}
	}
	return hops
}

// netCause : sur le chemin d'avant la coupure, le premier élément tombé en
// partant de l'appareil.
func (g *simScene) netCause(id string, before map[string]netHop, on, cutCables map[string]bool) string {
	cur := id
	for range len(before) + 1 {
		h, ok := before[cur]
		if !ok || h.prev == "" {
			if !on[cur] {
				return g.label(cur)
			}
			return ""
		}
		if cutCables[h.cable.ID] {
			return g.cableText(h.cable)
		}
		if !on[h.prev] {
			return g.label(h.prev)
		}
		cur = h.prev
	}
	return ""
}

// upsLoad : charge des onduleurs, d'aval en amont. Chaque appareil alimenté
// répartit sa consommation (et ce qu'il reçoit, pour une multiprise) entre ses
// sources encore actives : un appareil n'est compté qu'une fois, même branché
// deux fois. Rend la charge et les appareils de consommation inconnue, par
// appareil. Les appareils d'une boucle ne sont pas comptés.
func (g *simScene) upsLoad(on, cutCables map[string]bool) (map[string]float64, map[string]map[string]bool) {
	feeds := func(id string) []Cable { // câbles actifs qui alimentent id
		var out []Cable
		for _, c := range g.powerIn[id] {
			if livePower(c, on, cutCables) {
				out = append(out, c)
			}
		}
		return out
	}
	pending := map[string]int{}
	for _, d := range g.devices {
		if !on[d.ID] {
			continue
		}
		for _, c := range feeds(d.ID) {
			pending[c.A.CI]++
		}
	}
	received := map[string]float64{}
	unknown := map[string]map[string]bool{}
	queue := []string{}
	for _, d := range g.devices {
		if on[d.ID] && pending[d.ID] == 0 {
			queue = append(queue, d.ID)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		d := g.byID[cur]
		demand := received[cur]
		miss := unknown[cur]
		switch {
		case passive(d):
		case d.PowerW != nil:
			demand += float64(max(*d.PowerW, 0))
		case len(g.powerOut[cur]) == 0:
			// Un appareil qui en alimente d'autres sans consommation saisie est
			// une multiprise dont la forme n'est pas choisie : rien ne manque.
			miss = union(miss, map[string]bool{cur: true})
		}
		sources := feeds(cur)
		for _, c := range sources {
			s := c.A.CI
			received[s] += demand / float64(len(sources))
			unknown[s] = union(unknown[s], miss)
			if pending[s]--; pending[s] == 0 {
				queue = append(queue, s)
			}
		}
	}
	return received, unknown
}

func union(a, b map[string]bool) map[string]bool {
	if len(b) == 0 {
		return a
	}
	out := make(map[string]bool, len(a)+len(b))
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}

// powerLoops : appareils pris dans une boucle d'alimentation déclarée.
func (g *simScene) powerLoops() []string {
	var out []string
	for _, d := range g.devices {
		seen := map[string]bool{}
		queue := []string{d.ID}
		found := false
		for len(queue) > 0 && !found {
			cur := queue[0]
			queue = queue[1:]
			for _, c := range g.powerOut[cur] {
				if c.B.CI == d.ID {
					found = true
					break
				}
				if !seen[c.B.CI] {
					seen[c.B.CI] = true
					queue = append(queue, c.B.CI)
				}
			}
		}
		if found {
			out = append(out, d.ID)
		}
	}
	return out
}

var critRank = map[string]int{"critical": 0, "high": 1, "medium": 2, "low": 3}

func rankOf(criticality string) int {
	if r, ok := critRank[criticality]; ok {
		return r
	}
	return len(critRank)
}

// byCriticality : les plus critiques d'abord, puis par nom.
func byCriticality(a, b SimulationLoss) int {
	return cmp.Or(cmp.Compare(rankOf(a.Criticality), rankOf(b.Criticality)),
		strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.ID, b.ID))
}

// names : « A, B, C et 2 autres », les plus critiques d'abord.
func (g *simScene) names(ids []string) string {
	l := make([]SimulationLoss, 0, len(ids))
	for _, id := range ids {
		l = append(l, g.loss(id, "", ""))
	}
	slices.SortFunc(l, byCriticality)
	parts := []string{}
	for i, x := range l {
		if i == warnNames {
			parts = append(parts, fmt.Sprintf("et %d autres", len(l)-warnNames))
			break
		}
		parts = append(parts, x.Label)
	}
	return strings.Join(parts, ", ")
}

func (g *simScene) loss(id, reason, via string) SimulationLoss {
	if d := g.byID[id]; d != nil {
		return SimulationLoss{ID: id, Label: d.Label, ClassLabel: d.ClassLabel, Criticality: d.Criticality, Reason: reason, Via: via}
	}
	c := g.infos[id]
	return SimulationLoss{ID: id, Label: c.Label, ClassLabel: c.ClassLabel, Criticality: c.Criticality, Reason: reason, Via: via}
}

func (g *simScene) classOf(id string) string {
	if d := g.byID[id]; d != nil {
		return d.ClassID
	}
	return g.infos[id].ClassID
}

func plural(n int, one, many string) string {
	if n > 1 {
		return fmt.Sprintf("%d %s", n, many)
	}
	return fmt.Sprintf("%d %s", n, one)
}

func setOf(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// simulate calcule ce qui s'arrête (fonction pure). s : la scène du parc entier ;
// rels : les relations de la CMDB ; infos : les CI hors scène qu'elles relient
// (une relation vers un CI inconnu est ignorée) ; in : ce que l'on coupe. Les
// identifiants de in absents de la scène sont ignorés (la route les refuse avant).
//
// Une perte n'est comptée que par rapport à l'état sans coupure : ce qui est déjà
// éteint ou isolé avant n'est pas « perdu ». Causes, de la plus forte à la plus
// faible : coupé, alimentation, dépendance, réseau. Un isolement réseau ne se
// propage pas par les relations.
func simulate(s Scene, rels []Relation, infos []ciInfo, in SimulationInput) SimulationResult {
	out := emptySimulation()
	if simInputEmpty(in) {
		return out
	}
	g := newSimScene(s, infos)
	cutDevices := map[string]bool{}
	for _, id := range in.Devices {
		if g.byID[id] != nil {
			cutDevices[id] = true
		}
	}
	cutCables := setOf(in.Cables)

	reasons := map[string]SimulationLoss{}
	for id := range cutDevices {
		reasons[id] = g.loss(id, ReasonCut, g.label(id))
	}

	// Alimentation.
	onBefore := g.power(nil, nil, false)
	onAfter := g.power(cutDevices, cutCables, in.Mains)
	for _, d := range g.devices {
		if onBefore[d.ID] && !onAfter[d.ID] && !cutDevices[d.ID] {
			reasons[d.ID] = g.loss(d.ID, ReasonPower, g.powerCause(d.ID, onAfter, cutCables))
		}
	}

	// Dépendances : depuis tout ce qui s'éteint.
	adj := map[string][]string{}
	for _, r := range rels {
		from, to, ok := dependencyEdge(r)
		if !ok || g.classOf(from) == "" || g.classOf(to) == "" {
			continue
		}
		adj[from] = append(adj[from], to)
	}
	queue := []string{}
	for _, d := range g.devices {
		if _, down := reasons[d.ID]; down {
			queue = append(queue, d.ID)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, to := range adj[cur] {
			if _, seen := reasons[to]; seen {
				continue
			}
			reasons[to] = g.loss(to, ReasonDependency, g.label(cur))
			queue = append(queue, to)
		}
	}

	// Réseau : isolé s'il atteignait une sortie avant et plus après. Sans aucun
	// câble réseau visible, il n'y a rien à évaluer ni à signaler.
	switch {
	case len(g.net) == 0:
	case len(g.exits) == 0:
		out.Warnings = append(out.Warnings, "Aucune sortie trouvée (box opérateur, lien WAN, routeur ou pare-feu) : l'isolement réseau n'est pas évalué.")
	default:
		before := g.reach(onBefore, nil)
		after := g.reach(onAfter, cutCables)
		for _, d := range g.devices {
			_, was := before[d.ID]
			_, is := after[d.ID]
			if _, down := reasons[d.ID]; was && !is && !down && onAfter[d.ID] {
				reasons[d.ID] = g.loss(d.ID, ReasonNetwork, g.netCause(d.ID, before, onAfter, cutCables))
			}
		}
	}

	for id, l := range reasons {
		if slices.Contains(serviceClasses, g.classOf(id)) {
			out.Services = append(out.Services, l)
		} else {
			out.Lost = append(out.Lost, l)
		}
	}
	slices.SortFunc(out.Lost, byCriticality)
	slices.SortFunc(out.Services, byCriticality)

	out.UPS, out.Warnings = g.upsReport(onAfter, cutDevices, cutCables, in.Mains, out.Warnings)
	out.Warnings = append(out.Warnings, g.powerWarnings(cutDevices, cutCables, in.Mains)...)
	return out
}

// upsReport : les onduleurs qui tiennent sur batterie, avec charge et autonomie.
func (g *simScene) upsReport(on, cutDevices, cutCables map[string]bool, mains bool, warnings []string) ([]SimulationUPS, []string) {
	load, unknown := g.upsLoad(on, cutCables)
	out := []SimulationUPS{}
	for _, d := range g.devices {
		if !isUPS(d) || cutDevices[d.ID] || !on[d.ID] {
			continue
		}
		ins := g.powerIn[d.ID]
		battery := len(ins) == 0 && mains
		if len(ins) > 0 {
			battery = !slices.ContainsFunc(ins, func(c Cable) bool { return livePower(c, on, cutCables) })
		}
		if !battery {
			continue
		}
		u := SimulationUPS{ID: d.ID, Label: d.Label, LoadW: int(math.Round(load[d.ID])), CapacityW: d.CapacityW}
		u.Overload = d.CapacityW != nil && *d.CapacityW > 0 && u.LoadW > *d.CapacityW
		switch {
		case d.BatteryWh == nil || *d.BatteryWh <= 0:
			warnings = append(warnings, "Onduleur "+d.Label+" : batterie non renseignée, il est supposé tenir. Autonomie inconnue.")
		case len(unknown[d.ID]) > 0:
			ids := make([]string, 0, len(unknown[d.ID]))
			for id := range unknown[d.ID] {
				ids = append(ids, id)
			}
			warnings = append(warnings, "Onduleur "+d.Label+" : consommation non renseignée pour "+
				plural(len(ids), "appareil", "appareils")+" ("+g.names(ids)+"). Autonomie inconnue.")
		case u.LoadW > 0:
			m := int(math.Round(float64(*d.BatteryWh) / float64(u.LoadW) * 60))
			u.RuntimeMin = &m
		}
		out = append(out, u)
	}
	slices.SortFunc(out, func(a, b SimulationUPS) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.ID, b.ID))
	})
	return out, warnings
}

// powerWarnings : appareils sans source déclarée et boucles, quand la coupure
// touche l'alimentation.
func (g *simScene) powerWarnings(cutDevices, cutCables map[string]bool, mains bool) []string {
	touched := mains
	for _, d := range g.devices {
		if cutDevices[d.ID] && len(g.powerOut[d.ID]) > 0 {
			touched = true
		}
		for _, c := range g.powerOut[d.ID] {
			if cutCables[c.ID] {
				touched = true
			}
		}
	}
	if !touched {
		return nil
	}
	var out []string
	var alone []string
	for _, d := range g.devices {
		if !cutDevices[d.ID] && needsPower(d) && len(g.powerIn[d.ID]) == 0 && len(g.powerOut[d.ID]) == 0 && !isUPS(d) {
			alone = append(alone, d.ID)
		}
	}
	switch {
	case len(alone) == 1:
		out = append(out, "1 appareil n'a aucune alimentation déclarée, il est supposé rester alimenté : "+g.names(alone)+".")
	case len(alone) > 1:
		out = append(out, fmt.Sprintf("%d appareils n'ont aucune alimentation déclarée, ils sont supposés rester alimentés : %s.", len(alone), g.names(alone)))
	}
	if loops := g.powerLoops(); len(loops) > 0 {
		out = append(out, "Boucle d'alimentation déclarée entre "+g.names(loops)+" : sans autre source, ces appareils sont comptés éteints, et la charge de la boucle n'est pas comptée.")
	}
	return out
}
