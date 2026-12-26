package studio

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	tc "github.com/maxb1906/regie/server/internal/features/ticketconfig"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	routes = append(routes, func(r chi.Router, d *deps.Deps) {
		r.With(rbac.Require("cmdb.read")).Get("/api/topology/studio", func(w http.ResponseWriter, r *http.Request) {
			s, err := loadScene(r.Context(), d, r.URL.Query().Get("site"))
			if err != nil {
				core.Fail(w, r, err)
				return
			}
			core.OK(w, s)
		})
	})
}

// sceneClasses : classes de matériel dessinées par le studio.
var sceneClasses = []string{"workstation", "server", "network", "peripheral"}

const defaultRackUnits = 42

// hostedSQL : le CI c est hébergé par un autre (VM, LXC), il n'a pas de boîtier.
const hostedSQL = `EXISTS (SELECT 1 FROM ci_relations h WHERE h.type='hosts' AND h.target_id=c.id)`

// rackOfSQL : LA baie de chaque CI (ci, rack). Si la CMDB en déclare plusieurs, la
// dernière relation créée l'emporte, la même pour l'affichage et pour le
// contrôle des U occupés.
const rackOfSQL = `SELECT DISTINCT ON (rel.source_id) rel.source_id AS ci, rel.target_id AS rack
	FROM ci_relations rel JOIN cis k ON k.id=rel.target_id
	WHERE rel.type='located_in' AND k.class_id='rack' AND k.status <> 'retired'
	ORDER BY rel.source_id, rel.created_at DESC, rel.id`

// member : où se trouve un CI, de quoi choisir ceux de la scène.
type member struct {
	ID   string
	Site string
	Rack string // vide : aucune position en baie
}

// ciRow : un CI de la scène tel que lu en base. Device est complet, sauf la façade.
type ciRow struct {
	Device
	Ports  int // nombre de ports saisi, 0 si inconnu
	Manual *FaceSpec
}

// powerLink : une ligne de studio_power_links.
type powerLink struct {
	ID, Source, SourcePort, Target, TargetPort string
}

const powerSQL = `SELECT id::text, source_ci::text, source_port, target_ci::text, target_port FROM studio_power_links`

func scanPower(row pgx.CollectableRow) (powerLink, error) {
	var l powerLink
	err := row.Scan(&l.ID, &l.Source, &l.SourcePort, &l.Target, &l.TargetPort)
	return l, err
}

// loadScene construit la scène : baies, matériel et câbles. site vide : tout le
// parc. Comme les autres vues de la topologie, la lecture demande cmdb.read sans
// filtre par groupe de machines.
func loadScene(ctx context.Context, d *deps.Deps, site string) (Scene, error) {
	racks, err := loadRacks(ctx, d)
	if err != nil {
		return Scene{}, err
	}
	members, err := loadMembers(ctx, d)
	if err != nil {
		return Scene{}, err
	}
	racks, ids := selectSite(racks, members, site)
	devices, cables, err := loadDevices(ctx, d, ids)
	if err != nil {
		return Scene{}, err
	}
	return Scene{Racks: core.NonNil(racks), Devices: core.NonNil(devices), Cables: core.NonNil(cables)}, nil
}

// selectSite garde les baies et les CI d'un site. Une baie est toujours montrée
// entière : elle suit si un de ses appareils est du site, et tous ses appareils
// la suivent. Sinon des U occupés paraîtraient libres.
func selectSite(racks []Rack, members []member, site string) ([]Rack, []string) {
	keep := map[string]bool{}
	for _, r := range racks {
		if site == "" || (r.SiteID != nil && *r.SiteID == site) {
			keep[r.ID] = true
		}
	}
	for _, m := range members {
		if m.Rack != "" && m.Site == site {
			keep[m.Rack] = true
		}
	}
	racks = slices.DeleteFunc(slices.Clone(racks), func(r Rack) bool { return !keep[r.ID] })
	ids := []string{}
	for _, m := range members {
		if site == "" || m.Site == site || keep[m.Rack] {
			ids = append(ids, m.ID)
		}
	}
	return racks, ids
}

