// Package topology (lots L22-L23) : collecte de la topologie réseau par SNMP
// (LLDP, CDP, tables MAC, VLAN, ARP, ENTITY-MIB), inférence du graphe de liens,
// liens manuels qui survivent aux collectes, et vues de schéma (physique,
// logique, services, baies) avec leur mise en forme enregistrée.
package topology

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/features/discovery"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "topology", Order: 60, Register: register, Start: start})
}

type feature struct {
	d       *deps.Deps
	mu      sync.Mutex
	running bool
	lastRun time.Time
}

var shared *feature

func get(d *deps.Deps) *feature {
	if shared == nil {
		shared = &feature{d: d}
	}
	return shared
}

// Settings : réglages de la collecte.
type Settings struct {
	IntervalMinutes     int     `json:"interval_minutes"`
	DefaultCredentialID *string `json:"default_credential_id"`
	AutoAdd             bool    `json:"auto_add"`   // ajoute les CI réseau administrables ayant une IP
	StaleDays           int     `json:"stale_days"` // liens déduits non revus depuis N jours : supprimés
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{IntervalMinutes: 60, AutoAdd: true, StaleDays: 7}
	_, _ = core.GetSetting(ctx, f.d.DB, "topology", &s)
	if s.IntervalMinutes < 5 {
		s.IntervalMinutes = 5
	}
	if s.StaleDays < 1 {
		s.StaleDays = 7
	}
	return s
}

func register(r chi.Router, d *deps.Deps) {
	f := get(d)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("cmdb.read"))
		r.Get("/api/topology/devices", f.listDevices)
		r.Get("/api/topology/devices/{ci}", f.getDevice)
		r.Get("/api/topology/candidates", f.candidates)
		r.Get("/api/topology/links", f.listLinks)
		r.Get("/api/topology/where", f.where)
		r.Get("/api/topology/views/{kind}", f.getView)
		r.Get("/api/topology/racks", f.racks)
		r.Get("/api/topology/settings", f.getSettings)
		r.Get("/api/topology/status", f.status)
		r.Get("/api/topology/containers", f.listContainers)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("topology.edit"))
		r.Post("/api/topology/devices", f.saveDevice)
		r.Put("/api/topology/devices/{ci}", f.saveDevice)
		r.Delete("/api/topology/devices/{ci}", f.deleteDevice)
		r.Post("/api/topology/collect", f.collectNow)
		r.Post("/api/topology/links", f.createLink)
		r.Put("/api/topology/links/{id}", f.updateLink)
		r.Delete("/api/topology/links/{id}", f.deleteLink)
		r.Put("/api/topology/views/{kind}", f.saveView)
		r.Put("/api/topology/containers/{ci}", f.setContainer)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/topology/settings", f.putSettings)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := get(d)
	d.Every(ctx, "topology.collect", 2*time.Minute, 5*time.Minute, func(ctx context.Context) {
		if time.Since(f.lastRun) >= time.Duration(f.settings(ctx).IntervalMinutes)*time.Minute {
			f.collectAll(ctx, "")
		}
	})
}

// ---------- Réglages ----------

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.IntervalMinutes < 5 || in.IntervalMinutes > 1440 {
		core.Fail(w, r, core.ErrBadRequest("Intervalle de 5 à 1440 minutes"))
		return
	}
	if in.StaleDays < 1 || in.StaleDays > 365 {
		core.Fail(w, r, core.ErrBadRequest("Rétention de 1 à 365 jours"))
		return
	}
	if in.DefaultCredentialID != nil && *in.DefaultCredentialID == "" {
		in.DefaultCredentialID = nil
	}
	if err := core.SetSetting(r.Context(), f.d.DB, "topology", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "topology.settings", "topologie", "", in)
	core.OK(w, in)
}

func (f *feature) status(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	running, last := f.running, f.lastRun
	f.mu.Unlock()
	var lastPtr *time.Time
	if !last.IsZero() {
		lastPtr = &last
	}
	core.OK(w, map[string]any{"running": running, "last_run": lastPtr})
}

// ---------- Équipements collectés ----------

