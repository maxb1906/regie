// Package cmdb (lots L17-L18) : base de configuration. Classes de CI à champs
// propres, CI avec cycle de vie et source par champ, relations typées,
// contacts, historique, doublons, licences, contrats et garanties.
//
// Chaque machine inventoriée (agent) et chaque équipement découvert (scan, SNMP)
// alimente automatiquement son CI : un champ automatique est en lecture seule,
// un champ saisi à la main n'est jamais écrasé.
package cmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "cmdb", Order: 30, Register: register, Start: start})
}

// Service : fonctions exposées aux autres fonctionnalités via d.Service("cmdb").
type Service struct{ d *deps.Deps }

type feature struct {
	d   *deps.Deps
	svc *Service
}

// Statuts du cycle de vie.
var Statuses = []string{"ordered", "stock", "in_service", "maintenance", "retired"}

// Criticités.
var Criticalities = []string{"low", "medium", "high", "critical"}

// RelationTypes : libellés aller / retour.
var RelationTypes = map[string][2]string{
	"hosts":        {"héberge", "est hébergé par"},
	"depends_on":   {"dépend de", "est requis par"},
	"connected_to": {"branché sur", "alimente en réseau"}, // la cible est l'amont
	"installed_on": {"installé sur", "a installé"},
	"covered_by":   {"couvert par", "couvre"},
	"located_in":   {"situé dans", "contient"},
	"provided_by":  {"fourni par", "fournit"},
}

// Settings : réglages de la CMDB.
type Settings struct {
	MissingDays        int      `json:"missing_days"`         // machine absente de l'inventaire → « à vérifier »
	ExpiryThresholds   []int    `json:"expiry_thresholds"`    // jours avant échéance
	ExpiryChannelIDs   []string `json:"expiry_channel_ids"`   // canaux d'alerte (L13)
	SyncUnknownDevices bool     `json:"sync_unknown_devices"` // ignoré depuis 1.5.1 (gardé pour la compatibilité de l'API)
}

func defaultSettings() Settings {
	return Settings{MissingDays: 30, ExpiryThresholds: []int{60, 30, 7, 0}, ExpiryChannelIDs: []string{}}
}

func (f *feature) settings(ctx context.Context) Settings {
	s := defaultSettings()
	_, _ = core.GetSetting(ctx, f.d.DB, "cmdb", &s)
	if s.MissingDays <= 0 {
		s.MissingDays = 30
	}
	if s.ExpiryChannelIDs == nil {
		s.ExpiryChannelIDs = []string{}
	}
	return s
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d, svc: &Service{d: d}}
	d.Provide("cmdb", f.svc)
	d.Hub.HandleReport("inventory", func(ctx context.Context, machineID string, _ json.RawMessage) {
		// L'inventaire est d'abord enregistré par le lot L6 ; on rapproche ensuite.
		go func() {
			time.Sleep(3 * time.Second)
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			if _, err := f.syncMachine(c, machineID); err != nil {
				d.Log.Warn("cmdb : synchronisation de la machine", "machine", machineID, "err", err)
			}
		}()
	})

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("cmdb.read"))
		r.Get("/api/cmdb/summary", f.summary)
		r.Get("/api/cmdb/classes", f.listClasses)
		r.Get("/api/cmdb/cis", f.listCIs)
		r.Get("/api/cmdb/cis/export.csv", f.exportCSV)
		r.Get("/api/cmdb/cis/{id}", f.getCI)
		r.Get("/api/cmdb/cis/{id}/history", f.history)
		r.Get("/api/cmdb/cis/{id}/relations", f.relations)
		r.Get("/api/cmdb/relations/direction", f.relationDirection)
		r.Get("/api/cmdb/cis/{id}/impact", f.impact)
		r.Get("/api/cmdb/cis/{id}/qr.png", f.qr)
		r.Get("/api/cmdb/machines/{id}/ci", f.machineCI)
		r.Get("/api/cmdb/duplicates", f.listDuplicates)
		r.Get("/api/cmdb/contacts", f.listContacts)
		r.Get("/api/cmdb/contacts/export.csv", f.exportContacts)
		r.Get("/api/cmdb/contacts/{id}", f.getContact)
		r.Get("/api/cmdb/licenses", f.licenses)
		r.Get("/api/cmdb/licenses/{id}/installations", f.licenseInstallations)
		r.Get("/api/cmdb/expiring", f.expiring)
		r.Get("/api/cmdb/settings", f.getSettings)
		r.Get("/api/cmdb/device-cis", f.deviceCIs)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("cmdb.write"))
		r.Post("/api/cmdb/cis", f.createCI)
		r.Post("/api/cmdb/cis/import", f.importCSV)
		r.Put("/api/cmdb/cis/{id}", f.updateCI)
		r.Post("/api/cmdb/cis/{id}/duplicate", f.duplicateCI)
		r.Post("/api/cmdb/cis/{id}/confirm-owner", f.confirmOwner)
		r.Post("/api/cmdb/cis/{id}/contacts", f.addCIContact)
		r.Delete("/api/cmdb/cis/{id}/contacts/{contact}", f.removeCIContact)
		r.Post("/api/cmdb/relations", f.createRelation)
		r.Put("/api/cmdb/relations/{id}", f.directRelation)
		r.Delete("/api/cmdb/relations/{id}", f.deleteRelation)
		r.Post("/api/cmdb/duplicates/{id}/merge", f.mergeDuplicate)
		r.Post("/api/cmdb/duplicates/{id}/ignore", f.ignoreDuplicate)
		r.Post("/api/cmdb/classes", f.createClass)
		r.Put("/api/cmdb/classes/{id}", f.updateClass)
		r.Post("/api/cmdb/contacts", f.saveContact)
		r.Post("/api/cmdb/contacts/import", f.importContacts)
		r.Put("/api/cmdb/contacts/{id}", f.saveContact)
		r.Post("/api/cmdb/sync", f.syncNow)
		r.Post("/api/cmdb/device-cis", f.addDevice)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/cmdb/settings", f.putSettings)
		r.Delete("/api/cmdb/cis/{id}", f.deleteCI)
		r.Delete("/api/cmdb/contacts/{id}", f.deleteContact)
		r.Get("/api/cmdb/contacts/{id}/gdpr-export", f.gdprExport)
		r.Post("/api/cmdb/contacts/{id}/anonymize", f.anonymizeContact)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	f := &feature{d: d, svc: &Service{d: d}}
	d.Every(ctx, "cmdb.sync", 15*time.Second, 10*time.Minute, f.syncAll)
	d.Every(ctx, "cmdb.expiry", 2*time.Minute, time.Hour, f.checkExpiry)
}

