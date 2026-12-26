package cmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
)

// Numéros de série génériques renvoyés par certains BIOS : jamais utilisés comme clé.
var genericSerials = []string{"", "0", "none", "default string", "to be filled by o.e.m.", "system serial number", "not specified",
	"not applicable", "123456789", "0123456789", "chassis serial number", "invalid"}

func usableSerial(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return !slices.Contains(genericSerials, s) && !strings.HasPrefix(s, "vmware-") && len(s) >= 4
}

// NormMAC normalise une adresse MAC (minuscules, deux-points) ; "" si invalide.
func NormMAC(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	m = strings.NewReplacer("-", "", ":", "", ".", "", " ", "").Replace(m)
	if len(m) != 12 || m == "000000000000" || m == "ffffffffffff" {
		return ""
	}
	for _, c := range m {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return ""
		}
	}
	var b strings.Builder
	for i := 0; i < 12; i += 2 {
		if i > 0 {
			b.WriteByte(':')
		}
		b.WriteString(m[i : i+2])
	}
	return b.String()
}

// autoValues : valeurs proposées par une source automatique.
type autoValues struct {
	source  string // auto:inventaire | auto:decouverte | auto:snmp
	fields  map[string]string
	attrs   map[string]any
	macs    []string
	siteID  *string
	key     string
	suggest string
}