type Device struct {
	CIID         string          `json:"ci_id"`
	Ref          string          `json:"ref"`
	Name         string          `json:"name"`
	ClassID      string          `json:"class_id"`
	IP           string          `json:"ip"`
	CredentialID *string         `json:"credential_id"`
	Credential   *string         `json:"credential_name"`
	SysName      string          `json:"sys_name"`
	SysDescr     string          `json:"sys_descr"`
	Chassis      string          `json:"chassis_id"`
	Entity       json.RawMessage `json:"entity"`
	Enabled      bool            `json:"enabled"`
	LastPoll     *time.Time      `json:"last_poll"`
	LastError    string          `json:"last_error"`
	Ports        int             `json:"ports"`
	PortsUp      int             `json:"ports_up"`
	Neighbors    int             `json:"neighbors"`
	MACs         int             `json:"macs"`
	SiteID       *string         `json:"site_id"`
}

const devSQL = `SELECT d.ci_id::text, 'CI-'||lpad(c.number::text, 6, '0'), c.name, c.class_id, d.ip, d.credential_id::text, cr.name, d.sys_name, d.sys_descr,
	d.chassis_id, d.entity, d.enabled, d.last_poll, d.last_error,
	(SELECT count(*) FROM topo_ports p WHERE p.ci_id=d.ci_id), (SELECT count(*) FROM topo_ports p WHERE p.ci_id=d.ci_id AND p.oper_up),
	(SELECT count(*) FROM topo_neighbors n WHERE n.ci_id=d.ci_id), (SELECT count(*) FROM topo_fdb x WHERE x.ci_id=d.ci_id), c.site_id::text
	FROM topo_devices d JOIN cis c ON c.id=d.ci_id LEFT JOIN credentials cr ON cr.id=d.credential_id`

func scanDevice(row pgx.Row) (Device, error) {
	var d Device
	err := row.Scan(&d.CIID, &d.Ref, &d.Name, &d.ClassID, &d.IP, &d.CredentialID, &d.Credential, &d.SysName, &d.SysDescr, &d.Chassis, &d.Entity,
		&d.Enabled, &d.LastPoll, &d.LastError, &d.Ports, &d.PortsUp, &d.Neighbors, &d.MACs, &d.SiteID)
	return d, err
}

