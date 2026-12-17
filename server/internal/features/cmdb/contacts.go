package cmdb

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Contact : utilisateur du client (demandeur, utilisateur principal d'un CI).
type Contact struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Email         string     `json:"email"`
	Phone         string     `json:"phone"`
	Department    string     `json:"department"`
	JobTitle      string     `json:"job_title"`
	Username      string     `json:"username"`
	SiteID        *string    `json:"site_id"`
	SiteName      *string    `json:"site_name"`
	Notes         string     `json:"notes"`
	Active        bool       `json:"active"`
	PortalEnabled bool       `json:"portal_enabled"`
	PortalActive  bool       `json:"portal_active"` // mot de passe défini
	TOTPEnabled   bool       `json:"totp_enabled"`
	LastLogin     *time.Time `json:"last_login"`
	Anonymized    bool       `json:"anonymized"`
	CIs           int        `json:"cis"`
	OpenTickets   int        `json:"open_tickets"`
	CreatedAt     time.Time  `json:"created_at"`
}

const contactCols = `ct.id::text, ct.name, ct.email, ct.phone, ct.department, ct.job_title, ct.username, ct.site_id::text, s.name, ct.notes, ct.active,
	ct.portal_enabled, ct.password_hash IS NOT NULL, ct.totp_enabled, ct.last_login, ct.anonymized_at IS NOT NULL,
	(SELECT count(*) FROM cis WHERE owner_contact_id=ct.id AND status<>'retired'),
	(SELECT count(*) FROM tickets WHERE requester_contact_id=ct.id AND status NOT IN ('resolved','closed','rejected','cancelled')),
	ct.created_at`

func scanContact(row pgx.Row) (Contact, error) {
	var c Contact
	err := row.Scan(&c.ID, &c.Name, &c.Email, &c.Phone, &c.Department, &c.JobTitle, &c.Username, &c.SiteID, &c.SiteName, &c.Notes, &c.Active,
		&c.PortalEnabled, &c.PortalActive, &c.TOTPEnabled, &c.LastLogin, &c.Anonymized, &c.CIs, &c.OpenTickets, &c.CreatedAt)
	return c, err
}

func (f *feature) listContacts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	args := []any{}
	conds := []string{"TRUE"}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		args = append(args, core.LikePattern(v))
		conds = append(conds, "(ct.name ILIKE $1 OR ct.email ILIKE $1 OR ct.username ILIKE $1 OR ct.department ILIKE $1)")
	}
	if q.Get("inactive") != "1" {
		conds = append(conds, "ct.active")
	}
	if q.Get("portal") == "1" {
		conds = append(conds, "ct.portal_enabled")
	}
	where := strings.Join(conds, " AND ")
	page := core.ParsePage(r)
	var total int
	if err := f.d.DB.QueryRow(r.Context(), `SELECT count(*) FROM contacts ct WHERE `+where, args...).Scan(&total); err != nil {
		core.Fail(w, r, err)
		return
	}
	args = append(args, page.PerPage, page.Offset())
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+contactCols+` FROM contacts ct LEFT JOIN sites s ON s.id=ct.site_id WHERE `+where+
		fmt.Sprintf(" ORDER BY lower(ct.name) LIMIT $%d OFFSET $%d", len(args)-1, len(args)), args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		items = append(items, c)
	}
	core.OK(w, core.NewPaged(items, total, page))
}

func (f *feature) getContact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := scanContact(f.d.DB.QueryRow(ctx, `SELECT `+contactCols+` FROM contacts ct LEFT JOIN sites s ON s.id=ct.site_id WHERE ct.id::text=$1`, chi.URLParam(r, "id")))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	args := []any{c.ID}
	scope := ScopeSQL(rbac.From(ctx), &args)
	rows, err := f.d.DB.Query(ctx, `SELECT `+ciCols+ciFrom+` WHERE (c.owner_contact_id=$1 OR c.id IN (SELECT ci_id FROM ci_contacts WHERE contact_id=$1)) AND `+scope+` ORDER BY c.name`, args...)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	cis := []CI{}
	for rows.Next() {
		if ci, err := scanCI(rows); err == nil {
			cis = append(cis, ci)
		}
	}
	rows.Close()
	core.OK(w, map[string]any{"contact": c, "cis": cis})
}