// MachineCI retourne le CI de la machine (créé au besoin).
func (s *Service) MachineCI(ctx context.Context, machineID string) (string, error) {
	var id string
	err := s.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE machine_id::text=$1`, machineID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !core.IsNoRows(err) {
		return "", err
	}
	f := &feature{d: s.d, svc: s}
	return f.syncMachine(ctx, machineID)
}

// CIsOfMachines retourne les CI des machines (créés au besoin).
func (s *Service) CIsOfMachines(ctx context.Context, machineIDs []string) ([]string, error) {
	out := []string{}
	for _, m := range machineIDs {
		id, err := s.MachineCI(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func classForMachine(os, osName string) string {
	switch {
	case os == "windows" && strings.Contains(strings.ToLower(osName), "server"):
		return "server"
	case os == "linux":
		return "server"
	default:
		return "workstation"
	}
}

// syncMachine rapproche une machine inventoriée de son CI (création si besoin).
func (f *feature) syncMachine(ctx context.Context, machineID string) (string, error) {
	var hostname, os, osName, osVersion, ip, logged, key string
	var siteID *string
	var revoked bool
	var raw []byte
	err := f.d.DB.QueryRow(ctx, `SELECT m.hostname, m.os, m.os_name, m.os_version, m.ip, m.logged_user, coalesce(m.machine_key,''), g.site_id::text, m.revoked, i.data
		FROM machines m LEFT JOIN groups g ON g.id=m.group_id LEFT JOIN inventory i ON i.machine_id=m.id WHERE m.id::text=$1`, machineID).
		Scan(&hostname, &os, &osName, &osVersion, &ip, &logged, &key, &siteID, &revoked, &raw)
	if err != nil {
		if core.IsNoRows(err) {
			return "", core.ErrNotFound("Machine introuvable")
		}
		return "", err
	}
	var inv proto.Inventory
	if raw != nil {
		_ = json.Unmarshal(raw, &inv)
	}
	av := autoValues{source: "auto:inventaire", fields: map[string]string{"name": hostname, "ip": ip}, attrs: map[string]any{}, siteID: siteID, key: key}
	if inv.Hardware.Manufacturer != "" {
		av.fields["manufacturer"] = strings.TrimSpace(inv.Hardware.Manufacturer)
	}
	if inv.Hardware.Model != "" {
		av.fields["model"] = strings.TrimSpace(inv.Hardware.Model)
	}
	if usableSerial(inv.Hardware.Serial) {
		av.fields["serial"] = strings.TrimSpace(inv.Hardware.Serial)
	}
	if inv.Hardware.CPUModel != "" {
		av.attrs["cpu"] = strings.TrimSpace(inv.Hardware.CPUModel)
	}
	if inv.Hardware.MemoryBytes > 0 {
		av.attrs["memory_gb"] = math.Round(float64(inv.Hardware.MemoryBytes)/(1<<30)*10) / 10
	}
	if osName != "" {
		av.attrs["os"] = strings.TrimSpace(osName + " " + osVersion)
	}
	if inv.Hardware.BIOS != "" {
		av.attrs["bios"] = strings.TrimSpace(inv.Hardware.BIOS)
	}
	av.attrs["virtual"] = inv.Hardware.IsVirtual
	for _, n := range inv.Network {
		if m := NormMAC(n.MAC); m != "" && !slices.Contains(av.macs, m) {
			av.macs = append(av.macs, m)
		}
	}
	slices.Sort(av.macs)
	if logged != "" {
		av.suggest = logged
	} else if len(inv.LoggedUsers) > 0 {
		av.suggest = inv.LoggedUsers[0]
	}

	// Rapprochement : machine, UUID agent, numéro de série, MAC.
	var ciID string
	err = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE machine_id::text=$1`, machineID).Scan(&ciID)
	if core.IsNoRows(err) && key != "" {
		err = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE machine_key=$1 AND machine_id IS NULL ORDER BY created_at LIMIT 1`, key).Scan(&ciID)
	}
	candidates := []string{}
	if core.IsNoRows(err) {
		q := `SELECT id::text FROM cis WHERE machine_id IS NULL AND status <> 'retired' AND class_id IN ('workstation','server') AND (
			(lower(serial) = lower($1) AND $1 <> '') OR (macs && $2::text[]))`
		rows, qerr := f.d.DB.Query(ctx, q, av.fields["serial"], core.NonNil(av.macs))
		if qerr != nil {
			return "", qerr
		}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				candidates = append(candidates, id)
			}
		}
		rows.Close()
		if len(candidates) == 1 {
			ciID, err = candidates[0], nil
		}
	}
	if err != nil && !core.IsNoRows(err) {
		return "", err
	}
	created := false
	if ciID == "" {
		cls := classForMachine(os, osName)
		err = f.d.DB.QueryRow(ctx, `INSERT INTO cis(class_id, name, status, machine_id) VALUES ($1,$2,'in_service',$3) RETURNING id::text`,
			cls, hostname, machineID).Scan(&ciID)
		if err != nil {
			return "", err
		}
		created = true
		_ = addHistory(ctx, f.d.DB, ciID, "create", "", "", hostname, av.source)
		for _, c := range candidates { // plusieurs candidats : doublons possibles à traiter
			f.flagDuplicate(ctx, ciID, c, "Même numéro de série ou adresse MAC qu'un CI saisi à la main")
		}
	} else {
		_, _ = f.d.DB.Exec(ctx, `UPDATE cis SET machine_id=$2 WHERE id=$1 AND machine_id IS NULL`, ciID, machineID)
	}
	if err := f.apply(ctx, ciID, av, created); err != nil {
		return "", err
	}
	// Un CI commandé ou en stock passe « en service » à l'arrivée de l'agent.
	if tag, _ := f.d.DB.Exec(ctx, `UPDATE cis SET status='in_service' WHERE id=$1 AND status IN ('ordered','stock')`, ciID); tag.RowsAffected() > 0 {
		_ = addHistory(ctx, f.d.DB, ciID, "status", "status", "stock", "in_service", av.source)
	}
	return ciID, nil
}

// apply écrit les valeurs automatiques en respectant les champs manuels.
func (f *feature) apply(ctx context.Context, ciID string, av autoValues, created bool) error {
	return pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var classID, name, manufacturer, model, serial, ip, key, suggested string
		var macs []string
		var siteID *string
		var attrsRaw, srcRaw []byte
		var toCheck bool
		var owner *string
		if err := tx.QueryRow(ctx, `SELECT class_id, name, manufacturer, model, serial, ip, machine_key, suggested_user, macs, site_id::text, attrs, sources, to_check, owner_contact_id::text
			FROM cis WHERE id=$1 FOR UPDATE`, ciID).Scan(&classID, &name, &manufacturer, &model, &serial, &ip, &key, &suggested, &macs, &siteID, &attrsRaw, &srcRaw, &toCheck, &owner); err != nil {
			return err
		}
		attrs := map[string]any{}
		sources := map[string]string{}
		_ = json.Unmarshal(attrsRaw, &attrs)
		_ = json.Unmarshal(srcRaw, &sources)
		var classFields []Field
		var fraw []byte
		if err := tx.QueryRow(ctx, `SELECT fields FROM cmdb_classes WHERE id=$1`, classID).Scan(&fraw); err == nil {
			_ = json.Unmarshal(fraw, &classFields)
		}
		known := map[string]bool{}
		for _, fl := range classFields {
			known[fl.Key] = true
		}
		writable := func(field string) bool { return sources[field] != "manuel" }
		sets := []string{}
		args := []any{ciID}
		set := func(col string, v any) {
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
		}
		hist := func(field, oldV, newV string) {
			if !created {
				_ = addHistory(ctx, tx, ciID, "sync", field, oldV, newV, av.source)
			}
		}
		cur := map[string]string{"name": name, "manufacturer": manufacturer, "model": model, "serial": serial, "ip": ip}
		for field, v := range av.fields {
			if v == "" || !writable(field) {
				continue
			}
			if cur[field] != v {
				set(field, v)
				hist(field, cur[field], v)
			}
			sources[field] = av.source
		}
		if len(av.macs) > 0 && writable("macs") {
			merged := append([]string{}, av.macs...)
			if av.source != "auto:inventaire" { // la découverte complète, l'inventaire fait foi
				for _, m := range macs {
					if !slices.Contains(merged, m) {
						merged = append(merged, m)
					}
				}
				slices.Sort(merged)
			}
			if strings.Join(merged, ",") != strings.Join(macs, ",") {
				set("macs", merged)
			}
			sources["macs"] = av.source
		}
		if av.siteID != nil && writable("site_id") {
			if siteID == nil || *siteID != *av.siteID {
				set("site_id", *av.siteID)
				hist("site_id", ptrStr(siteID), *av.siteID)
			}
			sources["site_id"] = av.source
		}
		if av.key != "" && av.key != key {
			set("machine_key", av.key)
		}
		if av.suggest != "" && av.suggest != suggested && owner == nil {
			set("suggested_user", av.suggest)
		}
		attrsChanged := false
		for k, v := range av.attrs {
			if !known[k] || !writable("attrs."+k) {
				continue
			}
			if asText(attrs[k]) != asText(v) {
				hist("attrs."+k, asText(attrs[k]), asText(v))
				attrs[k] = v
				attrsChanged = true
			}
			sources["attrs."+k] = av.source
		}
		if attrsChanged {
			raw, _ := json.Marshal(attrs)
			set("attrs", raw)
		}
		if toCheck {
			set("to_check", false)
			hist("to_check", "oui", "non")
		}
		changed := len(sets) > 0
		src, _ := json.Marshal(sources)
		set("sources", src)
		set("last_auto_at", time.Now())
		if changed {
			sets = append(sets, "updated_at=now()")
		}
		_, err := tx.Exec(ctx, `UPDATE cis SET `+strings.Join(sets, ", ")+` WHERE id=$1`, args...)
		return err
	})
}

func ptrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---------- Équipements découverts ----------

type snmpLite struct {
	SysDescr string `json:"sys_descr"`
	SysName  string `json:"sys_name"`
}

// DeviceClass : classe et type CMDB d'un équipement découvert, dans les mots de
// la CMDB. Classe vide : équipement non identifié.
func DeviceClass(typ, descr string) (string, string) {
	d := strings.ToLower(descr)
	switch typ {
	case "printer":
		return "peripheral", "imprimante"
	case "nas":
		return "server", "NAS"
	case "network":
		switch {
		case strings.Contains(d, "firewall") || strings.Contains(d, "pfsense") || strings.Contains(d, "fortigate") || strings.Contains(d, "opnsense"):
			return "network", "pare-feu"
		case strings.Contains(d, "router") || strings.Contains(d, "routeros") || strings.Contains(d, "edgeos"):
			return "network", "routeur"
		case strings.Contains(d, "access point") || strings.Contains(d, "unifi ap") || strings.Contains(d, "wireless"):
			return "network", "borne Wi-Fi"
		default:
			return "network", "switch"
		}
	case "windows", "macos":
		return "workstation", ""
	case "linux":
		return "server", ""
	}
	return "", ""
}

func (f *feature) syncDevices(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `SELECT d.id::text, host(d.ip), d.mac, d.hostname, d.netbios, d.device_type, d.machine_id::text, d.snmp FROM discovered_devices d`)
	if err != nil {
		f.d.Log.Warn("cmdb : lecture des équipements découverts", "err", err)
		return
	}
	type dev struct {
		id, ip, mac, host, netbios, typ string
		machine                         *string
		snmp                            []byte
	}
	var list []dev
	for rows.Next() {
		var d dev
		if rows.Scan(&d.id, &d.ip, &d.mac, &d.host, &d.netbios, &d.typ, &d.machine, &d.snmp) == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		mac := NormMAC(d.mac)
		if d.machine != nil {
			// Machine avec agent : le CI de la machine porte aussi l'équipement découvert.
			if ciID, err := f.svc.MachineCI(ctx, *d.machine); err == nil {
				_, _ = f.d.DB.Exec(ctx, `UPDATE cis SET device_id=$2 WHERE id=$1 AND device_id IS NULL
					AND NOT EXISTS (SELECT 1 FROM cis WHERE device_id=$2)`, ciID, d.id)
				if mac != "" {
					_, _ = f.d.DB.Exec(ctx, `UPDATE cis SET macs = array_append(macs, $2) WHERE id=$1 AND NOT ($2 = ANY(macs))`, ciID, mac)
				}
			}
			continue
		}
		var sn snmpLite
		if d.snmp != nil {
			_ = json.Unmarshal(d.snmp, &sn)
		}
		var ciID string
		err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE device_id::text=$1`, d.id).Scan(&ciID)
		if core.IsNoRows(err) && mac != "" {
			err = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE device_id IS NULL AND machine_id IS NULL AND $1 = ANY(macs) LIMIT 1`, mac).Scan(&ciID)
		}
		if core.IsNoRows(err) {
			err = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE device_id IS NULL AND machine_id IS NULL AND ip=$1 AND status<>'retired'
				AND class_id IN ('network','peripheral','workstation','server') LIMIT 1`, d.ip).Scan(&ciID)
		}
		name := firstNonEmpty(d.host, d.netbios, sn.SysName, d.ip)
		if err != nil {
			// 1.5.1 : la CMDB ne contient que le parc (machines avec agent) et les
			// ajouts manuels. Un équipement découvert sans CI correspondant n'en
			// crée plus : « Ajouter à la CMDB » depuis la page Découverte.
			continue
		} else {
			_, _ = f.d.DB.Exec(ctx, `UPDATE cis SET device_id=$2 WHERE id=$1 AND device_id IS NULL`, ciID, d.id)
		}
		source := "auto:decouverte"
		if d.snmp != nil {
			source = "auto:snmp"
		}
		av := autoValues{source: source, fields: map[string]string{"name": name, "ip": d.ip}, attrs: map[string]any{}}
		if mac != "" {
			av.macs = []string{mac}
		}
		_ = f.apply(ctx, ciID, av, false)
	}
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