func (f *feature) listDevices(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), devSQL+` ORDER BY c.name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, d)
	}
	core.OK(w, out)
}

func (f *feature) getDevice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ci := chi.URLParam(r, "ci")
	d, err := scanDevice(f.d.DB.QueryRow(ctx, devSQL+` WHERE d.ci_id::text=$1`, ci))
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Équipement non collecté"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ports := []map[string]any{}
	rows, err := f.d.DB.Query(ctx, `SELECT p.if_index, p.name, p.alias, p.mac, p.speed_mbps, p.oper_up, p.pvid, p.is_uplink, p.mac_count,
		(SELECT json_agg(json_build_object('ci_id', o.id, 'name', o.name, 'port', CASE WHEN l.a_ci=p.ci_id THEN l.b_port ELSE l.a_port END, 'kind', l.kind))
		   FROM topo_links l JOIN cis o ON o.id = CASE WHEN l.a_ci=p.ci_id THEN l.b_ci ELSE l.a_ci END
		  WHERE NOT l.hidden AND ((l.a_ci=p.ci_id AND l.a_port=p.name) OR (l.b_ci=p.ci_id AND l.b_port=p.name)))
		FROM topo_ports p WHERE p.ci_id::text=$1 ORDER BY p.if_index`, ci)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for rows.Next() {
		var idx, macs int
		var name, alias, mac string
		var speed int64
		var up, uplink bool
		var pvid *int
		var links json.RawMessage
		if rows.Scan(&idx, &name, &alias, &mac, &speed, &up, &pvid, &uplink, &macs, &links) == nil {
			if links == nil {
				links = json.RawMessage("[]")
			}
			ports = append(ports, map[string]any{"if_index": idx, "name": name, "alias": alias, "mac": mac, "speed_mbps": speed, "oper_up": up,
				"pvid": pvid, "is_uplink": uplink, "mac_count": macs, "links": links})
		}
	}
	rows.Close()
	neigh := []map[string]any{}
	rows, err = f.d.DB.Query(ctx, `SELECT n.if_index, n.protocol, n.remote_chassis, n.remote_port, n.remote_port_desc, n.remote_name, n.remote_addr,
		n.remote_ci_id::text, c.name, n.last_seen FROM topo_neighbors n LEFT JOIN cis c ON c.id=n.remote_ci_id WHERE n.ci_id::text=$1 ORDER BY n.if_index`, ci)
	if err == nil {
		for rows.Next() {
			var idx int
			var proto, ch, rp, rpd, rn, ra string
			var rci, rname *string
			var seen time.Time
			if rows.Scan(&idx, &proto, &ch, &rp, &rpd, &rn, &ra, &rci, &rname, &seen) == nil {
				neigh = append(neigh, map[string]any{"if_index": idx, "protocol": proto, "remote_chassis": ch, "remote_port": rp, "remote_port_desc": rpd,
					"remote_name": rn, "remote_addr": ra, "remote_ci_id": rci, "remote_ci_name": rname, "last_seen": seen})
			}
		}
		rows.Close()
	}
	vlans := []map[string]any{}
	rows, err = f.d.DB.Query(ctx, `SELECT vlan_id, name FROM topo_vlans WHERE ci_id::text=$1 ORDER BY vlan_id`, ci)
	if err == nil {
		for rows.Next() {
			var id int
			var name string
			if rows.Scan(&id, &name) == nil {
				vlans = append(vlans, map[string]any{"vlan_id": id, "name": name})
			}
		}
		rows.Close()
	}
	core.OK(w, map[string]any{"device": d, "ports": ports, "neighbors": neigh, "vlans": vlans})
}

// candidates : CI réseau avec IP pas encore collectés.
func (f *feature) candidates(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT c.id::text, c.name, c.class_id, c.ip, coalesce(c.attrs->>'device_type',''), `+cmdb.KindSQL("k", "c")+` FROM cis c JOIN cmdb_classes k ON k.id=c.class_id
		WHERE c.class_id IN ('network','peripheral','server') AND c.ip <> '' AND c.status <> 'retired'
		AND NOT EXISTS (SELECT 1 FROM topo_devices d WHERE d.ci_id=c.id) ORDER BY (c.class_id='network') DESC, c.name LIMIT 500`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, class, ip, typ, label string
		if rows.Scan(&id, &name, &class, &ip, &typ, &label) == nil {
			out = append(out, map[string]any{"id": id, "name": name, "class_id": class, "ip": ip, "device_type": typ, "class_label": label})
		}
	}
	core.OK(w, out)
}

func (f *feature) saveDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CIID         string  `json:"ci_id"`
		IP           string  `json:"ip"`
		CredentialID *string `json:"credential_id"`
		Enabled      *bool   `json:"enabled"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if id := chi.URLParam(r, "ci"); id != "" {
		in.CIID = id
	}
	var name, ciIP string
	if err := f.d.DB.QueryRow(ctx, `SELECT name, ip FROM cis WHERE id::text=$1`, in.CIID).Scan(&name, &ciIP); err != nil {
		core.Fail(w, r, core.ErrNotFound("CI introuvable"))
		return
	}
	in.IP = strings.TrimSpace(in.IP)
	if in.IP == "" {
		in.IP = ciIP
	}
	if in.IP == "" {
		core.Fail(w, r, core.ErrBadRequest("Adresse IP de gestion obligatoire"))
		return
	}
	var cred any
	if in.CredentialID != nil && *in.CredentialID != "" {
		var kind string
		if err := f.d.DB.QueryRow(ctx, `SELECT kind FROM credentials WHERE id::text=$1`, *in.CredentialID).Scan(&kind); err != nil || kind != "snmp" {
			core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP inconnu"))
			return
		}
		cred = *in.CredentialID
	}
	enabled := in.Enabled == nil || *in.Enabled
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO topo_devices(ci_id, ip, credential_id, enabled) VALUES ($1,$2,$3,$4)
		ON CONFLICT (ci_id) DO UPDATE SET ip=EXCLUDED.ip, credential_id=EXCLUDED.credential_id, enabled=EXCLUDED.enabled`, in.CIID, in.IP, cred, enabled); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.device_save", name, "", map[string]any{"ip": in.IP, "enabled": enabled})
	if enabled {
		go f.collectAll(context.WithoutCancel(ctx), in.CIID)
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) deleteDevice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ci := chi.URLParam(r, "ci")
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		for _, t := range []string{"topo_ports", "topo_fdb", "topo_arp", "topo_vlans", "topo_neighbors"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+t+` WHERE ci_id::text=$1`, ci); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM topo_links WHERE NOT manual AND (a_ci::text=$1 OR b_ci::text=$1)`, ci); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM topo_devices WHERE ci_id::text=$1`, ci)
		return err
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.device_delete", ci, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) collectNow(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	running := f.running
	f.mu.Unlock()
	if running {
		core.Fail(w, r, core.ErrConflict("Une collecte est déjà en cours"))
		return
	}
	_ = f.d.Audit.Record(r.Context(), "topology.collect", "topologie", "", nil)
	go f.collectAll(context.WithoutCancel(r.Context()), "")
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Collecte ----------

