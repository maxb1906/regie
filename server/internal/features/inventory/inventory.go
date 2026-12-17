// Package inventory (lot L6) : sites, groupes, machines, inventaire matériel et
// logiciel, historique des changements, recherche multicritère et export CSV.
package inventory

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "inventory", Order: 10, Register: register})
}

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Hub.HandleReport(proto.ReportInventory, f.onInventory)

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("machines.read"))
		r.Get("/api/sites", f.listSites)
		r.Get("/api/groups", f.listGroups)
		r.Get("/api/machines", f.listMachines)
		r.Get("/api/machines/export.csv", f.exportCSV)
		r.Get("/api/machines/plot", f.plot)
		r.Get("/api/machines/{id}", f.getMachine)
		r.Get("/api/machines/{id}/changes", f.changes)
		r.Get("/api/software", f.softwareSummary)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("machines.write"))
		r.Post("/api/sites", f.saveSite)
		r.Put("/api/sites/{id}", f.saveSite)
		r.Delete("/api/sites/{id}", f.deleteSite)
		r.Post("/api/groups", f.saveGroup)
		r.Put("/api/groups/{id}", f.saveGroup)
		r.Delete("/api/groups/{id}", f.deleteGroup)
		r.Put("/api/machines/{id}", f.updateMachine)
		r.Post("/api/machines/{id}/revoke", f.revokeMachine)
		r.Delete("/api/machines/{id}", f.deleteMachine)
		r.Post("/api/machines/{id}/inventory/refresh", f.refresh)
	})
}

// ---------- Rapport d'inventaire (agent) ----------

func (f *feature) onInventory(ctx context.Context, machineID string, data json.RawMessage) {
	var inv proto.Inventory
	if err := json.Unmarshal(data, &inv); err != nil {
		f.d.Log.Warn("inventaire illisible", "machine", machineID, "err", err)
		return
	}
	if err := Store(ctx, f.d, machineID, &inv, data); err != nil {
		f.d.Log.Error("enregistrement de l'inventaire", "machine", machineID, "err", err)
	}
}

// Store enregistre un inventaire complet, calcule et historise le différentiel.
func Store(ctx context.Context, d *deps.Deps, machineID string, inv *proto.Inventory, raw json.RawMessage) error {
	return pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
		var oldRaw []byte
		var oldHash string
		err := tx.QueryRow(ctx, `SELECT data, hash FROM inventory WHERE machine_id=$1 FOR UPDATE`, machineID).Scan(&oldRaw, &oldHash)
		if err != nil && !core.IsNoRows(err) {
			return err
		}
		if inv.Hash != "" && inv.Hash == oldHash {
			_, err := tx.Exec(ctx, `UPDATE inventory SET updated_at=now() WHERE machine_id=$1`, machineID)
			return err
		}
		var changes []Change
		if oldRaw != nil {
			var old proto.Inventory
			if json.Unmarshal(oldRaw, &old) == nil {
				changes = Diff(&old, inv)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inventory(machine_id, data, hash) VALUES ($1,$2,$3)
			ON CONFLICT (machine_id) DO UPDATE SET data=EXCLUDED.data, hash=EXCLUDED.hash, updated_at=now()`, machineID, raw, inv.Hash); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM inventory_software WHERE machine_id=$1`, machineID); err != nil {
			return err
		}
		seen := map[string]bool{}
		rows := [][]any{}
		for _, s := range inv.Software {
			k := s.Name + "\x00" + s.Version
			if s.Name == "" || seen[k] {
				continue
			}
			seen[k] = true
			rows = append(rows, []any{machineID, s.Name, s.Version, s.Publisher})
		}
		if len(rows) > 0 {
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{"inventory_software"}, []string{"machine_id", "name", "version", "publisher"}, pgx.CopyFromRows(rows)); err != nil {
				return err
			}
		}
		for _, c := range changes {
			if _, err := tx.Exec(ctx, `INSERT INTO inventory_changes(machine_id, category, change, item, old_value, new_value) VALUES ($1,$2,$3,$4,$5,$6)`,
				machineID, c.Category, c.Change, c.Item, c.Old, c.New); err != nil {
				return err
			}
		}
		if inv.Hostname != "" {
			if _, err := tx.Exec(ctx, `UPDATE machines SET hostname=$2 WHERE id=$1`, machineID, inv.Hostname); err != nil {
				return err
			}
		}
		return nil
	})
}