// ContactInput : saisie d'un contact.
type ContactInput struct {
	Name       string  `json:"name"`
	Email      string  `json:"email"`
	Phone      string  `json:"phone"`
	Department string  `json:"department"`
	JobTitle   string  `json:"job_title"`
	Username   string  `json:"username"`
	SiteID     *string `json:"site_id"`
	Notes      string  `json:"notes"`
	Active     *bool   `json:"active"`
}

func (in *ContactInput) clean() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Username = strings.TrimSpace(in.Username)
	if in.Name == "" {
		return core.ErrBadRequest("Le nom est obligatoire")
	}
	if in.Email != "" {
		if _, err := mail.ParseAddress(in.Email); err != nil {
			return core.ErrBadRequest("Adresse e-mail invalide : " + in.Email)
		}
	}
	return nil
}

func (f *feature) saveContact(w http.ResponseWriter, r *http.Request) {
	var in ContactInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := in.clean(); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(ctx, `INSERT INTO contacts(name, email, phone, department, job_title, username, site_id, notes, active)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id::text`, in.Name, in.Email, strings.TrimSpace(in.Phone), strings.TrimSpace(in.Department),
			strings.TrimSpace(in.JobTitle), in.Username, nullable(in.SiteID), strings.TrimSpace(in.Notes), active).Scan(&id)
	} else {
		var tag pgconnTag
		tag, err = f.d.DB.Exec(ctx, `UPDATE contacts SET name=$2, email=$3, phone=$4, department=$5, job_title=$6, username=$7, site_id=$8, notes=$9, active=$10, updated_at=now()
			WHERE id::text=$1 AND anonymized_at IS NULL`, id, in.Name, in.Email, strings.TrimSpace(in.Phone), strings.TrimSpace(in.Department),
			strings.TrimSpace(in.JobTitle), in.Username, nullable(in.SiteID), strings.TrimSpace(in.Notes), active)
		if err == nil && tag.RowsAffected() == 0 {
			err = core.ErrNotFound("Contact introuvable ou anonymisé")
		}
		if err == nil && !active {
			_, _ = f.d.DB.Exec(ctx, `DELETE FROM portal_sessions WHERE contact_id::text=$1`, id)
		}
	}
	if core.IsUniqueViolation(err) {
		err = core.ErrConflict("Un contact utilise déjà cette adresse e-mail")
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.contact_save", in.Name, "", map[string]any{"id": id, "email": in.Email}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteContact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var tickets int
	_ = f.d.DB.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE requester_contact_id::text=$1`, id).Scan(&tickets)
	if tickets > 0 {
		core.Fail(w, r, core.ErrConflict("Ce contact a des tickets : utilisez l'anonymisation pour conserver l'historique des tickets"))
		return
	}
	var name string
	if err := f.d.DB.QueryRow(ctx, `DELETE FROM contacts WHERE id::text=$1 RETURNING name`, id).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.contact_delete", name, "", map[string]string{"id": id}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// gdprExport : toutes les données personnelles d'un contact (droit d'accès RGPD).
func (f *feature) gdprExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	c, err := scanContact(f.d.DB.QueryRow(ctx, `SELECT `+contactCols+` FROM contacts ct LEFT JOIN sites s ON s.id=ct.site_id WHERE ct.id::text=$1`, id))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	out := map[string]any{"exported_at": time.Now(), "contact": c}
	var cis []map[string]any
	rows, _ := f.d.DB.Query(ctx, `SELECT 'CI-'||lpad(number::text,6,'0'), name, class_id, serial, status FROM cis WHERE owner_contact_id::text=$1
		OR id IN (SELECT ci_id FROM ci_contacts WHERE contact_id::text=$1)`, id)
	if rows != nil {
		for rows.Next() {
			var ref, name, class, serial, status string
			if rows.Scan(&ref, &name, &class, &serial, &status) == nil {
				cis = append(cis, map[string]any{"ref": ref, "name": name, "class": class, "serial": serial, "status": status})
			}
		}
		rows.Close()
	}
	out["equipments"] = core.NonNil(cis)
	var tickets []map[string]any
	rows, _ = f.d.DB.Query(ctx, `SELECT t.ref, t.title, t.description, t.status, t.created_at, t.form_data,
		coalesce((SELECT json_agg(json_build_object('date', c.ts, 'author', c.author_name, 'text', c.body) ORDER BY c.ts)
		  FROM ticket_comments c WHERE c.ticket_id=t.id AND c.kind='public'), '[]')
		FROM tickets t WHERE t.requester_contact_id::text=$1 ORDER BY t.created_at`, id)
	if rows != nil {
		for rows.Next() {
			var ref, title, desc, status string
			var ts time.Time
			var form, comments []byte
			if rows.Scan(&ref, &title, &desc, &status, &ts, &form, &comments) == nil {
				tickets = append(tickets, map[string]any{"ref": ref, "title": title, "description": desc, "status": status, "created_at": ts,
					"form": json.RawMessage(form), "comments": json.RawMessage(comments)})
			}
		}
		rows.Close()
	}
	out["tickets"] = core.NonNil(tickets)
	if err := f.d.Audit.Record(ctx, "cmdb.contact_gdpr_export", c.Name, "", map[string]string{"id": id}); err != nil {
		core.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="contact-`+id[:8]+`.json"`)
	core.OK(w, out)
}