func (f *feature) credential(ctx context.Context, id *string) (discovery.SNMPCred, error) {
	cred := discovery.SNMPCred{Version: "2c", Community: "public"}
	if id == nil || *id == "" {
		st := f.settings(ctx)
		if st.DefaultCredentialID == nil {
			return cred, nil
		}
		id = st.DefaultCredentialID
	}
	var enc []byte
	if err := f.d.DB.QueryRow(ctx, `SELECT secret_enc FROM credentials WHERE id::text=$1 AND kind='snmp'`, *id).Scan(&enc); err != nil {
		return cred, err
	}
	var sec struct {
		SNMP *discovery.SNMPCred `json:"snmp"`
	}
	if err := f.d.Secrets.OpenJSON(enc, &sec); err != nil {
		return cred, err
	}
	if sec.SNMP != nil {
		cred = *sec.SNMP
	}
	return cred, nil
}

// autoAdd ajoute les CI réseau administrables (attribut « managed ») ayant une IP.
func (f *feature) autoAdd(ctx context.Context) {
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO topo_devices(ci_id, ip) SELECT c.id, c.ip FROM cis c WHERE c.class_id='network' AND c.ip<>''
		AND c.status <> 'retired' AND coalesce(c.attrs->>'managed','') IN ('true','oui') ON CONFLICT (ci_id) DO NOTHING`)
}

// collectAll interroge les équipements (ou un seul) puis recalcule le graphe.
func (f *feature) collectAll(ctx context.Context, only string) {
	f.mu.Lock()
	if f.running {
		f.mu.Unlock()
		return
	}
	f.running = true
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.running = false
		if only == "" {
			f.lastRun = time.Now()
		}
		f.mu.Unlock()
	}()
	if f.settings(ctx).AutoAdd {
		f.autoAdd(ctx)
	}
	q := `SELECT ci_id::text, ip, credential_id::text FROM topo_devices WHERE enabled`
	args := []any{}
	if only != "" {
		q += ` AND ci_id::text=$1`
		args = append(args, only)
	}
	rows, err := f.d.DB.Query(ctx, q, args...)
	if err != nil {
		return
	}
	type target struct {
		ci, ip string
		cred   *string
	}
	var list []target
	for rows.Next() {
		var t target
		if rows.Scan(&t.ci, &t.ip, &t.cred) == nil {
			list = append(list, t)
		}
	}
	rows.Close()
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, t := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func(t target) {
			defer wg.Done()
			defer func() { <-sem }()
			cred, err := f.credential(ctx, t.cred)
			if err != nil {
				_, _ = f.d.DB.Exec(ctx, `UPDATE topo_devices SET last_poll=now(), last_error=$2 WHERE ci_id::text=$1`, t.ci, "Identifiant SNMP illisible")
				return
			}
			c, err := collect(t.ip, cred)
			if err != nil {
				_, _ = f.d.DB.Exec(ctx, `UPDATE topo_devices SET last_poll=now(), last_error=$2 WHERE ci_id::text=$1`, t.ci, err.Error())
				return
			}
			if err := f.store(ctx, t.ci, c); err != nil {
				f.d.Log.Warn("topologie : enregistrement impossible", "ci", t.ci, "err", err)
			}
		}(t)
	}
	wg.Wait()
	if err := f.rebuild(ctx); err != nil {
		f.d.Log.Warn("topologie : recalcul du graphe impossible", "err", err)
	}
}

// store remplace les tables de l'équipement par la collecte.
func (f *feature) store(ctx context.Context, ci string, c *Collected) error {
	ent, _ := json.Marshal(core.NonNil(c.Entities))
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE topo_devices SET sys_name=$2, sys_descr=$3, chassis_id=$4, entity=$5, last_poll=now(), last_error='' WHERE ci_id::text=$1`,
			ci, c.SysName, c.SysDescr, c.Chassis, ent); err != nil {
			return err
		}
		for _, t := range []string{"topo_ports", "topo_fdb", "topo_vlans", "topo_neighbors"} {
			if _, err := tx.Exec(ctx, `DELETE FROM `+t+` WHERE ci_id::text=$1`, ci); err != nil {
				return err
			}
		}
		b := &pgx.Batch{}
		for _, p := range c.Ports {
			b.Queue(`INSERT INTO topo_ports(ci_id, if_index, name, alias, mac, speed_mbps, oper_up, pvid) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
				ci, p.IfIndex, p.Name, p.Alias, p.MAC, p.SpeedMbps, p.Up, p.PVID)
		}
		for _, n := range c.Neigh {
			b.Queue(`INSERT INTO topo_neighbors(ci_id, if_index, protocol, remote_chassis, remote_port, remote_port_desc, remote_name, remote_addr)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, ci, n.IfIndex, n.Protocol, n.RemoteChassis, n.RemotePort, n.RemotePortDesc, n.RemoteName, n.RemoteAddr)
		}
		for _, x := range c.FDB {
			b.Queue(`INSERT INTO topo_fdb(ci_id, mac, vlan, if_index) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, ci, x.MAC, x.VLAN, x.IfIndex)
		}
		for id, name := range c.VLANs {
			b.Queue(`INSERT INTO topo_vlans(ci_id, vlan_id, name) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, ci, id, name)
		}
		for _, a := range c.ARP {
			b.Queue(`INSERT INTO topo_arp(ip, mac, ci_id, last_seen) VALUES ($1,$2,$3,now()) ON CONFLICT (ip, mac) DO UPDATE SET ci_id=EXCLUDED.ci_id, last_seen=now()`,
				a.IP, a.MAC, ci)
		}
		return tx.SendBatch(ctx, b).Close()
	})
	if err != nil {
		return err
	}
	// Firmware relevé : attribut du CI (sauf saisie manuelle).
	if fw := c.Firmware(); fw != "" {
		_, _ = f.d.DB.Exec(ctx, `UPDATE cis SET attrs = attrs || jsonb_build_object('firmware', $2::text),
			sources = sources || '{"firmware":"auto:snmp"}', last_auto_at=now(), updated_at = CASE WHEN attrs->>'firmware' IS DISTINCT FROM $2 THEN now() ELSE updated_at END
			WHERE id::text=$1 AND coalesce(sources->>'firmware','') <> 'manuel'`, ci, fw)
	}
	_, _ = f.d.DB.Exec(ctx, `DELETE FROM topo_arp WHERE last_seen < now() - interval '7 days'`)
	return nil
}

