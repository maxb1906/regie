package cmdb

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/features/monitoring"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// ---------- Licences : conformité ----------

// LicenseRow : droits achetés vs installations détectées.
type LicenseRow struct {
	ID        string  `json:"id"`
	Ref       string  `json:"ref"`
	Name      string  `json:"name"`
	Match     string  `json:"software_match"`
	Seats     int     `json:"seats"`
	Installed int     `json:"installed"`
	EndDate   string  `json:"end_date"`
	Status    string  `json:"status"` // ok | over | expired | unused
	Supplier  *string `json:"supplier"`
}

// SoftwarePattern convertit un motif « Office* » en motif ILIKE.
func SoftwarePattern(m string) string {
	m = strings.TrimSpace(m)
	wild := strings.Contains(m, "*")
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	m = strings.ReplaceAll(r.Replace(m), "*", "%")
	if !wild {
		m = "%" + m + "%"
	}
	return m
}

func (f *feature) licenseRows(ctx context.Context) ([]LicenseRow, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT c.id::text, c.number, c.name, coalesce(c.attrs->>'software_match',''), coalesce(c.attrs->>'seats','0'),
		coalesce(c.attrs->>'end_date',''),
		(SELECT s.name FROM ci_relations r JOIN cis s ON s.id=r.target_id WHERE r.source_id=c.id AND r.type='provided_by' LIMIT 1)
		FROM cis c WHERE c.class_id='license' AND c.status<>'retired' ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	var out []LicenseRow
	for rows.Next() {
		var l LicenseRow
		var n int64
		var seats string
		if rows.Scan(&l.ID, &n, &l.Name, &l.Match, &seats, &l.EndDate, &l.Supplier) == nil {
			l.Ref = Ref(n)
			f, _ := strconv.ParseFloat(seats, 64)
			l.Seats = int(f)
			out = append(out, l)
		}
	}
	rows.Close()
	today := time.Now().Format("2006-01-02")
	for i := range out {
		l := &out[i]
		if l.Match != "" {
			_ = f.d.DB.QueryRow(ctx, `SELECT count(DISTINCT s.machine_id) FROM inventory_software s JOIN machines m ON m.id=s.machine_id
				WHERE NOT m.revoked AND s.name ILIKE $1`, SoftwarePattern(l.Match)).Scan(&l.Installed)
		}
		switch {
		case l.EndDate != "" && l.EndDate < today:
			l.Status = "expired"
		case l.Installed > l.Seats:
			l.Status = "over"
		case l.Installed == 0:
			l.Status = "unused"
		default:
			l.Status = "ok"
		}
	}
	return core.NonNil(out), nil
}