// ---------- Modèle ----------

// Field : champ propre à une classe.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text | textarea | number | date | bool | select | url
	Options  []string `json:"options,omitempty"`
	Required bool     `json:"required,omitempty"`
	Builtin  bool     `json:"builtin,omitempty"`
}

// Class : classe de CI.
type Class struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Family   string  `json:"family"`
	Builtin  bool    `json:"builtin"`
	Fields   []Field `json:"fields"`
	Position int     `json:"position"`
	Count    int     `json:"count"`
}

// CI : élément de configuration.
type CI struct {
	ID             string            `json:"id"`
	Number         int64             `json:"number"`
	Ref            string            `json:"ref"`
	ClassID        string            `json:"class_id"`
	ClassLabel     string            `json:"class_label"`
	Family         string            `json:"family"`
	Name           string            `json:"name"`
	Status         string            `json:"status"`
	ToCheck        bool              `json:"to_check"`
	SiteID         *string           `json:"site_id"`
	SiteName       *string           `json:"site_name"`
	OwnerContactID *string           `json:"owner_contact_id"`
	OwnerName      *string           `json:"owner_name"`
	SuggestedUser  string            `json:"suggested_user"`
	Criticality    string            `json:"criticality"`
	Manufacturer   string            `json:"manufacturer"`
	Model          string            `json:"model"`
	Serial         string            `json:"serial"`
	AssetTag       string            `json:"asset_tag"`
	IP             string            `json:"ip"`
	MACs           []string          `json:"macs"`
	MachineID      *string           `json:"machine_id"`
	DeviceID       *string           `json:"device_id"`
	MachineKey     string            `json:"machine_key"`
	RackU          *int              `json:"rack_u"`
	RackHeight     *int              `json:"rack_height"`
	Attrs          map[string]any    `json:"attrs"`
	Sources        map[string]string `json:"sources"`
	Description    string            `json:"description"`
	LastAutoAt     *time.Time        `json:"last_auto_at"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
	Online         *bool             `json:"online"`
	GroupID        *string           `json:"-"`
	OpenTickets    int               `json:"open_tickets"`
}

// Ref formate le numéro d'un CI.
func Ref(n int64) string { return fmt.Sprintf("CI-%06d", n) }

var ciCols = `c.id::text, c.number, c.class_id, ` + KindSQL("k", "c") + `, k.family, c.name, c.status, c.to_check, c.site_id::text, s.name,
	c.owner_contact_id::text, ct.name, c.suggested_user, c.criticality, c.manufacturer, c.model, c.serial, c.asset_tag, c.ip, c.macs,
	c.machine_id::text, c.device_id::text, c.machine_key, c.rack_u, c.rack_height, c.attrs, c.sources, c.description, c.last_auto_at,
	c.created_at, c.updated_at, m.online, m.group_id::text,
	(SELECT count(*) FROM ticket_cis tc JOIN tickets t ON t.id=tc.ticket_id WHERE tc.ci_id=c.id AND t.status_category NOT IN ('resolved','closed'))`

const ciFrom = ` FROM cis c JOIN cmdb_classes k ON k.id=c.class_id LEFT JOIN sites s ON s.id=c.site_id
	LEFT JOIN contacts ct ON ct.id=c.owner_contact_id LEFT JOIN machines m ON m.id=c.machine_id`

func scanCI(row pgx.Row) (CI, error) {
	var c CI
	var attrs, sources []byte
	err := row.Scan(&c.ID, &c.Number, &c.ClassID, &c.ClassLabel, &c.Family, &c.Name, &c.Status, &c.ToCheck, &c.SiteID, &c.SiteName,
		&c.OwnerContactID, &c.OwnerName, &c.SuggestedUser, &c.Criticality, &c.Manufacturer, &c.Model, &c.Serial, &c.AssetTag, &c.IP, &c.MACs,
		&c.MachineID, &c.DeviceID, &c.MachineKey, &c.RackU, &c.RackHeight, &attrs, &sources, &c.Description, &c.LastAutoAt,
		&c.CreatedAt, &c.UpdatedAt, &c.Online, &c.GroupID, &c.OpenTickets)
	if err != nil {
		return c, err
	}
	c.Ref = Ref(c.Number)
	_ = json.Unmarshal(attrs, &c.Attrs)
	_ = json.Unmarshal(sources, &c.Sources)
	c.Attrs = core.NonNilMap(c.Attrs)
	c.Sources = core.NonNilMap(c.Sources)
	c.MACs = core.NonNil(c.MACs)
	return c, nil
}

// ScopeSQL : un compte limité à des groupes ne voit que les CI sans machine et
// ceux dont la machine est dans son périmètre.
func ScopeSQL(p *rbac.Principal, args *[]any) string {
	if p.Unrestricted() {
		return "TRUE"
	}
	return "(c.machine_id IS NULL OR " + p.Scope("m.group_id", args) + ")"
}

// LoadCI lit un CI (contrôle de périmètre inclus).
func LoadCI(ctx context.Context, d *deps.Deps, p *rbac.Principal, id string) (CI, error) {
	args := []any{id}
	scope := ScopeSQL(p, &args)
	c, err := scanCI(d.DB.QueryRow(ctx, `SELECT `+ciCols+ciFrom+` WHERE c.id::text=$1 AND `+scope, args...))
	if core.IsNoRows(err) {
		return c, core.ErrNotFound("Élément de configuration introuvable")
	}
	return c, err
}

func (f *feature) loadClasses(ctx context.Context) (map[string]Class, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT k.id, k.label, k.family, k.builtin, k.fields, k.position,
		(SELECT count(*) FROM cis WHERE class_id=k.id AND status <> 'retired') FROM cmdb_classes k`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Class{}
	for rows.Next() {
		var c Class
		var raw []byte
		if err := rows.Scan(&c.ID, &c.Label, &c.Family, &c.Builtin, &raw, &c.Position, &c.Count); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &c.Fields)
		c.Fields = core.NonNil(c.Fields)
		out[c.ID] = c
	}
	return out, rows.Err()
}