func (f *feature) refresh(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	jobID, err := f.d.Jobs.Dispatch(r.Context(), jobsSpec(id))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// ---------- Sites et groupes ----------

type siteView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Groups      int       `json:"groups"`
	Machines    int       `json:"machines"`
	CreatedAt   time.Time `json:"created_at"`
}

func (f *feature) listSites(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("g.id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT s.id::text, s.name, s.description,
		(SELECT count(*) FROM groups g WHERE g.site_id=s.id AND `+scope+`),
		(SELECT count(*) FROM machines m JOIN groups g ON g.id=m.group_id WHERE g.site_id=s.id AND NOT m.revoked AND `+scope+`),
		s.created_at FROM sites s ORDER BY s.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []siteView{}
	for rows.Next() {
		var s siteView
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.Groups, &s.Machines, &s.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		if p.Unrestricted() || s.Groups > 0 {
			out = append(out, s)
		}
	}
	core.OK(w, out)
}

func (f *feature) saveSite(w http.ResponseWriter, r *http.Request) {
	if !rbac.From(r.Context()).Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Réservé aux comptes sans restriction de groupe"))
		return
	}
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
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
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO sites(name, description) VALUES ($1,$2) RETURNING id::text`, in.Name, in.Description).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE sites SET name=$2, description=$3 WHERE id=$1`, id, in.Name, in.Description)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "site.save", in.Name, "", map[string]any{"id": id}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteSite(w http.ResponseWriter, r *http.Request) {
	if !rbac.From(r.Context()).Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Réservé aux comptes sans restriction de groupe"))
		return
	}
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM sites WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "site.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

type groupView struct {
	ID                   string  `json:"id"`
	SiteID               *string `json:"site_id"`
	SiteName             *string `json:"site_name"`
	Name                 string  `json:"name"`
	Description          string  `json:"description"`
	RequireRemoteConsent bool    `json:"require_remote_consent"`
	Machines             int     `json:"machines"`
	Online               int     `json:"online"`
}