// syncAll : rattrapage périodique (machines sans CI ou inventaire plus récent,
// équipements découverts, absences, doublons).
func (f *feature) syncAll(ctx context.Context) {
	st := f.settings(ctx)
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text FROM machines m LEFT JOIN cis c ON c.machine_id=m.id LEFT JOIN inventory i ON i.machine_id=m.id
		WHERE NOT m.revoked AND (c.id IS NULL OR c.last_auto_at IS NULL OR i.updated_at > c.last_auto_at)`)
	if err != nil {
		f.d.Log.Warn("cmdb : synchronisation", "err", err)
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if _, err := f.syncMachine(ctx, id); err != nil {
			f.d.Log.Warn("cmdb : synchronisation de la machine", "machine", id, "err", err)
		}
	}
	f.syncDevices(ctx)

	// Machines absentes (ou supprimées) depuis N jours : « à vérifier », jamais retirées automatiquement.
	_, _ = f.d.DB.Exec(ctx, `
		WITH upd AS (
			UPDATE cis c SET to_check=true, updated_at=now()
			WHERE NOT c.to_check AND c.status IN ('in_service','maintenance') AND (
			   (c.machine_id IS NOT NULL AND EXISTS (SELECT 1 FROM machines m WHERE m.id=c.machine_id
			        AND (m.revoked OR coalesce(m.last_seen, m.enrolled_at) < now() - make_interval(days => $1))))
			OR (c.machine_id IS NULL AND c.sources->>'name' = 'auto:inventaire')
			OR (c.device_id IS NOT NULL AND c.machine_id IS NULL AND EXISTS (SELECT 1 FROM discovered_devices d WHERE d.id=c.device_id
			        AND d.last_seen < now() - make_interval(days => $1)))
			) RETURNING c.id)
		INSERT INTO ci_history(ci_id, action, field, old_value, new_value, source)
		SELECT id, 'sync', 'to_check', 'non', 'oui', 'auto:inventaire' FROM upd`, st.MissingDays)
	f.detectDuplicates(ctx)
}

func (f *feature) flagDuplicate(ctx context.Context, a, b, reason string) {
	if a > b {
		a, b = b, a
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO ci_duplicates(ci_a, ci_b, reason) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, a, b, reason)
}

func (f *feature) detectDuplicates(ctx context.Context) {
	rows, err := f.d.DB.Query(ctx, `
		SELECT a.id::text, b.id::text, 'Même numéro de série : '||a.serial FROM cis a JOIN cis b ON lower(a.serial)=lower(b.serial) AND a.id < b.id
		 WHERE a.serial <> '' AND a.status <> 'retired' AND b.status <> 'retired' AND a.class_id NOT IN ('license','contract','software')
		UNION
		SELECT a.id::text, b.id::text, 'Adresse MAC commune' FROM cis a JOIN cis b ON a.macs && b.macs AND a.id < b.id
		 WHERE a.status <> 'retired' AND b.status <> 'retired' AND NOT (a.machine_id IS NOT NULL AND a.device_id IS NOT NULL AND a.device_id = b.device_id)`)
	if err != nil {
		return
	}
	type pair struct{ a, b, reason string }
	var list []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.a, &p.b, &p.reason) == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for _, p := range list {
		f.flagDuplicate(ctx, p.a, p.b, p.reason)
	}
}

// ---------- Doublons ----------

func (f *feature) listDuplicates(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT d.id::text, d.reason, d.created_at,
		a.id::text, a.number, a.name, a.class_id, a.serial, a.machine_id IS NOT NULL, a.status,
		b.id::text, b.number, b.name, b.class_id, b.serial, b.machine_id IS NOT NULL, b.status
		FROM ci_duplicates d JOIN cis a ON a.id=d.ci_a JOIN cis b ON b.id=d.ci_b WHERE d.state='open' ORDER BY d.created_at DESC`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, reason string
		var ts time.Time
		var a, b struct {
			id, name, class, serial, status string
			n                               int64
			machine                         bool
		}
		if rows.Scan(&id, &reason, &ts, &a.id, &a.n, &a.name, &a.class, &a.serial, &a.machine, &a.status,
			&b.id, &b.n, &b.name, &b.class, &b.serial, &b.machine, &b.status) != nil {
			continue
		}
		side := func(x struct {
			id, name, class, serial, status string
			n                               int64
			machine                         bool
		}) map[string]any {
			return map[string]any{"id": x.id, "ref": Ref(x.n), "name": x.name, "class_id": x.class, "serial": x.serial, "has_machine": x.machine, "status": x.status}
		}
		out = append(out, map[string]any{"id": id, "reason": reason, "created_at": ts, "a": side(a), "b": side(b)})
	}
	core.OK(w, out)
}

