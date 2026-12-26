// Package discovery (lot L9) : découverte réseau sans agent, collecte SNMP
// v2c/v3, identifiants chiffrés et déploiement de l'agent par WinRM ou SSH.
package discovery

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/go-chi/chi/v5"
	"github.com/masterzen/winrm"
	"golang.org/x/crypto/ssh"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "discovery", Order: 40, Register: register})
}

type feature struct {
	d       *deps.Deps
	running sync.Map // scan en cours (un seul à la fois par plage)
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("discovery.read"))
		r.Get("/api/discovery/scans", f.listScans)
		r.Get("/api/discovery/devices", f.listDevices)
		r.Get("/api/discovery/devices/{id}", f.getDevice)
		r.Get("/api/discovery/pushes", f.listPushes)
		r.Get("/api/credentials", f.listCredentials)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("discovery.run"))
		r.Post("/api/discovery/scans", f.startScan)
		r.Post("/api/discovery/devices/{id}/snmp", f.snmpRefresh)
		r.Delete("/api/discovery/devices/{id}", f.deleteDevice)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("agents.enroll"))
		r.Post("/api/discovery/devices/{id}/push", f.push)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("credentials.write"))
		r.Post("/api/credentials", f.saveCredential)
		r.Put("/api/credentials/{id}", f.saveCredential)
		r.Delete("/api/credentials/{id}", f.deleteCredential)
	})
}

// ---------- Identifiants ----------

// Credential : identifiant (le secret n'est jamais renvoyé).
type Credential struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Username  string    `json:"username"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type credSecret struct {
	Password   string    `json:"password,omitempty"`
	PrivateKey string    `json:"private_key,omitempty"`
	SNMP       *SNMPCred `json:"snmp,omitempty"`
	UseHTTPS   bool      `json:"use_https,omitempty"`
}

func (f *feature) listCredentials(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, name, kind, username, created_by, created_at FROM credentials ORDER BY name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Credential{}
	for rows.Next() {
		var c Credential
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Username, &c.CreatedBy, &c.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	core.OK(w, out)
}

func (f *feature) saveCredential(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name       string    `json:"name"`
		Kind       string    `json:"kind"`
		Username   string    `json:"username"`
		Password   string    `json:"password"`
		PrivateKey string    `json:"private_key"`
		SNMP       *SNMPCred `json:"snmp"`
		UseHTTPS   bool      `json:"use_https"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	switch in.Kind {
	case "windows", "ssh":
		if in.Username == "" {
			core.Fail(w, r, core.ErrBadRequest("Nom d'utilisateur obligatoire"))
			return
		}
	case "snmp":
		if in.SNMP == nil {
			core.Fail(w, r, core.ErrBadRequest("Paramètres SNMP obligatoires"))
			return
		}
	default:
		core.Fail(w, r, core.ErrBadRequest("Type invalide (windows, ssh, snmp)"))
		return
	}
	id := chi.URLParam(r, "id")
	sec := credSecret{Password: in.Password, PrivateKey: in.PrivateKey, SNMP: in.SNMP, UseHTTPS: in.UseHTTPS}
	if id != "" && in.Password == "" && in.PrivateKey == "" && in.SNMP == nil {
		// Modification sans nouveau secret : on conserve l'ancien.
		var old []byte
		if err := f.d.DB.QueryRow(r.Context(), `SELECT secret_enc FROM credentials WHERE id=$1`, id).Scan(&old); err != nil {
			core.Fail(w, r, err)
			return
		}
		_ = f.d.Secrets.OpenJSON(old, &sec)
		sec.UseHTTPS = in.UseHTTPS
	}
	enc, err := f.d.Secrets.SealJSON(sec)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO credentials(name, kind, username, secret_enc, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			in.Name, in.Kind, in.Username, enc, p.Username).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE credentials SET name=$2, kind=$3, username=$4, secret_enc=$5 WHERE id=$1`, id, in.Name, in.Kind, in.Username, enc)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "credential.save", in.Name, "", map[string]any{"id": id, "kind": in.Kind, "username": in.Username}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteCredential(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM credentials WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "credential.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) loadCredential(ctx context.Context, id string) (Credential, credSecret, error) {
	var c Credential
	var enc []byte
	var sec credSecret
	err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, kind, username, secret_enc FROM credentials WHERE id::text=$1`, id).Scan(&c.ID, &c.Name, &c.Kind, &c.Username, &enc)
	if err != nil {
		return c, sec, err
	}
	return c, sec, f.d.Secrets.OpenJSON(enc, &sec)
}