// ---------- Classes ----------

func (f *feature) listClasses(w http.ResponseWriter, r *http.Request) {
	m, err := f.loadClasses(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := make([]Class, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Class) int { return a.Position - b.Position })
	core.OK(w, out)
}

var fieldTypes = []string{"text", "textarea", "number", "date", "bool", "select", "url"}
var families = []string{"materiel", "logiciel", "contrat", "service", "emplacement", "tiers"}

func validFields(fields []Field) error {
	seen := map[string]bool{}
	for _, fl := range fields {
		k := strings.TrimSpace(fl.Key)
		if k == "" || strings.ContainsAny(k, " .\"'") {
			return core.ErrBadRequest("Clé de champ invalide : « " + fl.Key + " » (lettres, chiffres, _)")
		}
		if seen[k] {
			return core.ErrBadRequest("Champ en double : " + k)
		}
		seen[k] = true
		if !slices.Contains(fieldTypes, fl.Type) {
			return core.ErrBadRequest("Type de champ inconnu : " + fl.Type)
		}
		if fl.Type == "select" && len(fl.Options) == 0 {
			return core.ErrBadRequest("Le champ « " + fl.Label + " » doit proposer au moins une option")
		}
	}
	return nil
}

func (f *feature) createClass(w http.ResponseWriter, r *http.Request) {
	var in Class
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.ID = strings.ToLower(strings.TrimSpace(in.ID))
	if in.ID == "" || strings.ContainsAny(in.ID, " ./") || strings.TrimSpace(in.Label) == "" {
		core.Fail(w, r, core.ErrBadRequest("Identifiant et libellé obligatoires (identifiant sans espace)"))
		return
	}
	if !slices.Contains(families, in.Family) {
		core.Fail(w, r, core.ErrBadRequest("Famille inconnue"))
		return
	}
	for i := range in.Fields {
		in.Fields[i].Builtin = false
	}
	if err := validFields(in.Fields); err != nil {
		core.Fail(w, r, err)
		return
	}
	fields, _ := json.Marshal(core.NonNil(in.Fields))
	if _, err := f.d.DB.Exec(r.Context(), `INSERT INTO cmdb_classes(id, label, family, fields, position) VALUES ($1,$2,$3,$4,200)`,
		in.ID, strings.TrimSpace(in.Label), in.Family, fields); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "cmdb.class_create", in.ID, "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": in.ID})
}