func loadRacks(ctx context.Context, d *deps.Deps) ([]Rack, error) {
	rows, err := d.DB.Query(ctx, `SELECT id::text, name, attrs, site_id::text FROM cis WHERE class_id='rack' AND status <> 'retired' ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rack{}
	for rows.Next() {
		var r Rack
		var attrs map[string]any
		if err := rows.Scan(&r.ID, &r.Label, &attrs, &r.SiteID); err != nil {
			return nil, err
		}
		r.Units = rackUnits(attrs)
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadMembers(ctx context.Context, d *deps.Deps) ([]member, error) {
	rows, err := d.DB.Query(ctx, `SELECT c.id::text, coalesce(c.site_id::text,''), CASE WHEN c.rack_u >= 1 THEN coalesce(p.rack::text,'') ELSE '' END
		FROM cis c LEFT JOIN (`+rackOfSQL+`) p ON p.ci=c.id
		WHERE c.class_id = ANY($1) AND c.status <> 'retired' AND NOT `+hostedSQL, sceneClasses)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []member{}
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.ID, &m.Site, &m.Rack); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// loadDevices lit les CI demandés, avec leur façade, et les câbles entre eux.
func loadDevices(ctx context.Context, d *deps.Deps, ids []string) ([]Device, []Cable, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	rows, err := loadCIs(ctx, d, ids)
	if err != nil {
		return nil, nil, err
	}
	snmp, err := loadSNMP(ctx, d, ids)
	if err != nil {
		return nil, nil, err
	}
	links, err := loadLinks(ctx, d, ids)
	if err != nil {
		return nil, nil, err
	}
	power, err := loadPower(ctx, d, ids)
	if err != nil {
		return nil, nil, err
	}
	devices, cables := assemble(rows, snmp, links, power)
	return devices, cables, nil
}

func loadCIs(ctx context.Context, d *deps.Deps, ids []string) ([]ciRow, error) {
	rows, err := d.DB.Query(ctx, `SELECT c.id::text, c.name, c.class_id, `+cmdb.KindSQL("cl", "c")+`, coalesce(c.attrs->>'device_type',''), c.manufacturer, c.model, c.ip,
		c.status, c.criticality, c.machine_id::text, m.online,
		(SELECT count(*) FROM alerts al WHERE al.machine_id=c.machine_id AND al.state='open'),
		(SELECT count(*) FROM ticket_cis tc JOIN tickets t ON t.id=tc.ticket_id WHERE tc.ci_id=c.id AND t.type = ANY($2::text[]) AND t.status_category NOT IN ('resolved','closed')),
		(SELECT count(*) FROM patches_missing pm WHERE pm.machine_id=c.machine_id),
		c.attrs, p.rack::text, c.rack_u, c.rack_height, s.bench_x, s.face, s.power_w, s.capacity_w, s.battery_wh
		FROM cis c JOIN cmdb_classes cl ON cl.id=c.class_id LEFT JOIN machines m ON m.id=c.machine_id
		LEFT JOIN (`+rackOfSQL+`) p ON p.ci=c.id LEFT JOIN studio_items s ON s.ci_id=c.id
		WHERE c.id::text = ANY($1) ORDER BY c.name, c.id`, ids, tc.Of(d).Current().IncidentTypes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ciRow{}
	for rows.Next() {
		var c ciRow
		var attrs map[string]any
		var rack *string
		var u, height, bench *int
		var face []byte
		if err := rows.Scan(&c.ID, &c.Label, &c.ClassID, &c.ClassLabel, &c.DeviceType, &c.Manufacturer, &c.Model, &c.IP,
			&c.Status, &c.Criticality, &c.MachineID, &c.Online, &c.Alerts, &c.Incidents, &c.Patches,
			&attrs, &rack, &u, &height, &bench, &face, &c.PowerW, &c.CapacityW, &c.BatteryWh); err != nil {
			return nil, err
		}
		c.Placement = placementOf(rack, u, height, bench)
		c.Ports, _ = attrInt(attrs, "ports")
		if face != nil {
			var f FaceSpec
			if json.Unmarshal(face, &f) == nil && f.Form != "" {
				c.Manual = &f
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// placementOf : la position en baie (CMDB) l'emporte sur le plan de travail. Un
// CI « situé dans » une baie sans U reste à placer.
func placementOf(rack *string, u, height, bench *int) *Placement {
	if rack != nil && u != nil && *u >= 1 {
		p := &Placement{Zone: ZoneRack, RackID: *rack, U: *u, Height: 1}
		if height != nil && *height > 1 {
			p.Height = *height
		}
		return p
	}
	if bench != nil {
		return &Placement{Zone: ZoneBench, X: *bench}
	}
	return nil
}

// attrInt lit un attribut numérique, saisi en nombre ou en texte (« 24 », « 24,0 »).
func attrInt(attrs map[string]any, key string) (int, bool) {
	var f float64
	switch v := attrs[key].(type) {
	case float64:
		f = v
	case string:
		var err error
		if f, err = strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(v), ",", "."), 64); err != nil {
			return 0, false
		}
	default:
		return 0, false
	}
	if math.IsNaN(f) || f < 0 || f > 1e6 {
		return 0, false
	}
	return int(f), true
}

func rackUnits(attrs map[string]any) int {
	if n, ok := attrInt(attrs, "units"); ok && n >= 1 {
		return n
	}
	return defaultRackUnits
}

func loadSNMP(ctx context.Context, d *deps.Deps, ids []string) (map[string][]snmpPort, error) {
	rows, err := d.DB.Query(ctx, `SELECT ci_id::text, name, oper_up, speed_mbps, pvid, is_uplink FROM topo_ports WHERE ci_id::text = ANY($1) ORDER BY ci_id, if_index`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]snmpPort{}
	for rows.Next() {
		var ci string
		var p snmpPort
		if err := rows.Scan(&ci, &p.Name, &p.Up, &p.SpeedMbps, &p.VLAN, &p.Uplink); err != nil {
			return nil, err
		}
		out[ci] = append(out[ci], p)
	}
	return out, rows.Err()
}

// loadLinks lit les liens réseau qui touchent un des CI. Les liens visibles
// d'abord, puis du plus ancien au plus récent : cet ordre décide des ports donnés
// aux liens sans nom de port, il doit être stable.
func loadLinks(ctx context.Context, d *deps.Deps, ids []string) ([]Cable, error) {
	rows, err := d.DB.Query(ctx, `SELECT id::text, a_ci::text, a_port, b_ci::text, b_port, kind, manual, hidden, conflict, note FROM topo_links
		WHERE a_ci::text = ANY($1) OR b_ci::text = ANY($1) ORDER BY hidden, first_seen, id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Cable{}
	for rows.Next() {
		c := Cable{Layer: LayerNetwork}
		if err := rows.Scan(&c.ID, &c.A.CI, &c.A.Port, &c.B.CI, &c.B.Port, &c.Kind, &c.Manual, &c.Hidden, &c.Conflict, &c.Note); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func loadPower(ctx context.Context, d *deps.Deps, ids []string) ([]powerLink, error) {
	rows, err := d.DB.Query(ctx, powerSQL+` WHERE source_ci::text = ANY($1) OR target_ci::text = ANY($1) ORDER BY created_at, id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPower)
}

// assemble choisit les façades et relie les câbles (fonction pure).
//
// Un port nommé par un lien existe toujours sur la façade, même si l'autre bout
// est hors de la scène (VM vue derrière un port, appareil d'un autre site). Un
// câble n'est rendu que si ses deux bouts sont dans la scène.
func assemble(rows []ciRow, snmp map[string][]snmpPort, links []Cable, power []powerLink) ([]Device, []Cable) {
	devices := make([]Device, len(rows))
	faces := map[string]*FaceSpec{}
	used := map[string]map[string]bool{} // CI → ports réseau déjà pris
	for i, c := range rows {
		devices[i] = c.Device
		f := &devices[i].Face
		if c.Manual != nil {
			*f = withState(*c.Manual, snmp[c.ID])
			f.Source = SourceManual
		} else {
			*f = withSNMP(deduceFace(c.ClassID, c.DeviceType, c.Ports), snmp[c.ID])
		}
		faces[c.ID] = f
		used[c.ID] = map[string]bool{}
	}

	// Ports nommés d'abord : un lien sans nom ne doit pas prendre leur place.
	name := func(e CableEnd, media string) {
		if f := faces[e.CI]; f != nil && e.Port != "" {
			f.ensurePort(e.Port, media, snmp[e.CI])
			used[e.CI][e.Port] = true
		}
	}
	for _, l := range links {
		name(l.A, MediaRJ45)
		name(l.B, MediaRJ45)
	}
	for _, l := range power {
		name(CableEnd{l.Source, l.SourcePort}, MediaPowerOut)
		name(CableEnd{l.Target, l.TargetPort}, MediaPowerIn)
	}

	cables := []Cable{}
	for _, l := range links {
		if faces[l.A.CI] == nil || faces[l.B.CI] == nil {
			continue
		}
		l.Media = CableCopper
		for _, e := range []*CableEnd{&l.A, &l.B} {
			f := faces[e.CI]
			if e.Port == "" {
				e.Port = f.namelessPort(used[e.CI])
				used[e.CI][e.Port] = true
			}
			if f.port(e.Port).Media == MediaSFP {
				l.Media = CableFiber
			}
		}
		cables = append(cables, l)
	}
	for _, l := range power {
		if faces[l.Source] == nil || faces[l.Target] == nil {
			continue
		}
		cables = append(cables, Cable{ID: l.ID, Layer: LayerPower, A: CableEnd{l.Source, l.SourcePort}, B: CableEnd{l.Target, l.TargetPort},
			Media: CablePower, Kind: LayerPower, Manual: true})
	}
	for i := range devices {
		devices[i].Face.Ports = core.NonNil(devices[i].Face.Ports)
	}
	return devices, cables
}