func (f *feature) listGroups(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("g.id", &args)
	rows, err := f.d.DB.Query(r.Context(), `SELECT g.id::text, g.site_id::text, s.name, g.name, g.description, g.require_remote_consent,
		(SELECT count(*) FROM machines m WHERE m.group_id=g.id AND NOT m.revoked),
		(SELECT count(*) FROM machines m WHERE m.group_id=g.id AND NOT m.revoked AND m.online)
		FROM groups g LEFT JOIN sites s ON s.id=g.site_id WHERE `+scope+` ORDER BY s.name NULLS FIRST, g.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []groupView{}
	for rows.Next() {
		var g groupView
		if err := rows.Scan(&g.ID, &g.SiteID, &g.SiteName, &g.Name, &g.Description, &g.RequireRemoteConsent, &g.Machines, &g.Online); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, g)
	}
	core.OK(w, out)
}

func (f *feature) saveGroup(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	if !p.Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Réservé aux comptes sans restriction de groupe"))
		return
	}
	var in struct {
		SiteID               *string `json:"site_id"`
		Name                 string  `json:"name"`
		Description          string  `json:"description"`
		RequireRemoteConsent bool    `json:"require_remote_consent"`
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
	if in.SiteID != nil && *in.SiteID == "" {
		in.SiteID = nil
	}
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO groups(site_id, name, description, require_remote_consent) VALUES ($1,$2,$3,$4) RETURNING id::text`,
			in.SiteID, in.Name, in.Description, in.RequireRemoteConsent).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE groups SET site_id=$2, name=$3, description=$4, require_remote_consent=$5 WHERE id=$1`,
			id, in.SiteID, in.Name, in.Description, in.RequireRemoteConsent)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "group.save", in.Name, "", map[string]any{"id": id, "site_id": in.SiteID, "require_remote_consent": in.RequireRemoteConsent}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteGroup(w http.ResponseWriter, r *http.Request) {
	if !rbac.From(r.Context()).Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Réservé aux comptes sans restriction de groupe"))
		return
	}
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM groups WHERE id=$1 RETURNING name`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "group.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Machines ----------

// MachineView : ligne de la liste des machines.
type MachineView struct {
	ID           string     `json:"id"`
	Hostname     string     `json:"hostname"`
	GroupID      *string    `json:"group_id"`
	GroupName    *string    `json:"group_name"`
	SiteName     *string    `json:"site_name"`
	OS           string     `json:"os"`
	OSName       string     `json:"os_name"`
	OSVersion    string     `json:"os_version"`
	Arch         string     `json:"arch"`
	AgentVersion string     `json:"agent_version"`
	IP           string     `json:"ip"`
	LoggedUser   string     `json:"logged_user"`
	Online       bool       `json:"online"`
	LastSeen     *time.Time `json:"last_seen"`
	CPU          *float32   `json:"cpu_pct"`
	Mem          *float32   `json:"mem_pct"`
	Revoked      bool       `json:"revoked"`
	Notes        string     `json:"notes"`
	EnrolledAt   time.Time  `json:"enrolled_at"`
	Model        *string    `json:"model"`
	Serial       *string    `json:"serial"`
	// Colonnes facultatives de la liste (1.4.1), tirées du dernier inventaire.
	Manufacturer *string  `json:"manufacturer"`
	CPUModel     *string  `json:"cpu_model"`
	MemoryBytes  *int64   `json:"memory_bytes"`
	IsVirtual    *bool    `json:"is_virtual"`
	Domain       *string  `json:"domain"`
	BootTime     *int64   `json:"boot_time"`
	DiskMaxPct   *float64 `json:"disk_max_pct"`
}

// Expressions SQL des colonnes facultatives (reprises pour le tri).
const (
	exprMaker    = `nullif(i.data->'hardware'->>'manufacturer','')`
	exprCPUModel = `nullif(i.data->'hardware'->>'cpu_model','')`
	exprMemory   = `(i.data->'hardware'->>'memory_bytes')::bigint`
	exprVirtual  = `(i.data->'hardware'->>'is_virtual')::boolean`
	exprDomain   = `nullif(i.data->>'domain','')`
	exprBoot     = `nullif((i.data->'os'->>'boot_time')::bigint, 0)`
	exprDiskMax  = `(CASE WHEN jsonb_typeof(i.data->'disks')='array' THEN (SELECT max((d->>'used_pct')::float8) FROM jsonb_array_elements(i.data->'disks') d) END)`
)

const machineCols = `m.id::text, m.hostname, m.group_id::text, g.name, s.name, m.os, m.os_name, m.os_version, m.arch, m.agent_version, m.ip,
	m.logged_user, m.online, m.last_seen, m.cpu_pct, m.mem_pct, m.revoked, m.notes, m.enrolled_at,
	i.data->'hardware'->>'model', i.data->'hardware'->>'serial', ` +
	exprMaker + `, ` + exprCPUModel + `, ` + exprMemory + `, ` + exprVirtual + `, ` + exprDomain + `, ` + exprBoot + `, ` + exprDiskMax

const machineFrom = ` FROM machines m LEFT JOIN groups g ON g.id=m.group_id LEFT JOIN sites s ON s.id=g.site_id LEFT JOIN inventory i ON i.machine_id=m.id`

// machineDest : destinations de Scan, dans l'ordre de machineCols.
func machineDest(m *MachineView) []any {
	return []any{&m.ID, &m.Hostname, &m.GroupID, &m.GroupName, &m.SiteName, &m.OS, &m.OSName, &m.OSVersion, &m.Arch, &m.AgentVersion, &m.IP,
		&m.LoggedUser, &m.Online, &m.LastSeen, &m.CPU, &m.Mem, &m.Revoked, &m.Notes, &m.EnrolledAt, &m.Model, &m.Serial,
		&m.Manufacturer, &m.CPUModel, &m.MemoryBytes, &m.IsVirtual, &m.Domain, &m.BootTime, &m.DiskMaxPct}
}

func scanMachine(row pgx.Row) (MachineView, error) {
	var m MachineView
	err := row.Scan(machineDest(&m)...)
	return m, err
}

// machineFilter construit la clause WHERE de la recherche multicritère.
func machineFilter(r *http.Request, p *rbac.Principal) (string, []any) {
	q := r.URL.Query()
	args := []any{}
	where := "NOT m.revoked AND " + p.Scope("m.group_id", &args)
	add := func(cond string, v any) {
		args = append(args, v)
		where += " AND " + strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args)))
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		add(`(m.hostname ILIKE $? OR m.ip ILIKE $? OR m.logged_user ILIKE $? OR m.os_name ILIKE $? OR m.notes ILIKE $?
			OR coalesce(i.data->'hardware'->>'serial','') ILIKE $? OR coalesce(i.data->'hardware'->>'model','') ILIKE $?)`, core.LikePattern(v))
	}
	if v := q.Get("group_id"); v != "" {
		add("m.group_id::text = $?", v)
	}
	if v := q.Get("site_id"); v != "" {
		add("g.site_id::text = $?", v)
	}
	if v := q.Get("os"); v != "" {
		add("m.os = $?", v)
	}
	switch q.Get("online") {
	case "true":
		where += " AND m.online"
	case "false":
		where += " AND NOT m.online"
	}
	if v := strings.TrimSpace(q.Get("software")); v != "" {
		add("EXISTS (SELECT 1 FROM inventory_software sw WHERE sw.machine_id=m.id AND sw.name ILIKE $?)", core.LikePattern(v))
	}
	if v := q.Get("ids"); v != "" {
		add("m.id::text = ANY($?::text[])", strings.Split(v, ","))
	}
	return where, args
}