// rebuild recalcule le graphe de liens depuis les données collectées.
func (f *feature) rebuild(ctx context.Context) error {
	devs := []DevInput{}
	idx := map[string]int{}
	rows, err := f.d.DB.Query(ctx, `SELECT d.ci_id::text, c.name, d.sys_name, d.ip, d.chassis_id FROM topo_devices d JOIN cis c ON c.id=d.ci_id WHERE d.last_poll IS NOT NULL`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var d DevInput
		if rows.Scan(&d.CI, &d.Name, &d.SysName, &d.IP, &d.Chassis) == nil {
			idx[d.CI] = len(devs)
			devs = append(devs, d)
		}
	}
	rows.Close()
	rows, err = f.d.DB.Query(ctx, `SELECT ci_id::text, if_index, name, alias, mac FROM topo_ports`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ci string
		var p Port
		if rows.Scan(&ci, &p.IfIndex, &p.Name, &p.Alias, &p.MAC) == nil {
			if i, ok := idx[ci]; ok {
				devs[i].Ports = append(devs[i].Ports, p)
			}
		}
	}
	rows.Close()
	rows, err = f.d.DB.Query(ctx, `SELECT ci_id::text, if_index, protocol, remote_chassis, remote_port, remote_port_desc, remote_name, remote_addr FROM topo_neighbors`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ci string
		var n Neighbor
		if rows.Scan(&ci, &n.IfIndex, &n.Protocol, &n.RemoteChassis, &n.RemotePort, &n.RemotePortDesc, &n.RemoteName, &n.RemoteAddr) == nil {
			if i, ok := idx[ci]; ok {
				devs[i].Neighbors = append(devs[i].Neighbors, n)
			}
		}
	}
	rows.Close()
	rows, err = f.d.DB.Query(ctx, `SELECT ci_id::text, mac, vlan, if_index FROM topo_fdb`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ci string
		var x FDBEntry
		if rows.Scan(&ci, &x.MAC, &x.VLAN, &x.IfIndex) == nil {
			if i, ok := idx[ci]; ok {
				devs[i].FDB = append(devs[i].FDB, x)
			}
		}
	}
	rows.Close()
	eps := []Endpoint{}
	rows, err = f.d.DB.Query(ctx, `SELECT id::text, name, ip, macs FROM cis WHERE status <> 'retired' AND (cardinality(macs) > 0 OR ip <> '')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var e Endpoint
		if rows.Scan(&e.CI, &e.Name, &e.IP, &e.MACs) == nil {
			eps = append(eps, e)
		}
	}
	rows.Close()
	// Postes connus seulement par l'ARP d'un routeur : MAC ajoutée par l'IP.
	arp := map[string][]string{}
	if rows, err = f.d.DB.Query(ctx, `SELECT ip, mac FROM topo_arp`); err == nil {
		for rows.Next() {
			var ip, mac string
			if rows.Scan(&ip, &mac) == nil {
				arp[ip] = append(arp[ip], mac)
			}
		}
		rows.Close()
	}
	for i := range eps {
		if len(eps[i].MACs) == 0 && eps[i].IP != "" {
			eps[i].MACs = arp[eps[i].IP]
		}
	}

	res := Infer(devs, eps)
	st := f.settings(ctx)
	return pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		b := &pgx.Batch{}
		b.Queue(`UPDATE topo_ports SET is_uplink=false, mac_count=0`)
		for k, n := range res.MACCount {
			b.Queue(`UPDATE topo_ports SET mac_count=$3 WHERE ci_id::text=$1 AND if_index=$2`, k.CI, k.IfIndex, n)
		}
		for k := range res.Uplinks {
			b.Queue(`UPDATE topo_ports SET is_uplink=true WHERE ci_id::text=$1 AND if_index=$2`, k.CI, k.IfIndex)
		}
		b.Queue(`UPDATE topo_neighbors SET remote_ci_id=NULL`)
		for i := range devs {
			for _, n := range devs[i].Neighbors {
				if r, ok := res.Resolved[NeighborKey(devs[i].CI, n)]; ok {
					b.Queue(`UPDATE topo_neighbors SET remote_ci_id=$6 WHERE ci_id::text=$1 AND if_index=$2 AND protocol=$3 AND remote_chassis=$4 AND remote_port=$5`,
						devs[i].CI, n.IfIndex, n.Protocol, n.RemoteChassis, n.RemotePort, r)
				}
			}
		}
		for _, l := range res.Links {
			b.Queue(`INSERT INTO topo_links(a_ci, a_port, b_ci, b_port, kind) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (a_ci, a_port, b_ci, b_port) DO UPDATE SET last_seen=now(), kind=CASE WHEN topo_links.manual THEN topo_links.kind ELSE EXCLUDED.kind END`,
				l.A, l.APort, l.B, l.BPort, l.Kind)
		}
		b.Queue(`DELETE FROM topo_links WHERE NOT manual AND last_seen < now() - $1::interval`, fmt.Sprintf("%d days", st.StaleDays))
		// Un lien manuel est en conflit si la collecte relie un de ses ports à autre chose.
		b.Queue(`UPDATE topo_links m SET conflict = coalesce((
			SELECT 'La collecte voit ' || o.name || ' sur ce port' FROM topo_links a JOIN cis o ON o.id = CASE WHEN a.a_ci IN (m.a_ci, m.b_ci) THEN a.b_ci ELSE a.a_ci END
			WHERE NOT a.manual AND a.id <> m.id AND a.last_seen > now() - interval '1 hour' AND (
			  (a.a_ci=m.a_ci AND a.a_port=m.a_port AND m.a_port<>'' AND a.b_ci<>m.b_ci) OR (a.b_ci=m.a_ci AND a.b_port=m.a_port AND m.a_port<>'' AND a.a_ci<>m.b_ci) OR
			  (a.a_ci=m.b_ci AND a.a_port=m.b_port AND m.b_port<>'' AND a.b_ci<>m.a_ci) OR (a.b_ci=m.b_ci AND a.b_port=m.b_port AND m.b_port<>'' AND a.a_ci<>m.a_ci))
			LIMIT 1), '') WHERE m.manual`)
		return tx.SendBatch(ctx, b).Close()
	})
}

// ---------- Liens ----------

type LinkRow struct {
	ID        string    `json:"id"`
	A         string    `json:"a_ci"`
	AName     string    `json:"a_name"`
	APort     string    `json:"a_port"`
	B         string    `json:"b_ci"`
	BName     string    `json:"b_name"`
	BPort     string    `json:"b_port"`
	Kind      string    `json:"kind"`
	Manual    bool      `json:"manual"`
	Hidden    bool      `json:"hidden"`
	Conflict  string    `json:"conflict"`
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`

	// Sens du lien, résolu par linkUpstream.
	upSide         string
	relation, rank int
}

const linkSQL = `SELECT l.id::text, l.a_ci::text, a.name, l.a_port, l.b_ci::text, b.name, l.b_port, l.kind, l.manual, l.hidden, l.conflict, l.note,
	l.created_by, l.first_seen, l.last_seen, l.up_side, ` + linkRelationSQL + `, cmdb_net_upstream(l.a_ci, l.b_ci)
	FROM topo_links l JOIN cis a ON a.id=l.a_ci JOIN cis b ON b.id=l.b_ci`

func scanLink(row pgx.Row) (LinkRow, error) {
	var l LinkRow
	err := row.Scan(&l.ID, &l.A, &l.AName, &l.APort, &l.B, &l.BName, &l.BPort, &l.Kind, &l.Manual, &l.Hidden, &l.Conflict, &l.Note, &l.CreatedBy, &l.FirstSeen, &l.LastSeen,
		&l.upSide, &l.relation, &l.rank)
	return l, err
}

func (f *feature) links(ctx context.Context, where string, args ...any) ([]LinkRow, error) {
	rows, err := f.d.DB.Query(ctx, linkSQL+` `+where+` ORDER BY a.name, l.a_port`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LinkRow{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (f *feature) listLinks(w http.ResponseWriter, r *http.Request) {
	where, args := "WHERE true", []any{}
	if ci := r.URL.Query().Get("ci"); ci != "" {
		args = append(args, ci)
		where += ` AND (l.a_ci::text=$1 OR l.b_ci::text=$1)`
	}
	if r.URL.Query().Get("conflicts") == "1" {
		where += ` AND l.conflict <> ''`
	}
	l, err := f.links(r.Context(), where, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, l)
}

func (f *feature) createLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		A     string `json:"a_ci"`
		APort string `json:"a_port"`
		B     string `json:"b_ci"`
		BPort string `json:"b_port"`
		Note  string `json:"note"`
		// Amont choisi : a_ci ou b_ci. Vide : déduit.
		Upstream string `json:"upstream_ci"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.A == "" || in.B == "" || in.A == in.B {
		core.Fail(w, r, core.ErrBadRequest("Choisissez deux CI différents"))
		return
	}
	if in.Upstream != "" && in.Upstream != in.A && in.Upstream != in.B {
		core.Fail(w, r, core.ErrBadRequest("L'amont est l'un des deux CI reliés"))
		return
	}
	l := canon(in.A, strings.TrimSpace(in.APort), in.B, strings.TrimSpace(in.BPort), "manual")
	// canon a pu échanger les extrémités : le côté se lit après.
	side := ""
	switch in.Upstream {
	case "":
	case l.A:
		side = "a"
	default:
		side = "b"
	}
	ctx := r.Context()
	var id string
	err := f.d.DB.QueryRow(ctx, `INSERT INTO topo_links(a_ci, a_port, b_ci, b_port, kind, manual, note, created_by, up_side) VALUES ($1,$2,$3,$4,'manual',true,$5,$6,$7)
		ON CONFLICT (a_ci, a_port, b_ci, b_port) DO UPDATE SET manual=true, hidden=false, note=EXCLUDED.note,
			up_side=CASE WHEN EXCLUDED.up_side='' THEN topo_links.up_side ELSE EXCLUDED.up_side END RETURNING id::text`,
		l.A, l.APort, l.B, l.BPort, strings.TrimSpace(in.Note), core.ActorFrom(ctx).Username, side).Scan(&id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.link_create", l.A+" ↔ "+l.B, "", map[string]any{"a_port": l.APort, "b_port": l.BPort, "up_side": side})
	go func() { _ = f.rebuild(context.WithoutCancel(ctx)) }()
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) updateLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hidden *bool   `json:"hidden"`
		Note   *string `json:"note"`
		UpSide *string `json:"up_side"` // amont : source (a) | target (b)
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.UpSide != nil && *in.UpSide != "source" && *in.UpSide != "target" {
		core.Fail(w, r, core.ErrBadRequest("Amont invalide : source ou target"))
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if in.Hidden != nil {
		if _, err := f.d.DB.Exec(ctx, `UPDATE topo_links SET hidden=$2 WHERE id::text=$1`, id, *in.Hidden); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if in.Note != nil {
		if _, err := f.d.DB.Exec(ctx, `UPDATE topo_links SET note=$2 WHERE id::text=$1`, id, strings.TrimSpace(*in.Note)); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if in.UpSide != nil {
		tag, err := f.d.DB.Exec(ctx, `UPDATE topo_links SET up_side=$2 WHERE id::text=$1`, id, map[string]string{"source": "a", "target": "b"}[*in.UpSide])
		if err == nil && tag.RowsAffected() == 0 {
			err = core.ErrNotFound("Lien introuvable")
		}
		if err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	_ = f.d.Audit.Record(ctx, "topology.link_update", id, "", in)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) deleteLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var manual bool
	if err := f.d.DB.QueryRow(ctx, `SELECT manual FROM topo_links WHERE id::text=$1`, id).Scan(&manual); err != nil {
		core.Fail(w, r, core.ErrNotFound("Lien introuvable"))
		return
	}
	if !manual {
		core.Fail(w, r, core.ErrConflict("Un lien déduit de la collecte se masque, il ne se supprime pas"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM topo_links WHERE id::text=$1`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "topology.link_delete", id, "", nil)
	core.OK(w, map[string]any{"ok": true})
}

// where : sur quel port est branché un CI, une MAC ou une IP ?
func (f *feature) where(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		core.Fail(w, r, core.ErrBadRequest("Indiquez une MAC, une IP ou un CI"))
		return
	}
	macs := []string{}
	if m := normMAC(q); m != "" {
		macs = append(macs, m)
	} else {
		rows, err := f.d.DB.Query(ctx, `SELECT unnest(macs) FROM cis WHERE id::text=$1 OR ip=$1 OR lower(name)=lower($1)
			UNION SELECT mac FROM topo_arp WHERE ip=$1`, q)
		if err == nil {
			for rows.Next() {
				var m string
				if rows.Scan(&m) == nil {
					macs = append(macs, m)
				}
			}
			rows.Close()
		}
	}
	out := []map[string]any{}
	if len(macs) > 0 {
		rows, err := f.d.DB.Query(ctx, `SELECT x.mac, x.vlan, c.id::text, c.name, p.name, p.is_uplink, p.mac_count, x.last_seen
			FROM topo_fdb x JOIN cis c ON c.id=x.ci_id LEFT JOIN topo_ports p ON p.ci_id=x.ci_id AND p.if_index=x.if_index
			WHERE x.mac = ANY($1) ORDER BY p.is_uplink, p.mac_count`, macs)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		for rows.Next() {
			var mac, ci, name string
			var vlan int
			var port *string
			var uplink *bool
			var count *int
			var seen time.Time
			if rows.Scan(&mac, &vlan, &ci, &name, &port, &uplink, &count, &seen) == nil {
				out = append(out, map[string]any{"mac": mac, "vlan": vlan, "switch_id": ci, "switch": name, "port": port, "is_uplink": uplink,
					"mac_count": count, "last_seen": seen})
			}
		}
		rows.Close()
	}
	core.OK(w, map[string]any{"macs": macs, "locations": out})
}