func (f *feature) licenses(w http.ResponseWriter, r *http.Request) {
	out, err := f.licenseRows(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

func (f *feature) licenseInstallations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	c, err := LoadCI(ctx, f.d, p, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	match, _ := c.Attrs["software_match"].(string)
	if match == "" {
		core.OK(w, []any{})
		return
	}
	args := []any{SoftwarePattern(match)}
	scope := p.Scope("m.group_id", &args)
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text, m.hostname, s.name, s.version, m.logged_user FROM inventory_software s JOIN machines m ON m.id=s.machine_id
		WHERE NOT m.revoked AND s.name ILIKE $1 AND `+scope+` ORDER BY m.hostname, s.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, host, name, version, user string
		if rows.Scan(&id, &host, &name, &version, &user) == nil {
			out = append(out, map[string]any{"machine_id": id, "hostname": host, "software": name, "version": version, "user": user})
		}
	}
	core.OK(w, out)
}

// ---------- Échéances (contrats, licences, garanties) ----------

// ExpiringItem : échéance à venir.
type ExpiringItem struct {
	ID       string `json:"id"`
	Ref      string `json:"ref"`
	Name     string `json:"name"`
	ClassID  string `json:"class_id"`
	Class    string `json:"class_label"`
	Kind     string `json:"kind"` // contrat | licence | garantie
	EndDate  string `json:"end_date"`
	DaysLeft int    `json:"days_left"`
	Supplier string `json:"supplier"`
}

func (f *feature) expiringItems(ctx context.Context, days int) ([]ExpiringItem, error) {
	rows, err := f.d.DB.Query(ctx, `
		SELECT c.id::text, c.number, c.name, c.class_id, `+KindSQL("k", "c")+`, d.kind, d.end_date,
		  coalesce((SELECT s.name FROM ci_relations r JOIN cis s ON s.id=r.target_id WHERE r.source_id=c.id AND r.type='provided_by' LIMIT 1), '')
		FROM cis c JOIN cmdb_classes k ON k.id=c.class_id,
		LATERAL (SELECT CASE WHEN c.class_id='contract' THEN 'contrat' WHEN c.class_id='license' THEN 'licence' ELSE 'garantie' END AS kind,
		                CASE WHEN c.class_id IN ('contract','license') THEN c.attrs->>'end_date' ELSE c.attrs->>'warranty_end' END AS end_date) d
		WHERE c.status <> 'retired' AND d.end_date ~ '^\d{4}-\d{2}-\d{2}$'
		  AND d.end_date::date <= current_date + $1::int AND d.end_date::date >= current_date - 30
		ORDER BY d.end_date`, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExpiringItem{}
	today := time.Now().Truncate(24 * time.Hour)
	for rows.Next() {
		var it ExpiringItem
		var n int64
		if rows.Scan(&it.ID, &n, &it.Name, &it.ClassID, &it.Class, &it.Kind, &it.EndDate, &it.Supplier) == nil {
			it.Ref = Ref(n)
			if t, err := time.ParseInLocation("2006-01-02", it.EndDate, time.Local); err == nil {
				it.DaysLeft = int(t.Sub(today).Hours() / 24)
			}
			out = append(out, it)
		}
	}
	return out, rows.Err()
}

func (f *feature) expiring(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 730 {
		days = 90
	}
	out, err := f.expiringItems(r.Context(), days)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, out)
}

// checkExpiry envoie une alerte par palier (ex. 60, 30, 7 et 0 jours) sur les
// canaux d'alerte configurés (moteur d'alertes L13).
func (f *feature) checkExpiry(ctx context.Context) {
	st := f.settings(ctx)
	if len(st.ExpiryChannelIDs) == 0 || len(st.ExpiryThresholds) == 0 {
		return
	}
	n, ok := f.d.Service("notifier").(*monitoring.Notifier)
	if !ok {
		return
	}
	maxT := slices.Max(st.ExpiryThresholds)
	items, err := f.expiringItems(ctx, maxT)
	if err != nil {
		return
	}
	th := append([]int{}, st.ExpiryThresholds...)
	slices.Sort(th)
	for _, it := range items {
		// Palier atteint le plus serré (ex. 7 si 5 jours restants).
		tier := -1
		for _, t := range th {
			if it.DaysLeft <= t {
				tier = t
				break
			}
		}
		if tier < 0 || it.DaysLeft < -1 {
			continue
		}
		tag, err := f.d.DB.Exec(ctx, `INSERT INTO ci_expiry_notices(ci_id, end_date, threshold) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, it.ID, it.EndDate, tier)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		sev := "info"
		if it.DaysLeft <= 7 {
			sev = "warning"
		}
		if it.DaysLeft <= 0 {
			sev = "critical"
		}
		when := fmt.Sprintf("dans %d jour(s)", it.DaysLeft)
		if it.DaysLeft <= 0 {
			when = "aujourd'hui ou dépassée"
		}
		msg := fmt.Sprintf("Échéance de %s « %s » (%s) le %s, %s.", it.Kind, it.Name, it.Ref, it.EndDate, when)
		if it.Supplier != "" {
			msg += " Fournisseur : " + it.Supplier + "."
		}
		go n.SendToChannels(context.WithoutCancel(ctx), st.ExpiryChannelIDs, monitoring.Notification{
			Title: "Échéance : " + it.Name, Message: msg, Severity: sev, State: "open",
			URL: strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/cmdb/ci/" + it.ID, Time: time.Now()})
	}
}

// ---------- Étiquettes QR ----------

func (f *feature) qr(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := LoadCI(ctx, f.d, rbac.From(ctx), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	url := strings.TrimRight(f.d.Cfg.PublicURL, "/") + "/cmdb/ci/" + c.ID
	png, err := qrcode.Encode(url, qrcode.Medium, 256)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(png)
}

// ---------- Import / export CSV des CI ----------

var csvBase = []string{"ref", "classe", "nom", "statut", "site", "criticite", "fabricant", "modele", "numero_serie", "etiquette", "ip", "utilisateur", "description"}

func (f *feature) exportCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := rbac.From(ctx)
	where, args := ciFilter(r, p)
	rows, err := f.d.DB.Query(ctx, `SELECT `+ciCols+ciFrom+` WHERE `+where+ciOrder(r)+` LIMIT 50000`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var list []CI
	attrKeys := []string{}
	for rows.Next() {
		c, err := scanCI(rows)
		if err != nil {
			continue
		}
		for k := range c.Attrs {
			if !slices.Contains(attrKeys, k) {
				attrKeys = append(attrKeys, k)
			}
		}
		list = append(list, c)
	}
	rows.Close()
	slices.Sort(attrKeys)
	emails := map[string]string{}
	if rs, err := f.d.DB.Query(ctx, `SELECT id::text, email FROM contacts`); err == nil {
		for rs.Next() {
			var id, e string
			if rs.Scan(&id, &e) == nil {
				emails[id] = e
			}
		}
		rs.Close()
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="cmdb-`+time.Now().Format("20060102")+`.csv"`)
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	head := append([]string{}, csvBase...)
	for _, k := range attrKeys {
		head = append(head, "attr."+k)
	}
	_ = cw.Write(head)
	for _, c := range list {
		owner := ""
		if c.OwnerContactID != nil {
			owner = emails[*c.OwnerContactID]
		}
		rec := []string{c.Ref, c.ClassID, c.Name, c.Status, ptrStr(c.SiteName), c.Criticality, c.Manufacturer, c.Model, c.Serial, c.AssetTag, c.IP, owner, c.Description}
		for _, k := range attrKeys {
			rec = append(rec, asText(c.Attrs[k]))
		}
		for i := range rec {
			rec[i] = csvSafe(rec[i])
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
	_ = f.d.Audit.Record(ctx, "cmdb.export", "", "", map[string]int{"rows": len(list)})
}

// importCSV crée ou met à jour (colonne ref ou numéro de série) des CI saisis à la main.
func (f *feature) importCSV(w http.ResponseWriter, r *http.Request) {
	recs, err := readCSV(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	idx := headerIndex(recs[0])
	for _, need := range []string{"classe", "nom"} {
		if _, ok := idx[need]; !ok {
			core.Fail(w, r, core.ErrBadRequest("Colonne obligatoire manquante : "+need))
			return
		}
	}
	classes, err := f.loadClasses(ctx)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	sites := map[string]string{}
	contacts := map[string]string{}
	if rows, err := f.d.DB.Query(ctx, `SELECT lower(name), id::text FROM sites`); err == nil {
		for rows.Next() {
			var n, id string
			if rows.Scan(&n, &id) == nil {
				sites[n] = id
			}
		}
		rows.Close()
	}
	if rows, err := f.d.DB.Query(ctx, `SELECT lower(email), id::text FROM contacts WHERE email<>''`); err == nil {
		for rows.Next() {
			var n, id string
			if rows.Scan(&n, &id) == nil {
				contacts[n] = id
			}
		}
		rows.Close()
	}
	p := rbac.From(ctx)
	created, updated := 0, 0
	errs := []string{}
	for i, rec := range recs[1:] {
		line := i + 2
		cls, ok := classes[col(rec, idx, "classe")]
		if !ok {
			errs = append(errs, fmt.Sprintf("Ligne %d : classe inconnue « %s »", line, col(rec, idx, "classe")))
			continue
		}
		in := CIInput{ClassID: &cls.ID, Attrs: map[string]any{}}
		strp := func(s string) *string { return &s }
		in.Name = strp(col(rec, idx, "nom"))
		if v := col(rec, idx, "statut"); v != "" {
			in.Status = strp(v)
		}
		if v := col(rec, idx, "criticite"); v != "" {
			in.Criticality = strp(v)
		}
		for _, k := range [][2]string{{"fabricant", "manufacturer"}, {"modele", "model"}, {"numero_serie", "serial"}, {"etiquette", "asset_tag"}, {"ip", "ip"}, {"description", "description"}} {
			if v := col(rec, idx, k[0]); v != "" {
				v := v
				switch k[1] {
				case "manufacturer":
					in.Manufacturer = &v
				case "model":
					in.Model = &v
				case "serial":
					in.Serial = &v
				case "asset_tag":
					in.AssetTag = &v
				case "ip":
					in.IP = &v
				case "description":
					in.Description = &v
				}
			}
		}
		if v := col(rec, idx, "site"); v != "" {
			id, ok := sites[strings.ToLower(v)]
			if !ok {
				errs = append(errs, fmt.Sprintf("Ligne %d : site inconnu « %s »", line, v))
				continue
			}
			in.SiteID = &id
		}
		if v := col(rec, idx, "utilisateur"); v != "" {
			id, ok := contacts[strings.ToLower(v)]
			if !ok {
				errs = append(errs, fmt.Sprintf("Ligne %d : contact inconnu « %s » (e-mail attendu)", line, v))
				continue
			}
			in.OwnerContactID = &id
		}
		fieldTypes := map[string]string{}
		for _, fl := range cls.Fields {
			fieldTypes[fl.Key] = fl.Type
		}
		bad := false
		for h, j := range idx {
			if !strings.HasPrefix(h, "attr.") || j >= len(rec) || strings.TrimSpace(rec[j]) == "" {
				continue
			}
			k := strings.TrimPrefix(h, "attr.")
			v := strings.TrimSpace(rec[j])
			switch fieldTypes[k] {
			case "":
				continue // attribut d'une autre classe (export multi-classes)
			case "number":
				n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
				if err != nil {
					errs = append(errs, fmt.Sprintf("Ligne %d : « %s » n'est pas un nombre", line, k))
					bad = true
				}
				in.Attrs[k] = n
			case "bool":
				in.Attrs[k] = slices.Contains([]string{"oui", "true", "1", "vrai", "yes"}, strings.ToLower(v))
			default:
				in.Attrs[k] = v
			}
		}
		if bad {
			continue
		}
		// Mise à jour : par ref, sinon par numéro de série.
		var existing string
		if n, ok := parseRef(col(rec, idx, "ref")); ok {
			_ = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE number=$1`, n).Scan(&existing)
		} else if in.Serial != nil && *in.Serial != "" {
			_ = f.d.DB.QueryRow(ctx, `SELECT id::text FROM cis WHERE lower(serial)=lower($1) AND status<>'retired' LIMIT 1`, *in.Serial).Scan(&existing)
		}
		if existing != "" {
			c, err := LoadCI(ctx, f.d, p, existing)
			if err != nil {
				errs = append(errs, fmt.Sprintf("Ligne %d : %s", line, err.Error()))
				continue
			}
			if err := f.updateFromImport(ctx, c, in); err != nil {
				errs = append(errs, fmt.Sprintf("Ligne %d : %s", line, err.Error()))
				continue
			}
			updated++
			continue
		}
		if _, err := f.svc.Create(ctx, in); err != nil {
			errs = append(errs, fmt.Sprintf("Ligne %d : %s", line, err.Error()))
			continue
		}
		created++
	}
	_ = f.d.Audit.Record(ctx, "cmdb.import", "", "", map[string]int{"created": created, "updated": updated, "errors": len(errs)})
	core.OK(w, map[string]any{"created": created, "updated": updated, "errors": errs})
}

// updateFromImport n'écrit que les champs manuels (les champs automatiques sont ignorés).
func (f *feature) updateFromImport(ctx context.Context, c CI, in CIInput) error {
	sets := []string{}
	args := []any{c.ID}
	set := func(field string, v any) {
		if strings.HasPrefix(c.Sources[field], "auto:") {
			return
		}
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s=$%d", field, len(args)))
		c.Sources[field] = "manuel"
	}
	if in.Name != nil {
		set("name", *in.Name)
	}
	for field, p := range map[string]*string{"manufacturer": in.Manufacturer, "model": in.Model, "serial": in.Serial, "asset_tag": in.AssetTag, "ip": in.IP, "description": in.Description} {
		if p != nil {
			set(field, *p)
		}
	}
	if in.Status != nil {
		if !slices.Contains(Statuses, *in.Status) {
			return core.ErrBadRequest("statut inconnu")
		}
		set("status", *in.Status)
	}
	if in.Criticality != nil {
		set("criticality", *in.Criticality)
	}
	if in.SiteID != nil {
		set("site_id", *in.SiteID)
	}
	if in.OwnerContactID != nil {
		set("owner_contact_id", *in.OwnerContactID)
	}
	if len(in.Attrs) > 0 {
		merged := c.Attrs
		for k, v := range in.Attrs {
			if !strings.HasPrefix(c.Sources["attrs."+k], "auto:") {
				merged[k] = v
				c.Sources["attrs."+k] = "manuel"
			}
		}
		raw, _ := json.Marshal(merged)
		args = append(args, raw)
		sets = append(sets, fmt.Sprintf("attrs=$%d", len(args)))
	}
	if len(sets) == 0 {
		return nil
	}
	src, _ := json.Marshal(c.Sources)
	args = append(args, src)
	sets = append(sets, fmt.Sprintf("sources=$%d", len(args)))
	if _, err := f.d.DB.Exec(ctx, `UPDATE cis SET `+strings.Join(sets, ", ")+`, updated_at=now() WHERE id=$1`, args...); err != nil {
		return err
	}
	return addHistory(ctx, f.d.DB, c.ID, "update", "import CSV", "", "", "manuel")
}

// LicenseRows : conformité des licences, pour les autres fonctionnalités (rapports PDF, 1.5).
func (s *Service) LicenseRows(ctx context.Context) ([]LicenseRow, error) {
	return (&feature{d: s.d}).licenseRows(ctx)
}