// updateClass : libellé et champs personnalisés (les champs livrés ne peuvent pas être retirés).
func (f *feature) updateClass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Label  string  `json:"label"`
		Fields []Field `json:"fields"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	classes, err := f.loadClasses(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cl, ok := classes[chi.URLParam(r, "id")]
	if !ok {
		core.Fail(w, r, core.ErrNotFound("Classe introuvable"))
		return
	}
	builtin := map[string]Field{}
	for _, fl := range cl.Fields {
		if fl.Builtin {
			builtin[fl.Key] = fl
		}
	}
	out := []Field{}
	for _, fl := range in.Fields {
		if b, ok := builtin[fl.Key]; ok {
			out = append(out, b) // un champ livré reste tel quel
			delete(builtin, fl.Key)
			continue
		}
		fl.Builtin = false
		out = append(out, fl)
	}
	for _, b := range cl.Fields {
		if _, missing := builtin[b.Key]; missing {
			out = append(out, b)
		}
	}
	if err := validFields(out); err != nil {
		core.Fail(w, r, err)
		return
	}
	label := strings.TrimSpace(in.Label)
	if label == "" {
		label = cl.Label
	}
	raw, _ := json.Marshal(out)
	if _, err := f.d.DB.Exec(r.Context(), `UPDATE cmdb_classes SET label=$2, fields=$3 WHERE id=$1`, cl.ID, label, raw); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "cmdb.class_update", cl.ID, "", map[string]any{"label": label, "fields": out}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Liste et fiche ----------

func ciFilter(r *http.Request, p *rbac.Principal) (string, []any) {
	q := r.URL.Query()
	args := []any{}
	conds := []string{ScopeSQL(p, &args)}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args))))
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		if n, ok := parseRef(v); ok {
			add("c.number = $?", n)
		} else {
			add(`(c.name ILIKE $? OR c.serial ILIKE $? OR c.asset_tag ILIKE $? OR c.ip ILIKE $? OR c.model ILIKE $? OR ct.name ILIKE $?)`, core.LikePattern(v))
		}
	}
	if v := q.Get("class"); v != "" {
		add("c.class_id = ANY(string_to_array($?, ','))", v)
	}
	if v := q.Get("type"); v != "" {
		add("c.attrs->>'device_type' = $?", v)
	}
	if v := q.Get("family"); v != "" {
		add("k.family = $?", v)
	}
	switch v := q.Get("status"); v {
	case "":
		conds = append(conds, "c.status <> 'retired'")
	case "all":
	default:
		add("c.status = $?", v)
	}
	if q.Get("to_check") == "1" {
		conds = append(conds, "c.to_check")
	}
	if v := q.Get("site_id"); v != "" {
		add("c.site_id::text = $?", v)
	}
	if v := q.Get("owner_id"); v != "" {
		add("c.owner_contact_id::text = $?", v)
	}
	if v := q.Get("criticality"); v != "" {
		add("c.criticality = $?", v)
	}
	if v := q.Get("ids"); v != "" {
		add("c.id::text = ANY(string_to_array($?, ','))", v)
	}
	return strings.Join(conds, " AND "), args
}

func parseRef(s string) (int64, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "CI-") {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimLeft(s[3:], "0"), 10, 64)
	return n, err == nil
}

func ciOrder(r *http.Request) string {
	cols := map[string]string{"name": "lower(c.name)", "ref": "c.number", "class": "lower(" + KindSQL("k", "c") + ")", "status": "c.status", "site": "s.name",
		"owner": "ct.name", "criticality": "array_position(ARRAY['critical','high','medium','low'], c.criticality)", "updated_at": "c.updated_at"}
	col, ok := cols[r.URL.Query().Get("sort")]
	if !ok {
		col = "lower(c.name)"
	}
	dir := "ASC"
	if r.URL.Query().Get("dir") == "desc" {
		dir = "DESC"
	}
	return " ORDER BY " + col + " " + dir + " NULLS LAST, c.number"
}

func (f *feature) listCIs(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	where, args := ciFilter(r, p)
	page := core.ParsePage(r)
	var total int
	if err := f.d.DB.QueryRow(r.Context(), `SELECT count(*)`+ciFrom+` WHERE `+where, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+ciCols+ciFrom+` WHERE `+where+ciOrder(r)+
		fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []CI{}
	for rows.Next() {
		c, err := scanCI(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		items = append(items, c)
	}
	core.OK(w, core.NewPaged(items, total, page))
}

func (f *feature) getCI(w http.ResponseWriter, r *http.Request) {
	c, err := LoadCI(r.Context(), f.d, rbac.From(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	classes, _ := f.loadClasses(r.Context())
	contacts := []map[string]any{}
	rows, err := f.d.DB.Query(r.Context(), `SELECT ct.id::text, ct.name, ct.email FROM ci_contacts cc JOIN contacts ct ON ct.id=cc.contact_id WHERE cc.ci_id=$1 ORDER BY ct.name`, c.ID)
	if err == nil {
		for rows.Next() {
			var id, name, email string
			if rows.Scan(&id, &name, &email) == nil {
				contacts = append(contacts, map[string]any{"id": id, "name": name, "email": email})
			}
		}
		rows.Close()
	}
	// Suggestion d'utilisateur principal : contact dont l'identifiant correspond.
	var suggestion map[string]any
	if c.OwnerContactID == nil && c.SuggestedUser != "" {
		var id, name string
		if f.d.DB.QueryRow(r.Context(), `SELECT id::text, name FROM contacts WHERE active AND username <> '' AND lower(username) = lower($1) LIMIT 1`,
			bareUser(c.SuggestedUser)).Scan(&id, &name) == nil {
			suggestion = map[string]any{"id": id, "name": name}
		}
	}
	core.OK(w, map[string]any{"ci": c, "class": classes[c.ClassID], "contacts": contacts, "owner_suggestion": suggestion})
}

// bareUser retire le domaine (DOMAINE\nom, nom@domaine).
func bareUser(u string) string {
	u = strings.TrimSpace(u)
	if i := strings.LastIndex(u, `\`); i >= 0 {
		u = u[i+1:]
	}
	if i := strings.Index(u, "@"); i >= 0 {
		u = u[:i]
	}
	return u
}

func (f *feature) machineCI(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	mid := chi.URLParam(r, "id")
	if err := rbac.CheckMachine(r.Context(), f.d.DB, p, mid); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.svc.MachineCI(r.Context(), mid)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	c, err := LoadCI(r.Context(), f.d, p, id)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, c)
}

func (f *feature) history(w http.ResponseWriter, r *http.Request) {
	c, err := LoadCI(r.Context(), f.d, rbac.From(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	rows, err := f.d.DB.Query(r.Context(), `SELECT id, ts, username, action, field, old_value, new_value, source FROM ci_history
		WHERE ci_id=$1 ORDER BY ts DESC, id DESC LIMIT 500`, c.ID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var ts time.Time
		var user, action, field, oldV, newV, source string
		if rows.Scan(&id, &ts, &user, &action, &field, &oldV, &newV, &source) == nil {
			out = append(out, map[string]any{"id": id, "ts": ts, "username": user, "action": action, "field": field, "old": oldV, "new": newV, "source": source})
		}
	}
	core.OK(w, out)
}

func (f *feature) summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	args := []any{}
	scope := ScopeSQL(p, &args)
	out := map[string]any{}
	var total, toCheck, noOwner int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.to_check),
		count(*) FILTER (WHERE c.owner_contact_id IS NULL AND k.family='materiel' AND c.class_id='workstation')`+ciFrom+` WHERE c.status<>'retired' AND `+scope, args...).
		Scan(&total, &toCheck, &noOwner)
	var dups int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ci_duplicates WHERE state='open'`).Scan(&dups)
	byStatus := map[string]int{}
	if rows, err := f.d.DB.Query(ctx, `SELECT c.status, count(*)`+ciFrom+` WHERE `+scope+` GROUP BY 1`, args...); err == nil {
		for rows.Next() {
			var s string
			var n int
			if rows.Scan(&s, &n) == nil {
				byStatus[s] = n
			}
		}
		rows.Close()
	}
	exp, _ := f.expiringItems(ctx, 60)
	lic, _ := f.licenseRows(ctx)
	over := 0
	for _, l := range lic {
		if l.Installed > l.Seats {
			over++
		}
	}
	out["total"], out["to_check"], out["without_owner"], out["duplicates"] = total, toCheck, noOwner, dups
	out["by_status"], out["expiring"], out["licenses_over"] = byStatus, len(exp), over
	core.OK(w, out)
}

// ---------- Écriture ----------

// CIInput : champs modifiables (nil = inchangé). Une chaîne vide efface les
// références facultatives (site, utilisateur principal).
type CIInput struct {
	ClassID        *string         `json:"class_id"`
	Name           *string         `json:"name"`
	Status         *string         `json:"status"`
	SiteID         *string         `json:"site_id"`
	OwnerContactID *string         `json:"owner_contact_id"`
	Criticality    *string         `json:"criticality"`
	Manufacturer   *string         `json:"manufacturer"`
	Model          *string         `json:"model"`
	Serial         *string         `json:"serial"`
	AssetTag       *string         `json:"asset_tag"`
	IP             *string         `json:"ip"`
	RackU          *int            `json:"rack_u"`
	RackHeight     *int            `json:"rack_height"`
	Attrs          map[string]any  `json:"attrs"`
	Description    *string         `json:"description"`
	Relations      []RelationInput `json:"relations,omitempty"` // à la création uniquement
}

func nullable(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

// checkAttrs valide les attributs propres à la classe.
func checkAttrs(cl Class, attrs map[string]any, creating bool, existing map[string]any) error {
	byKey := map[string]Field{}
	for _, fl := range cl.Fields {
		byKey[fl.Key] = fl
	}
	for k, v := range attrs {
		fl, ok := byKey[k]
		if !ok {
			return core.ErrBadRequest("Champ inconnu pour la classe « " + cl.Label + " » : " + k)
		}
		if v == nil || v == "" {
			continue
		}
		switch fl.Type {
		case "number":
			switch n := v.(type) {
			case float64:
			case string:
				if _, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", "."), 64); err != nil {
					return core.ErrBadRequest("« " + fl.Label + " » doit être un nombre")
				}
			default:
				return core.ErrBadRequest("« " + fl.Label + " » doit être un nombre")
			}
		case "date":
			s, _ := v.(string)
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return core.ErrBadRequest("« " + fl.Label + " » doit être une date (AAAA-MM-JJ)")
			}
		case "bool":
			if _, ok := v.(bool); !ok {
				return core.ErrBadRequest("« " + fl.Label + " » doit être vrai ou faux")
			}
		case "select":
			s, _ := v.(string)
			if !slices.Contains(fl.Options, s) {
				return core.ErrBadRequest("Valeur non proposée pour « " + fl.Label + " » : " + s)
			}
		default:
			if _, ok := v.(string); !ok {
				return core.ErrBadRequest("« " + fl.Label + " » doit être un texte")
			}
		}
	}
	if creating {
		for _, fl := range cl.Fields {
			if !fl.Required {
				continue
			}
			v, ok := attrs[fl.Key]
			if !ok && existing != nil {
				v, ok = existing[fl.Key]
			}
			if !ok || v == nil || v == "" {
				return core.ErrBadRequest("Champ obligatoire : " + fl.Label)
			}
		}
	}
	return nil
}

func (f *feature) createCI(w http.ResponseWriter, r *http.Request) {
	var in CIInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	id, err := f.svc.Create(r.Context(), in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

// Create enregistre un CI saisi à la main (exposé aux autres fonctionnalités :
// placement d'un équipement non découvert depuis l'éditeur de schéma).
func (s *Service) Create(ctx context.Context, in CIInput) (string, error) {
	f := &feature{d: s.d, svc: s}
	if in.ClassID == nil || in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return "", core.ErrBadRequest("Classe et nom obligatoires")
	}
	classes, err := f.loadClasses(ctx)
	if err != nil {
		return "", err
	}
	cl, ok := classes[*in.ClassID]
	if !ok {
		return "", core.ErrBadRequest("Classe inconnue")
	}
	if in.Attrs == nil {
		in.Attrs = map[string]any{}
	}
	if err := checkAttrs(cl, in.Attrs, true, nil); err != nil {
		return "", err
	}
	status := "in_service"
	if in.Status != nil {
		status = *in.Status
	}
	if !slices.Contains(Statuses, status) {
		return "", core.ErrBadRequest("Statut inconnu")
	}
	crit := "medium"
	if in.Criticality != nil {
		crit = *in.Criticality
	}
	if !slices.Contains(Criticalities, crit) {
		return "", core.ErrBadRequest("Criticité inconnue")
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	sources := map[string]string{}
	for _, k := range []string{"name", "serial", "manufacturer", "model", "ip", "site_id"} {
		sources[k] = "manuel"
	}
	for k := range in.Attrs {
		sources["attrs."+k] = "manuel"
	}
	attrs, _ := json.Marshal(in.Attrs)
	src, _ := json.Marshal(sources)
	var id string
	err = pgx.BeginFunc(ctx, s.d.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO cis(class_id, name, status, site_id, owner_contact_id, criticality, manufacturer, model, serial,
			asset_tag, ip, rack_u, rack_height, attrs, sources, description)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id::text`,
			cl.ID, str(in.Name), status, nullable(in.SiteID), nullable(in.OwnerContactID), crit, str(in.Manufacturer), str(in.Model), str(in.Serial),
			str(in.AssetTag), str(in.IP), in.RackU, in.RackHeight, attrs, src, str(in.Description)).Scan(&id); err != nil {
			return err
		}
		if err := addHistory(ctx, tx, id, "create", "", "", str(in.Name), "manuel"); err != nil {
			return err
		}
		for _, rel := range in.Relations {
			rel.SourceID = strings.ReplaceAll(rel.SourceID, "$self", id)
			rel.TargetID = strings.ReplaceAll(rel.TargetID, "$self", id)
			if _, err := insertRelation(ctx, tx, rel); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := s.d.Audit.Record(ctx, "cmdb.ci_create", str(in.Name), "", map[string]any{"id": id, "class": cl.ID}); err != nil {
		return id, err
	}
	if c, err := LoadCI(ctx, s.d, systemPrincipal, id); err == nil {
		s.d.Publish(ctx, "ci.created", map[string]any{"ci": c})
	}
	return id, nil
}