func (f *feature) ignoreDuplicate(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE ci_duplicates SET state='ignored' WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// mergeDuplicate : le CI conservé reprend relations, tickets et contacts ; l'autre est retiré.
func (f *feature) mergeDuplicate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep string `json:"keep"` // id du CI conservé
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	var a, b string
	if err := f.d.DB.QueryRow(ctx, `SELECT ci_a::text, ci_b::text FROM ci_duplicates WHERE id::text=$1 AND state='open'`, chi.URLParam(r, "id")).Scan(&a, &b); err != nil {
		core.Fail(w, r, err)
		return
	}
	keep, drop := a, b
	if in.Keep == b {
		keep, drop = b, a
	} else if in.Keep != a {
		core.Fail(w, r, core.ErrBadRequest("CI à conserver invalide"))
		return
	}
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		var dropMachine, dropDevice *string
		var dropRef int64
		if err := tx.QueryRow(ctx, `SELECT machine_id::text, device_id::text, number FROM cis WHERE id=$1`, drop).Scan(&dropMachine, &dropDevice, &dropRef); err != nil {
			return err
		}
		stmts := []string{
			`UPDATE ci_relations SET source_id=$1 WHERE source_id=$2 AND target_id<>$1 AND NOT EXISTS (SELECT 1 FROM ci_relations x WHERE x.type=ci_relations.type AND x.source_id=$1 AND x.target_id=ci_relations.target_id AND x.source_port=ci_relations.source_port AND x.target_port=ci_relations.target_port)`,
			`UPDATE ci_relations SET target_id=$1 WHERE target_id=$2 AND source_id<>$1 AND NOT EXISTS (SELECT 1 FROM ci_relations x WHERE x.type=ci_relations.type AND x.target_id=$1 AND x.source_id=ci_relations.source_id AND x.source_port=ci_relations.source_port AND x.target_port=ci_relations.target_port)`,
			// $1 doit figurer dans chaque requête : sans lui, PostgreSQL refuse le paramètre.
			`DELETE FROM ci_relations WHERE (source_id=$2 OR target_id=$2) AND $1::uuid <> $2`,
			`INSERT INTO ticket_cis(ticket_id, ci_id) SELECT ticket_id, $1 FROM ticket_cis WHERE ci_id=$2 ON CONFLICT DO NOTHING`,
			`INSERT INTO ci_contacts(ci_id, contact_id) SELECT $1, contact_id FROM ci_contacts WHERE ci_id=$2 ON CONFLICT DO NOTHING`,
			// Les champs vides du CI conservé sont complétés.
			`UPDATE cis k SET serial = CASE WHEN k.serial='' THEN d.serial ELSE k.serial END,
				asset_tag = CASE WHEN k.asset_tag='' THEN d.asset_tag ELSE k.asset_tag END,
				owner_contact_id = coalesce(k.owner_contact_id, d.owner_contact_id),
				site_id = coalesce(k.site_id, d.site_id),
				macs = ARRAY(SELECT DISTINCT unnest(k.macs || d.macs)),
				attrs = d.attrs || k.attrs, updated_at=now()
			  FROM cis d WHERE k.id=$1 AND d.id=$2`,
			`UPDATE cis SET status='retired', machine_id=NULL, device_id=NULL, macs='{}', description = trim(description || E'\nFusionné dans ' || (SELECT 'CI-'||lpad(number::text,6,'0') FROM cis WHERE id=$1)) WHERE id=$2`,
		}
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s, keep, drop); err != nil {
				return err
			}
		}
		if err := dropReversed(ctx, tx, keep); err != nil {
			return err
		}
		if dropMachine != nil {
			if _, err := tx.Exec(ctx, `UPDATE cis SET machine_id=$2 WHERE id=$1 AND machine_id IS NULL`, keep, *dropMachine); err != nil {
				return err
			}
		}
		if dropDevice != nil {
			if _, err := tx.Exec(ctx, `UPDATE cis SET device_id=$2 WHERE id=$1 AND device_id IS NULL`, keep, *dropDevice); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ci_duplicates SET state='merged' WHERE (ci_a=$1 AND ci_b=$2) OR (ci_a=$2 AND ci_b=$1)`, keep, drop); err != nil {
			return err
		}
		if err := addHistory(ctx, tx, keep, "merge", "", Ref(dropRef), "fusionné", "manuel"); err != nil {
			return err
		}
		return addHistory(ctx, tx, drop, "merge", "status", "", "retiré (fusion)", "manuel")
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.ci_merge", keep, "", map[string]string{"kept": keep, "retired": drop}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true, "kept": keep})
}

// ---------- Ajout manuel d'un équipement découvert (1.5.1) ----------

// deviceCIs : CI rattachés aux équipements découverts (pour la page Découverte).
func (f *feature) deviceCIs(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT device_id::text, id::text, number, name FROM cis WHERE device_id IS NOT NULL`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var dev, id, name string
		var n int64
		if rows.Scan(&dev, &id, &n, &name) == nil {
			out = append(out, map[string]any{"device_id": dev, "ci_id": id, "ref": Ref(n), "name": name})
		}
	}
	core.OK(w, out)
}