var sortCols = map[string]string{
	"hostname": "lower(m.hostname)", "os": "m.os_name", "last_seen": "m.last_seen", "group": "g.name",
	"ip": "m.ip", "cpu": "m.cpu_pct", "mem": "m.mem_pct", "user": "m.logged_user", "online": "m.online",
	"site": "s.name", "arch": "m.arch", "agent_version": "m.agent_version", "enrolled_at": "m.enrolled_at",
	"model": "i.data->'hardware'->>'model'", "serial": "i.data->'hardware'->>'serial'", "manufacturer": exprMaker,
	"cpu_model": exprCPUModel, "memory": exprMemory, "virtual": exprVirtual, "domain": exprDomain, "boot_time": exprBoot, "disk": exprDiskMax,
}

func orderBy(r *http.Request) string {
	col, ok := sortCols[r.URL.Query().Get("sort")]
	if !ok {
		col = "lower(m.hostname)"
	}
	dir := "ASC"
	if r.URL.Query().Get("dir") == "desc" {
		dir = "DESC"
	}
	return " ORDER BY " + col + " " + dir + " NULLS LAST, m.id"
}

func (f *feature) listMachines(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	pg := core.ParsePage(r)
	where, args := machineFilter(r, p)
	var total int
	if err := f.d.DB.QueryRow(r.Context(), "SELECT count(*)"+machineFrom+" WHERE "+where, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	args = append(args, pg.PerPage, pg.Offset())
	rows, err := f.d.DB.Query(r.Context(), "SELECT "+machineCols+machineFrom+" WHERE "+where+orderBy(r)+
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	var out []MachineView
	for rows.Next() {
		m, err := scanMachine(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	core.OK(w, core.NewPaged(out, total, pg))
}

func (f *feature) getMachine(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	if err := rbac.CheckMachine(r.Context(), f.d.DB, p, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	m, err := scanMachine(f.d.DB.QueryRow(r.Context(), "SELECT "+machineCols+machineFrom+" WHERE m.id::text=$1", id))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var inv json.RawMessage
	var invAt *time.Time
	_ = f.d.DB.QueryRow(r.Context(), `SELECT data, updated_at FROM inventory WHERE machine_id=$1`, id).Scan(&inv, &invAt)
	var certNotAfter *time.Time
	_ = f.d.DB.QueryRow(r.Context(), `SELECT cert_not_after FROM machines WHERE id=$1`, id).Scan(&certNotAfter)
	core.OK(w, map[string]any{"machine": m, "inventory": inv, "inventory_at": invAt, "cert_not_after": certNotAfter})
}

func (f *feature) changes(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	pg := core.ParsePage(r)
	var total int
	_ = f.d.DB.QueryRow(r.Context(), `SELECT count(*) FROM inventory_changes WHERE machine_id=$1`, id).Scan(&total)
	rows, err := f.d.DB.Query(r.Context(), `SELECT ts, category, change, item, old_value, new_value FROM inventory_changes
		WHERE machine_id=$1 ORDER BY ts DESC, id DESC LIMIT $2 OFFSET $3`, id, pg.PerPage, pg.Offset())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type ch struct {
		TS time.Time `json:"ts"`
		Change
	}
	var out []ch
	for rows.Next() {
		var c ch
		if err := rows.Scan(&c.TS, &c.Category, &c.Change.Change, &c.Item, &c.Old, &c.New); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	core.OK(w, core.NewPaged(out, total, pg))
}

func (f *feature) updateMachine(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	if err := rbac.CheckMachine(r.Context(), f.d.DB, p, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var in struct {
		GroupID *string `json:"group_id"`
		Notes   string  `json:"notes"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.GroupID != nil && *in.GroupID == "" {
		in.GroupID = nil
	}
	if in.GroupID == nil && !p.Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Une machine doit rester dans un de vos groupes"))
		return
	}
	if in.GroupID != nil && !p.CanGroup(*in.GroupID) {
		core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE machines SET group_id=$2, notes=$3 WHERE id=$1`, id, in.GroupID, in.Notes); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "machine.update", id, id, map[string]any{"group_id": in.GroupID}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) revoke(ctx context.Context, id string) error {
	var serial *string
	if err := f.d.DB.QueryRow(ctx, `UPDATE machines SET revoked=true, online=false WHERE id=$1 RETURNING cert_serial`, id).Scan(&serial); err != nil {
		return err
	}
	if serial != nil {
		if err := f.d.CA.Revoke(ctx, *serial, id, "machine révoquée"); err != nil {
			return err
		}
	}
	f.d.Hub.Disconnect(id)
	return nil
}

func (f *feature) revokeMachine(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.revoke(r.Context(), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "machine.revoke", id, id, nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) deleteMachine(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, rbac.From(r.Context()), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	var hostname string
	_ = f.d.DB.QueryRow(r.Context(), `SELECT hostname FROM machines WHERE id=$1`, id).Scan(&hostname)
	if err := f.revoke(r.Context(), id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM machines WHERE id=$1`, id); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "machine.delete", hostname, "", map[string]any{"machine_id": id}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) exportCSV(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	where, args := machineFilter(r, p)
	rows, err := f.d.DB.Query(r.Context(), "SELECT "+machineCols+", coalesce(i.data->'hardware'->>'cpu_model',''), coalesce((i.data->'hardware'->>'memory_bytes')::bigint,0)"+
		machineFrom+" WHERE "+where+orderBy(r), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=regie-machines-%s.csv", time.Now().Format("20060102")))
	_, _ = w.Write([]byte("\xEF\xBB\xBF")) // BOM pour Excel
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write([]string{"Nom", "Site", "Groupe", "Système", "Version", "Architecture", "IP", "Utilisateur", "En ligne", "Dernier contact", "Fabricant/Modèle", "N° de série", "Processeur", "Mémoire (Go)", "Version agent", "Notes"})
	for rows.Next() {
		var m MachineView
		var cpuModel string
		var memBytes int64
		if err := rows.Scan(append(machineDest(&m), &cpuModel, &memBytes)...); err != nil {
			return
		}
		last := ""
		if m.LastSeen != nil {
			last = m.LastSeen.Local().Format("2006-01-02 15:04")
		}
		online := "non"
		if m.Online {
			online = "oui"
		}
		_ = cw.Write([]string{m.Hostname, str(m.SiteName), str(m.GroupName), m.OSName, m.OSVersion, m.Arch, m.IP, m.LoggedUser, online, last,
			str(m.Model), str(m.Serial), cpuModel, fmt.Sprintf("%.1f", float64(memBytes)/(1<<30)), m.AgentVersion, csvSafe(m.Notes)})
	}
	cw.Flush()
}

// csvSafe neutralise les formules (injection CSV).
func csvSafe(s string) string {
	if s != "" && strings.ContainsAny(s[:1], "=+-@\t\r") {
		return "'" + s
	}
	return s
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return csvSafe(*s)
}

func (f *feature) softwareSummary(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	args := []any{}
	scope := p.Scope("m.group_id", &args)
	where := "NOT m.revoked AND " + scope
	if v := strings.TrimSpace(r.URL.Query().Get("q")); v != "" {
		args = append(args, core.LikePattern(v))
		where += fmt.Sprintf(" AND sw.name ILIKE $%d", len(args))
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT sw.name, sw.version, max(sw.publisher), count(DISTINCT sw.machine_id)
		FROM inventory_software sw JOIN machines m ON m.id=sw.machine_id WHERE `+where+`
		GROUP BY sw.name, sw.version ORDER BY lower(sw.name), sw.version LIMIT 1000`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type sw struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		Publisher string `json:"publisher"`
		Machines  int    `json:"machines"`
	}
	out := []sw{}
	for rows.Next() {
		var s sw
		if err := rows.Scan(&s.Name, &s.Version, &s.Publisher, &s.Machines); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, s)
	}
	core.OK(w, out)
}