func addHistory(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconnTag, error)
}, ciID, action, field, oldV, newV, source string) error {
	user := core.ActorFrom(ctx).Username
	_, err := q.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, old_value, new_value, source) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		ciID, user, action, field, truncate(oldV, 500), truncate(newV, 500), source)
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func asText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "oui"
		}
		return "non"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// nameOverridable : le nom trouvé par la découverte ou le SNMP (souvent une simple
// IP) n'est qu'une proposition. Une fois saisi, il devient « manuel » et la
// synchronisation n'y touche plus. Le nom d'une machine avec agent reste le sien.
func nameOverridable(field, source string) bool {
	return field == "name" && (source == "auto:decouverte" || source == "auto:snmp")
}

// inheritAttrs : attributs gardés lors d'un changement de classe. Ceux que la
// nouvelle classe ne connaît pas, ou n'accepte pas (type d'une autre liste), tombent.
func inheritAttrs(cl Class, attrs map[string]any) (kept map[string]any, dropped []string) {
	kept = map[string]any{}
	for k, v := range attrs {
		if checkAttrs(cl, map[string]any{k: v}, false, nil) == nil {
			kept[k] = v
		} else {
			dropped = append(dropped, k)
		}
	}
	slices.Sort(dropped)
	return kept, dropped
}