// ---------- Scans ----------

type scanView struct {
	ID         string     `json:"id"`
	CIDR       string     `json:"cidr"`
	Status     string     `json:"status"`
	Progress   int        `json:"progress"`
	Found      int        `json:"found"`
	CreatedBy  string     `json:"created_by"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      string     `json:"error"`
}

func (f *feature) listScans(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, cidr, status, progress, found, created_by, started_at, finished_at, error FROM discovery_scans ORDER BY started_at DESC LIMIT 50`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []scanView{}
	for rows.Next() {
		var s scanView
		if err := rows.Scan(&s.ID, &s.CIDR, &s.Status, &s.Progress, &s.Found, &s.CreatedBy, &s.StartedAt, &s.FinishedAt, &s.Error); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	core.OK(w, out)
}

func (f *feature) startScan(w http.ResponseWriter, r *http.Request) {
	if !rbac.From(r.Context()).Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("La découverte réseau est réservée aux comptes sans restriction de groupe"))
		return
	}
	var in struct {
		CIDR             string  `json:"cidr"`
		SNMPCredentialID *string `json:"snmp_credential_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	hosts, err := Hosts(in.CIDR)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	var snmp *SNMPCred
	if in.SNMPCredentialID != nil && *in.SNMPCredentialID != "" {
		c, sec, err := f.loadCredential(r.Context(), *in.SNMPCredentialID)
		if err != nil || c.Kind != "snmp" {
			core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP invalide"))
			return
		}
		snmp = sec.SNMP
	} else {
		in.SNMPCredentialID = nil
	}
	if _, busy := f.running.LoadOrStore(in.CIDR, true); busy {
		core.Fail(w, r, core.ErrConflict("Un scan de cette plage est déjà en cours"))
		return
	}
	var id string
	if err := f.d.DB.QueryRow(r.Context(), `INSERT INTO discovery_scans(cidr, snmp_credential_id, created_by) VALUES ($1,$2,$3) RETURNING id::text`,
		in.CIDR, in.SNMPCredentialID, rbac.From(r.Context()).Username).Scan(&id); err != nil {
		f.running.Delete(in.CIDR)
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "discovery.scan", in.CIDR, "", map[string]any{"scan_id": id, "hosts": len(hosts), "snmp": snmp != nil}); err != nil {
		core.Fail(w, r, err)
		return
	}
	hs := make([]string, len(hosts))
	for i, h := range hosts {
		hs[i] = h.String()
	}
	go f.runScan(context.Background(), id, in.CIDR, hs, snmp)
	core.JSON(w, http.StatusAccepted, map[string]any{"id": id, "hosts": len(hosts)})
}

func (f *feature) runScan(ctx context.Context, scanID, cidr string, hosts []string, snmp *SNMPCred) {
	defer f.running.Delete(cidr)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	sem := make(chan struct{}, 64)
	var mu sync.Mutex
	var found []Host
	var done int
	// Table ARP relevée en cours de scan : sur une grande plage, le noyau peut
	// purger des entrées avant la fin.
	arp := map[string]string{}
	mergeARP := func() {
		t := ARPTable()
		mu.Lock()
		for ip, mac := range t {
			arp[ip] = mac
		}
		mu.Unlock()
	}
	var wg sync.WaitGroup
	for _, ip := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func(ip string) {
			defer func() { <-sem; wg.Done() }()
			h := Probe(ctx, ip)
			mu.Lock()
			done++
			if h.Alive {
				found = append(found, h)
			}
			d, n := done, len(found)
			mu.Unlock()
			if d%16 == 0 {
				_, _ = f.d.DB.Exec(ctx, `UPDATE discovery_scans SET progress=$2, found=$3 WHERE id=$1`, scanID, d*100/len(hosts), n)
				mergeARP()
			}
		}(ip)
	}
	wg.Wait()
	mergeARP()
	for _, h := range ARPOnly(hosts, found, arp) {
		Identify(ctx, &h)
		found = append(found, h)
	}
	for _, h := range found {
		h.MAC = arp[h.IP]
		var info *SNMPInfo
		if snmp != nil {
			info, _ = CollectSNMP(h.IP, *snmp)
		}
		f.saveDevice(ctx, scanID, h, info)
	}
	_, _ = f.d.DB.Exec(ctx, `UPDATE discovery_scans SET status='done', progress=100, found=$2, finished_at=now() WHERE id=$1`, scanID, len(found))
	f.d.Log.Info("scan réseau terminé", "plage", cidr, "trouvés", len(found))
}

func (f *feature) saveDevice(ctx context.Context, scanID string, h Host, info *SNMPInfo) {
	descr := ""
	var snmpJSON []byte
	if info != nil {
		descr = info.SysDescr
		snmpJSON, _ = json.Marshal(info)
		if h.Hostname == "" {
			h.Hostname = info.SysName
		}
	}
	typ, osGuess := GuessType(h.OpenPorts, descr)
	// Rapprochement avec une machine gérée (IP ou nom).
	var machineID *string
	_ = f.d.DB.QueryRow(ctx, `SELECT id::text FROM machines WHERE NOT revoked AND (ip=$1
		OR ($2 <> '' AND lower(hostname)=lower($2)) OR ($3 <> '' AND lower(split_part($3,'.',1))=lower(hostname))) LIMIT 1`,
		h.IP, h.NetBIOS, h.Hostname).Scan(&machineID)
	_, err := f.d.DB.Exec(ctx, `INSERT INTO discovered_devices(ip, mac, hostname, netbios, os_guess, device_type, open_ports, machine_id, snmp, last_scan_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (ip) DO UPDATE SET mac=CASE WHEN EXCLUDED.mac<>'' THEN EXCLUDED.mac ELSE discovered_devices.mac END,
			hostname=EXCLUDED.hostname, netbios=EXCLUDED.netbios, os_guess=EXCLUDED.os_guess, device_type=EXCLUDED.device_type,
			open_ports=EXCLUDED.open_ports, machine_id=EXCLUDED.machine_id, snmp=coalesce(EXCLUDED.snmp, discovered_devices.snmp),
			last_seen=now(), last_scan_id=EXCLUDED.last_scan_id`,
		h.IP, h.MAC, h.Hostname, h.NetBIOS, osGuess, typ, core.NonNil(h.OpenPorts), machineID, nullJSON(snmpJSON), scanID)
	if err != nil {
		f.d.Log.Error("enregistrement d'un appareil découvert", "ip", h.IP, "err", err)
	}
}

func nullJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// Device : appareil découvert.
type Device struct {
	ID         string          `json:"id"`
	IP         string          `json:"ip"`
	MAC        string          `json:"mac"`
	Hostname   string          `json:"hostname"`
	NetBIOS    string          `json:"netbios"`
	OSGuess    string          `json:"os_guess"`
	DeviceType string          `json:"device_type"`
	OpenPorts  []int32         `json:"open_ports"`
	MachineID  *string         `json:"machine_id"`
	SNMP       json.RawMessage `json:"snmp"`
	FirstSeen  time.Time       `json:"first_seen"`
	LastSeen   time.Time       `json:"last_seen"`
	// Classe et type dans les mots de la CMDB : ceux du CI s'il existe (InCMDB),
	// sinon ceux que la découverte propose. Vides : non identifié.
	ClassID    string `json:"class_id"`
	ClassLabel string `json:"class_label"`
	ClassType  string `json:"class_type"`
	InCMDB     bool   `json:"in_cmdb"`
}

// classify remplit la classe et le type CMDB des équipements.
func (f *feature) classify(ctx context.Context, list []Device) error {
	labels := map[string]string{}
	rows, err := f.d.DB.Query(ctx, `SELECT id, label FROM cmdb_classes`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, label string
		if err := rows.Scan(&id, &label); err != nil {
			return err
		}
		labels[id] = label
	}
	if err := rows.Err(); err != nil {
		return err
	}
	known := map[string][2]string{}
	cis, err := f.d.DB.Query(ctx, `SELECT device_id::text, class_id, coalesce(attrs->>'device_type','') FROM cis WHERE device_id IS NOT NULL`)
	if err != nil {
		return err
	}
	defer cis.Close()
	for cis.Next() {
		var id, cls, typ string
		if err := cis.Scan(&id, &cls, &typ); err != nil {
			return err
		}
		known[id] = [2]string{cls, typ}
	}
	if err := cis.Err(); err != nil {
		return err
	}
	for i := range list {
		d := &list[i]
		if c, ok := known[d.ID]; ok {
			d.ClassID, d.ClassType, d.InCMDB = c[0], c[1], true
		} else {
			var sn struct {
				SysDescr string `json:"sys_descr"`
			}
			if d.SNMP != nil {
				_ = json.Unmarshal(d.SNMP, &sn)
			}
			d.ClassID, d.ClassType = cmdb.DeviceClass(d.DeviceType, sn.SysDescr)
		}
		if d.ClassID != "" {
			d.ClassLabel = cmdb.KindLabel(labels[d.ClassID], d.ClassType)
		}
	}
	return nil
}

const deviceCols = `id::text, host(ip), mac, hostname, netbios, os_guess, device_type, open_ports, machine_id::text, snmp, first_seen, last_seen`

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	err := row.Scan(&d.ID, &d.IP, &d.MAC, &d.Hostname, &d.NetBIOS, &d.OSGuess, &d.DeviceType, &d.OpenPorts, &d.MachineID, &d.SNMP, &d.FirstSeen, &d.LastSeen)
	return d, err
}

func (f *feature) listDevices(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where := "TRUE"
	args := []any{}
	if v := q.Get("type"); v != "" {
		args = append(args, v)
		where += fmt.Sprintf(" AND device_type=$%d", len(args))
	}
	switch q.Get("managed") {
	case "true":
		where += " AND machine_id IS NOT NULL"
	case "false":
		where += " AND machine_id IS NULL"
	}
	if v := q.Get("q"); v != "" {
		args = append(args, core.LikePattern(v))
		where += fmt.Sprintf(" AND (host(ip) ILIKE $%d OR hostname ILIKE $%d OR netbios ILIKE $%d OR mac ILIKE $%d OR os_guess ILIKE $%d)", len(args), len(args), len(args), len(args), len(args))
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+deviceCols+` FROM discovered_devices WHERE `+where+` ORDER BY ip LIMIT 5000`, args...)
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
	if err := rows.Err(); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.classify(r.Context(), out); err != nil {
		core.Fail(w, r, err)
		return
	}
	// « none » : équipements non identifiés.
	if v := q.Get("class"); v != "" {
		out = slices.DeleteFunc(out, func(d Device) bool { return d.ClassID != v && !(v == "none" && d.ClassID == "") })
	}
	if v := q.Get("class_type"); v != "" {
		out = slices.DeleteFunc(out, func(d Device) bool { return d.ClassType != v })
	}
	core.OK(w, out)
}

func (f *feature) getDevice(w http.ResponseWriter, r *http.Request) {
	d, err := scanDevice(f.d.DB.QueryRow(r.Context(), `SELECT `+deviceCols+` FROM discovered_devices WHERE id::text=$1`, chi.URLParam(r, "id")))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	one := []Device{d}
	if err := f.classify(r.Context(), one); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, one[0])
}

func (f *feature) deleteDevice(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM discovered_devices WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) snmpRefresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CredentialID string `json:"credential_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	dev, err := scanDevice(f.d.DB.QueryRow(r.Context(), `SELECT `+deviceCols+` FROM discovered_devices WHERE id::text=$1`, chi.URLParam(r, "id")))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	c, sec, err := f.loadCredential(r.Context(), in.CredentialID)
	if err != nil || c.Kind != "snmp" || sec.SNMP == nil {
		core.Fail(w, r, core.ErrBadRequest("Identifiant SNMP invalide"))
		return
	}
	info, err := CollectSNMP(dev.IP, *sec.SNMP)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	ports := make([]int, len(dev.OpenPorts))
	for i, p := range dev.OpenPorts {
		ports[i] = int(p)
	}
	typ, osGuess := GuessType(ports, info.SysDescr)
	b, _ := json.Marshal(info)
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE discovered_devices SET snmp=$2, device_type=$3, os_guess=$4, hostname=CASE WHEN hostname='' THEN $5 ELSE hostname END WHERE id=$1`,
		dev.ID, b, typ, osGuess, info.SysName); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, info)
}

// ---------- Déploiement de l'agent ----------

type pushView struct {
	ID         string     `json:"id"`
	IP         string     `json:"ip"`
	Method     string     `json:"method"`
	Status     string     `json:"status"`
	Output     string     `json:"output"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

func (f *feature) listPushes(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT id::text, ip, method, status, output, created_by, created_at, finished_at FROM agent_pushes ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []pushView{}
	for rows.Next() {
		var p pushView
		if err := rows.Scan(&p.ID, &p.IP, &p.Method, &p.Status, &p.Output, &p.CreatedBy, &p.CreatedAt, &p.FinishedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, p)
	}
	core.OK(w, out)
}

func (f *feature) push(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CredentialID string  `json:"credential_id"`
		GroupID      *string `json:"group_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	if in.GroupID != nil && *in.GroupID == "" {
		in.GroupID = nil
	}
	if in.GroupID != nil && !p.CanGroup(*in.GroupID) {
		core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
		return
	}
	dev, err := scanDevice(f.d.DB.QueryRow(r.Context(), `SELECT `+deviceCols+` FROM discovered_devices WHERE id::text=$1`, chi.URLParam(r, "id")))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cred, sec, err := f.loadCredential(r.Context(), in.CredentialID)
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Identifiant introuvable"))
		return
	}
	method := map[string]string{"windows": "winrm", "ssh": "ssh"}[cred.Kind]
	if method == "" {
		core.Fail(w, r, core.ErrBadRequest("Cet identifiant ne permet pas le déploiement (Windows ou SSH requis)"))
		return
	}
	// Jeton à usage unique, valable 1 h.
	token := "rg_" + core.RandomToken(24)
	if _, err := f.d.DB.Exec(r.Context(), `INSERT INTO enrollment_tokens(token_hash, token_hint, description, group_id, max_uses, expires_at, created_by)
		VALUES ($1,$2,$3,$4,1, now() + interval '1 hour', $5)`, core.SHA256Hex(token), token[:9], "Déploiement vers "+dev.IP, in.GroupID, p.Username); err != nil {
		core.Fail(w, r, err)
		return
	}
	var pushID string
	if err := f.d.DB.QueryRow(r.Context(), `INSERT INTO agent_pushes(device_id, ip, method, created_by) VALUES ($1,$2,$3,$4) RETURNING id::text`,
		dev.ID, dev.IP, method, p.Username).Scan(&pushID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "agent.push", dev.IP, "", map[string]any{"push_id": pushID, "method": method, "credential": cred.Name}); err != nil {
		core.Fail(w, r, err)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var out string
		var err error
		if method == "ssh" {
			out, err = f.pushSSH(ctx, dev.IP, cred, sec, token)
		} else {
			out, err = f.pushWinRM(ctx, dev.IP, cred, sec, token)
		}
		status := "success"
		if err != nil {
			status = "failed"
			out += "\n" + err.Error()
		}
		_, _ = f.d.DB.Exec(ctx, `UPDATE agent_pushes SET status=$2, output=$3, finished_at=now() WHERE id=$1`, pushID, status, redact(out, sec.Password, token))
	}()
	core.JSON(w, http.StatusAccepted, map[string]any{"id": pushID})
}

func redact(s string, secrets ...string) string {
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "********")
		}
	}
	return s
}

func (f *feature) pushSSH(ctx context.Context, ip string, cred Credential, sec credSecret, token string) (string, error) {
	var auths []ssh.AuthMethod
	if sec.PrivateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(sec.PrivateKey))
		if err != nil {
			return "", fmt.Errorf("clé privée invalide : %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if sec.Password != "" {
		auths = append(auths, ssh.Password(sec.Password))
	}
	cfg := &ssh.ClientConfig{
		User: cred.Username, Auth: auths, Timeout: 15 * time.Second,
		// Premier contact : l'empreinte de l'hôte est journalisée dans la sortie.
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	}
	var hostKey string
	cfg.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
		hostKey = ssh.FingerprintSHA256(key)
		return nil
	}
	client, err := ssh.Dial("tcp", net.JoinHostPort(ip, "22"), cfg)
	if err != nil {
		return "", fmt.Errorf("connexion SSH : %w", err)
	}
	defer client.Close()
	sess, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()
	url := f.d.Gateway.PublicAgentURL()
	cmd := fmt.Sprintf("curl -fsSLk %s/download/install.sh | sh -s -- '%s'", url, token)
	if cred.Username != "root" {
		cmd = fmt.Sprintf("curl -fsSLk %s/download/install.sh -o /tmp/regie-install.sh && sudo -S -p '' sh /tmp/regie-install.sh '%s'; rc=$?; rm -f /tmp/regie-install.sh; exit $rc", url, token)
		sess.Stdin = strings.NewReader(sec.Password + "\n")
	}
	var buf bytes.Buffer
	sess.Stdout, sess.Stderr = &buf, &buf
	done := make(chan error, 1)
	go func() { done <- sess.Run(cmd) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	return fmt.Sprintf("Clé d'hôte SSH : %s\n%s", hostKey, buf.String()), err
}

func (f *feature) pushWinRM(ctx context.Context, ip string, cred Credential, sec credSecret, token string) (string, error) {
	port := 5985
	if sec.UseHTTPS {
		port = 5986
	}
	ep := winrm.NewEndpoint(ip, port, sec.UseHTTPS, true, nil, nil, nil, 60*time.Second)
	params := *winrm.DefaultParameters
	params.TransportDecorator = func() winrm.Transporter { return &winrm.ClientNTLM{} }
	client, err := winrm.NewClientWithParameters(ep, cred.Username, sec.Password, &params)
	if err != nil {
		return "", err
	}
	url := f.d.Gateway.PublicAgentURL()
	script := fmt.Sprintf(`[Net.ServicePointManager]::ServerCertificateValidationCallback={$true}; [Net.ServicePointManager]::SecurityProtocol=[Net.SecurityProtocolType]::Tls12; iex ((New-Object Net.WebClient).DownloadString('%s/download/install.ps1')); Install-RegieAgent -Token '%s'`, url, token)
	stdout, stderr, code, err := client.RunWithContextWithString(ctx, "powershell -NoProfile -NonInteractive -EncodedCommand "+encodePS(script), "")
	out := stdout + stderr
	if err != nil {
		return out, fmt.Errorf("WinRM : %w", err)
	}
	if code != 0 {
		return out, fmt.Errorf("code retour %d", code)
	}
	return out, nil
}

// encodePS encode un script pour -EncodedCommand (UTF-16LE + base64).
func encodePS(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[2*i] = byte(c)
		b[2*i+1] = byte(c >> 8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// LoadSNMPCred : identifiant SNMP enregistré (déchiffré), pour les sondes (1.5).
func LoadSNMPCred(ctx context.Context, d *deps.Deps, id string) (SNMPCred, error) {
	var kind string
	var enc []byte
	if err := d.DB.QueryRow(ctx, `SELECT kind, secret_enc FROM credentials WHERE id::text=$1`, id).Scan(&kind, &enc); err != nil {
		return SNMPCred{}, err
	}
	var sec credSecret
	if err := d.Secrets.OpenJSON(enc, &sec); err != nil {
		return SNMPCred{}, err
	}
	if sec.SNMP == nil {
		return SNMPCred{}, fmt.Errorf("l'identifiant n'est pas un identifiant SNMP")
	}
	return *sec.SNMP, nil
}