// addDevice crée le CI d'un équipement découvert, à la demande d'un opérateur.
func (f *feature) addDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID   string  `json:"device_id"`
		ClassID    string  `json:"class_id"`
		DeviceType *string `json:"device_type"` // absent : type deviné ; vide : sans type
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	var ip, mac, host, netbios, typ string
	var machine *string
	var snmpRaw []byte
	err := f.d.DB.QueryRow(ctx, `SELECT host(ip), mac, hostname, netbios, device_type, machine_id::text, snmp FROM discovered_devices WHERE id::text=$1`, in.DeviceID).
		Scan(&ip, &mac, &host, &netbios, &typ, &machine, &snmpRaw)
	if core.IsNoRows(err) {
		core.Fail(w, r, core.ErrNotFound("Équipement découvert introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if machine != nil {
		core.Fail(w, r, core.ErrConflict("Cet équipement a un agent : son CI est créé avec la machine"))
		return
	}
	var existing string
	if err := f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE device_id::text=$1`, in.DeviceID).Scan(&existing); err == nil {
		core.Fail(w, r, core.ErrConflict("Cet équipement est déjà dans la CMDB"))
		return
	}
	var sn snmpLite
	if snmpRaw != nil {
		_ = json.Unmarshal(snmpRaw, &sn)
	}
	cls, devType := DeviceClass(typ, sn.SysDescr)
	if cls == "" {
		cls, devType = "peripheral", "autre"
	}
	if in.ClassID != "" {
		cls = in.ClassID
	}
	classes, err := f.loadClasses(ctx)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cl, ok := classes[cls]
	if !ok {
		core.Fail(w, r, core.ErrBadRequest("Classe inconnue"))
		return
	}
	attrs := map[string]any{}
	if in.DeviceType != nil {
		if *in.DeviceType != "" {
			attrs["device_type"] = *in.DeviceType
		}
		if err := checkAttrs(cl, attrs, false, nil); err != nil {
			core.Fail(w, r, err)
			return
		}
	} else if devType != "" {
		// Le type deviné ne vaut que si la classe choisie le propose.
		attrs, _ = inheritAttrs(cl, map[string]any{"device_type": devType})
	}
	if cls == "network" && snmpRaw != nil {
		attrs["managed"] = true
	}
	name := firstNonEmpty(host, netbios, sn.SysName, ip)
	raw, _ := json.Marshal(attrs)
	var ciID string
	if err := f.d.DB.QueryRow(ctx, `INSERT INTO cis(class_id, name, status, device_id, attrs, sources) VALUES ($1,$2,'in_service',$3,$4,'{}') RETURNING id::text`,
		cls, name, in.DeviceID, raw).Scan(&ciID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = addHistory(ctx, f.d.DB, ciID, "create", "", "", name, "manuel")
	source := "auto:decouverte"
	if snmpRaw != nil {
		source = "auto:snmp"
	}
	av := autoValues{source: source, fields: map[string]string{"name": name, "ip": ip}, attrs: map[string]any{}}
	if m := NormMAC(mac); m != "" {
		av.macs = []string{m}
	}
	if err := f.apply(ctx, ciID, av, true); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.ci_create", name, "", map[string]any{"ci": ciID, "device": in.DeviceID, "ip": ip}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": ciID})
}