func (f *feature) updateCI(w http.ResponseWriter, r *http.Request) {
	var in CIInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	classes, err := f.loadClasses(ctx)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	classID := c.ClassID
	if in.ClassID != nil && *in.ClassID != c.ClassID {
		if _, ok := classes[*in.ClassID]; !ok {
			core.Fail(w, r, core.ErrBadRequest("Classe inconnue"))
			return
		}
		if c.MachineID != nil {
			core.Fail(w, r, core.ErrBadRequest("La classe de cette machine est déduite de son système par l'agent : elle ne peut pas être modifiée ici"))
			return
		}
		classID = *in.ClassID
	}
	cl := classes[classID]

	type change struct{ field, col, old, new string }
	var changes []change
	sets := []string{}
	args := []any{c.ID}
	set := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", col, len(args)))
	}
	sources := c.Sources
	auto := func(field string) bool { return strings.HasPrefix(sources[field], "auto:") }
	text := func(field string, p *string, cur string) error {
		if p == nil || strings.TrimSpace(*p) == cur {
			return nil
		}
		if field == "name" && sources[field] == "auto:inventaire" {
			return core.ErrBadRequest("Le nom de cette machine est celui de l'ordinateur, lu par l'agent : il ne peut pas être modifié ici")
		}
		if auto(field) && !nameOverridable(field, sources[field]) {
			return core.ErrBadRequest("Le champ « " + field + " » est alimenté automatiquement (" + sources[field] + ") et ne peut pas être modifié")
		}
		v := strings.TrimSpace(*p)
		if field == "name" && v == "" {
			return core.ErrBadRequest("Le nom est obligatoire")
		}
		set(field, v)
		sources[field] = "manuel"
		changes = append(changes, change{field, field, cur, v})
		return nil
	}
	for _, t := range []struct {
		field string
		p     *string
		cur   string
	}{{"name", in.Name, c.Name}, {"manufacturer", in.Manufacturer, c.Manufacturer}, {"model", in.Model, c.Model},
		{"serial", in.Serial, c.Serial}, {"asset_tag", in.AssetTag, c.AssetTag}, {"ip", in.IP, c.IP}, {"description", in.Description, c.Description}} {
		if err := text(t.field, t.p, t.cur); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if classID != c.ClassID {
		set("class_id", classID)
		changes = append(changes, change{"class_id", "", classes[c.ClassID].Label, cl.Label})
	}
	if in.Status != nil && *in.Status != c.Status {
		if !slices.Contains(Statuses, *in.Status) {
			core.Fail(w, r, core.ErrBadRequest("Statut inconnu"))
			return
		}
		set("status", *in.Status)
		changes = append(changes, change{"status", "", c.Status, *in.Status})
	}
	if in.Criticality != nil && *in.Criticality != c.Criticality {
		if !slices.Contains(Criticalities, *in.Criticality) {
			core.Fail(w, r, core.ErrBadRequest("Criticité inconnue"))
			return
		}
		set("criticality", *in.Criticality)
		changes = append(changes, change{"criticality", "", c.Criticality, *in.Criticality})
	}
	ptr := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	if in.SiteID != nil && *in.SiteID != ptr(c.SiteID) {
		if auto("site_id") {
			core.Fail(w, r, core.ErrBadRequest("Le site est déduit du groupe de la machine (modifiez le groupe de la machine)"))
			return
		}
		set("site_id", nullable(in.SiteID))
		sources["site_id"] = "manuel"
		changes = append(changes, change{"site_id", "", ptr(c.SiteName), *in.SiteID})
	}
	if in.OwnerContactID != nil && *in.OwnerContactID != ptr(c.OwnerContactID) {
		set("owner_contact_id", nullable(in.OwnerContactID))
		changes = append(changes, change{"owner_contact_id", "", ptr(c.OwnerName), *in.OwnerContactID})
	}
	if in.RackU != nil {
		v := any(*in.RackU)
		if *in.RackU <= 0 {
			v = nil
		}
		set("rack_u", v)
		changes = append(changes, change{"rack_u", "", intStr(c.RackU), strconv.Itoa(*in.RackU)})
	}
	if in.RackHeight != nil {
		v := any(*in.RackHeight)
		if *in.RackHeight <= 0 {
			v = nil
		}
		set("rack_height", v)
		changes = append(changes, change{"rack_height", "", intStr(c.RackHeight), strconv.Itoa(*in.RackHeight)})
	}
	if in.Attrs != nil || classID != c.ClassID {
		merged := map[string]any{}
		for k, v := range c.Attrs {
			merged[k] = v
		}
		if classID != c.ClassID {
			var dropped []string
			merged, dropped = inheritAttrs(cl, merged)
			for _, k := range dropped {
				delete(sources, "attrs."+k)
				if _, replaced := in.Attrs[k]; !replaced {
					changes = append(changes, change{"attrs." + k, "", asText(c.Attrs[k]), ""})
				}
			}
		}
		for k, v := range in.Attrs {
			if asText(v) == asText(c.Attrs[k]) {
				continue
			}
			if auto("attrs." + k) {
				core.Fail(w, r, core.ErrBadRequest("Le champ « "+k+" » est alimenté automatiquement et ne peut pas être modifié"))
				return
			}
			if v == nil || v == "" {
				delete(merged, k)
			} else {
				merged[k] = v
			}
			sources["attrs."+k] = "manuel"
			changes = append(changes, change{"attrs." + k, "", asText(c.Attrs[k]), asText(v)})
		}
		// Changement de classe : on ne garde que les attributs connus de la nouvelle classe.
		known := map[string]bool{}
		for _, fl := range cl.Fields {
			known[fl.Key] = true
		}
		for k := range merged {
			if !known[k] {
				delete(merged, k)
			}
		}
		if err := checkAttrs(cl, merged, false, nil); err != nil {
			core.Fail(w, r, err)
			return
		}
		raw, _ := json.Marshal(merged)
		set("attrs", raw)
	}
	if len(sets) == 0 {
		core.OK(w, map[string]any{"ok": true, "changes": 0})
		return
	}
	src, _ := json.Marshal(sources)
	set("sources", src)
	err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE cis SET `+strings.Join(sets, ", ")+`, updated_at=now() WHERE id=$1`, args...); err != nil {
			return err
		}
		for _, ch := range changes {
			action := "update"
			if ch.field == "status" {
				action = "status"
			}
			if err := addHistory(ctx, tx, c.ID, action, ch.field, ch.old, ch.new, "manuel"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	detail := map[string]any{}
	for _, ch := range changes {
		detail[ch.field] = map[string]string{"old": ch.old, "new": ch.new}
	}
	mid := ""
	if c.MachineID != nil {
		mid = *c.MachineID
	}
	if err := f.d.Audit.Record(ctx, "cmdb.ci_update", c.Ref+" "+c.Name, mid, detail); err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(changes) > 0 {
		if c2, err := LoadCI(ctx, f.d, systemPrincipal, c.ID); err == nil {
			f.d.Publish(ctx, "ci.updated", map[string]any{"ci": c2, "changes": changes})
		}
	}
	core.OK(w, map[string]any{"ok": true, "changes": len(changes)})
}

func intStr(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

func (f *feature) duplicateCI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	name := c.Name + " (copie)"
	status := "stock"
	in := CIInput{ClassID: &c.ClassID, Name: &name, Status: &status, SiteID: c.SiteID, Criticality: &c.Criticality,
		Manufacturer: &c.Manufacturer, Model: &c.Model, Description: &c.Description, Attrs: map[string]any{}}
	// Les champs automatiques (propres à la machine d'origine) ne sont pas recopiés.
	for k, v := range c.Attrs {
		if !strings.HasPrefix(c.Sources["attrs."+k], "auto:") {
			in.Attrs[k] = v
		}
	}
	id, err := f.svc.Create(ctx, in)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) confirmOwner(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ContactID string `json:"contact_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var name string
	if err := f.d.DB.QueryRow(ctx, `SELECT name FROM contacts WHERE id::text=$1`, in.ContactID).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	err = pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE cis SET owner_contact_id=$2, updated_at=now() WHERE id=$1`, c.ID, in.ContactID); err != nil {
			return err
		}
		return addHistory(ctx, tx, c.ID, "update", "owner_contact_id", "", name, "manuel")
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.ci_owner", c.Ref+" "+c.Name, "", map[string]any{"contact": name}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) addCIContact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ContactID string `json:"contact_id"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(ctx, `INSERT INTO ci_contacts(ci_id, contact_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, c.ID, in.ContactID); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, new_value) VALUES ($1,$2,'relation','used_by',
		(SELECT name FROM contacts WHERE id::text=$3))`, c.ID, core.ActorFrom(ctx).Username, in.ContactID)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) removeCIContact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM ci_contacts WHERE ci_id=$1 AND contact_id::text=$2`, c.ID, chi.URLParam(r, "contact")); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) deleteCI(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var tickets int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM ticket_cis WHERE ci_id=$1`, c.ID).Scan(&tickets)
	if tickets > 0 || c.MachineID != nil {
		core.Fail(w, r, core.ErrConflict("Ce CI est lié à des tickets ou à une machine : passez-le au statut « retiré » pour conserver l'historique"))
		return
	}
	if _, err := f.d.DB.Exec(ctx, `DELETE FROM cis WHERE id=$1`, c.ID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.ci_delete", c.Ref+" "+c.Name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	f.d.Publish(ctx, "ci.deleted", map[string]any{"ci": map[string]any{"id": c.ID, "ref": c.Ref, "name": c.Name}})
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) getSettings(w http.ResponseWriter, r *http.Request) {
	core.OK(w, f.settings(r.Context()))
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.MissingDays < 1 || in.MissingDays > 365 {
		core.Fail(w, r, core.ErrBadRequest("Délai d'absence entre 1 et 365 jours"))
		return
	}
	in.ExpiryThresholds = core.NonNil(in.ExpiryThresholds)
	in.ExpiryChannelIDs = core.NonNil(in.ExpiryChannelIDs)
	if err := core.SetSetting(r.Context(), f.d.DB, "cmdb", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "cmdb.settings", "", "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, in)
}

func (f *feature) syncNow(w http.ResponseWriter, r *http.Request) {
	f.syncAll(context.WithoutCancel(r.Context()))
	core.OK(w, map[string]any{"ok": true})
}

// systemPrincipal : relecture sans restriction (événements internes, 1.5).
var systemPrincipal = &rbac.Principal{Username: "system", Permissions: []string{"*"}}