// anonymizeContact : droit à l'effacement sans perdre l'historique des tickets.
func (f *feature) anonymizeContact(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var name string
	err := pgx.BeginFunc(ctx, f.d.DB, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT name FROM contacts WHERE id::text=$1 AND anonymized_at IS NULL FOR UPDATE`, id).Scan(&name); err != nil {
			return err
		}
		alias := "Contact anonymisé " + id[:8]
		stmts := []string{
			`UPDATE contacts SET name=$2, email='', phone='', department='', job_title='', username='', notes='', active=false, portal_enabled=false,
				password_hash=NULL, totp_secret=NULL, totp_enabled=false, reset_hash=NULL, anonymized_at=now(), updated_at=now() WHERE id::text=$1`,
			`DELETE FROM portal_sessions WHERE contact_id::text=$1`,
			`UPDATE ticket_comments SET author_name=$2 WHERE author_contact_id::text=$1`,
			`UPDATE tickets SET requester_name=$2 WHERE requester_contact_id::text=$1`,
			`UPDATE cis SET owner_contact_id=NULL WHERE owner_contact_id::text=$1`,
			`DELETE FROM ci_contacts WHERE contact_id::text=$1`,
		}
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s, id, alias); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(ctx, "cmdb.contact_anonymize", id, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- CSV contacts ----------

func readCSV(r *http.Request) ([][]string, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	body = bytes.TrimPrefix(body, []byte("\xEF\xBB\xBF"))
	first, _, _ := bufio.NewReader(bytes.NewReader(body)).ReadLine()
	cr := csv.NewReader(bytes.NewReader(body))
	cr.Comma = ','
	if bytes.Count(first, []byte(";")) >= bytes.Count(first, []byte(",")) {
		cr.Comma = ';'
	}
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, core.ErrBadRequest("Fichier CSV illisible : " + err.Error())
	}
	if len(recs) < 2 {
		return nil, core.ErrBadRequest("Le fichier doit contenir une ligne d'en-têtes et au moins une ligne")
	}
	return recs, nil
}

func headerIndex(h []string) map[string]int {
	idx := map[string]int{}
	for i, k := range h {
		idx[strings.ToLower(strings.TrimSpace(k))] = i
	}
	return idx
}

func col(rec []string, idx map[string]int, names ...string) string {
	for _, n := range names {
		if i, ok := idx[n]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
	}
	return ""
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (f *feature) importContacts(w http.ResponseWriter, r *http.Request) {
	recs, err := readCSV(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	idx := headerIndex(recs[0])
	if _, ok := idx["nom"]; !ok {
		if _, ok := idx["name"]; !ok {
			core.Fail(w, r, core.ErrBadRequest("Colonne « nom » manquante"))
			return
		}
	}
	sites := map[string]string{}
	if rows, err := f.d.DB.Query(ctx, `SELECT lower(name), id::text FROM sites`); err == nil {
		for rows.Next() {
			var n, id string
			if rows.Scan(&n, &id) == nil {
				sites[n] = id
			}
		}
		rows.Close()
	}
	created, updated := 0, 0
	errs := []string{}
	for i, rec := range recs[1:] {
		in := ContactInput{Name: col(rec, idx, "nom", "name"), Email: col(rec, idx, "email", "e-mail", "courriel"), Phone: col(rec, idx, "telephone", "téléphone", "phone"),
			Department: col(rec, idx, "service", "department"), JobTitle: col(rec, idx, "fonction", "job_title"), Username: col(rec, idx, "identifiant", "username", "login")}
		if s := col(rec, idx, "site"); s != "" {
			if id, ok := sites[strings.ToLower(s)]; ok {
				in.SiteID = &id
			}
		}
		if err := in.clean(); err != nil {
			errs = append(errs, fmt.Sprintf("Ligne %d : %s", i+2, err.Error()))
			continue
		}
		var tag pgconnTag
		var err error
		if in.Email != "" {
			tag, err = f.d.DB.Exec(ctx, `UPDATE contacts SET name=$2, phone=coalesce(nullif($3,''),phone), department=coalesce(nullif($4,''),department),
				job_title=coalesce(nullif($5,''),job_title), username=coalesce(nullif($6,''),username), site_id=coalesce($7,site_id), updated_at=now()
				WHERE lower(email)=$1 AND anonymized_at IS NULL`, in.Email, in.Name, in.Phone, in.Department, in.JobTitle, in.Username, nullable(in.SiteID))
			if err == nil && tag.RowsAffected() > 0 {
				updated++
				continue
			}
		}
		_, err = f.d.DB.Exec(ctx, `INSERT INTO contacts(name, email, phone, department, job_title, username, site_id) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			in.Name, in.Email, in.Phone, in.Department, in.JobTitle, in.Username, nullable(in.SiteID))
		if err != nil {
			errs = append(errs, fmt.Sprintf("Ligne %d : %s", i+2, err.Error()))
			continue
		}
		created++
	}
	_ = f.d.Audit.Record(ctx, "cmdb.contact_import", "", "", map[string]int{"created": created, "updated": updated, "errors": len(errs)})
	core.OK(w, map[string]any{"created": created, "updated": updated, "errors": errs})
}

func (f *feature) exportContacts(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT ct.name, ct.email, ct.phone, ct.department, ct.job_title, ct.username, coalesce(s.name,''), ct.active
		FROM contacts ct LEFT JOIN sites s ON s.id=ct.site_id WHERE ct.anonymized_at IS NULL ORDER BY lower(ct.name)`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="contacts.csv"`)
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write([]string{"nom", "email", "telephone", "service", "fonction", "identifiant", "site", "actif"})
	for rows.Next() {
		var v [7]string
		var active bool
		if rows.Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &active) == nil {
			_ = cw.Write([]string{csvSafe(v[0]), csvSafe(v[1]), csvSafe(v[2]), csvSafe(v[3]), csvSafe(v[4]), csvSafe(v[5]), csvSafe(v[6]), map[bool]string{true: "oui", false: "non"}[active]})
		}
	}
	cw.Flush()
	_ = f.d.Audit.Record(r.Context(), "cmdb.contact_export", "", "", nil)
}
