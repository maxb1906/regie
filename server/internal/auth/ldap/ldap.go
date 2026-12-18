// Package ldap (lot L15) : authentification Active Directory / LDAP.
//
// Le fournisseur s'enregistre auprès d'auth (auth.RegisterProvider) et expose
// ses écrans de configuration comme une feature (deps.Add). Les comptes AD
// sont créés à la première connexion ; leur rôle et leur périmètre viennent
// des correspondances « groupe AD → rôle ». La MFA Régie reste exigée.
package ldap

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	goldap "github.com/go-ldap/ldap/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/auth"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	auth.RegisterProvider(func(db *pgxpool.Pool, s *core.Secrets) auth.Provider { return &Provider{db: db, secrets: s} })
	deps.Add(deps.Feature{Name: "ldap", Order: 90, Register: register})
}

var netDialer = net.Dialer{Timeout: 10 * time.Second}

// Settings : paramètres de connexion (le mot de passe de liaison est chiffré).
type Settings struct {
	Enabled            bool   `json:"enabled"`
	URL                string `json:"url"`
	BindDN             string `json:"bind_dn"`
	BindPassword       string `json:"bind_password,omitempty"`
	HasBindPassword    bool   `json:"has_bind_password"`
	BaseDN             string `json:"base_dn"`
	UserFilter         string `json:"user_filter"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	CAPEM              string `json:"ca_pem"`
	bindPasswordEnc    []byte
}

// Mapping : correspondance groupe AD → rôle Régie.
type Mapping struct {
	ID        string   `json:"id"`
	GroupDN   string   `json:"ad_group_dn"`
	Role      string   `json:"role"`
	AllGroups bool     `json:"all_groups"`
	GroupIDs  []string `json:"group_ids"`
	Priority  int      `json:"priority"`
}

// Provider : fournisseur d'authentification LDAP.
type Provider struct {
	db      *pgxpool.Pool
	secrets *core.Secrets
}

func (p *Provider) Name() string { return "ldap" }

func loadSettings(ctx context.Context, db *pgxpool.Pool) (Settings, error) {
	var s Settings
	err := db.QueryRow(ctx, `SELECT enabled, url, bind_dn, bind_password_enc, base_dn, user_filter, insecure_skip_verify, ca_pem FROM ldap_settings WHERE id=1`).
		Scan(&s.Enabled, &s.URL, &s.BindDN, &s.bindPasswordEnc, &s.BaseDN, &s.UserFilter, &s.InsecureSkipVerify, &s.CAPEM)
	s.HasBindPassword = len(s.bindPasswordEnc) > 0
	return s, err
}

func loadMappings(ctx context.Context, db *pgxpool.Pool) ([]Mapping, error) {
	rows, err := db.Query(ctx, `SELECT id::text, ad_group_dn, role, all_groups, group_ids::text[], priority FROM ldap_group_mappings ORDER BY priority, ad_group_dn`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mapping{}
	for rows.Next() {
		var m Mapping
		if err := rows.Scan(&m.ID, &m.GroupDN, &m.Role, &m.AllGroups, &m.GroupIDs, &m.Priority); err != nil {
			return nil, err
		}
		m.GroupIDs = core.NonNil(m.GroupIDs)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s Settings) tlsConfig() (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: s.InsecureSkipVerify} //nolint:gosec // option explicite de l'administrateur
	if strings.TrimSpace(s.CAPEM) != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(s.CAPEM)) {
			return nil, errors.New("certificat CA LDAP invalide")
		}
		cfg.RootCAs = pool
	}
	if i := strings.Index(s.URL, "://"); i >= 0 {
		host := strings.TrimSuffix(s.URL[i+3:], "/")
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		cfg.ServerName = host
	}
	return cfg, nil
}

// connect ouvre une connexion chiffrée (LDAPS, ou LDAP + StartTLS obligatoire)
// et effectue la liaison avec le compte de service.
func (p *Provider) connect(s Settings) (*goldap.Conn, error) {
	tlsCfg, err := s.tlsConfig()
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(s.URL)
	if !strings.HasPrefix(lower, "ldaps://") && !strings.HasPrefix(lower, "ldap://") {
		return nil, errors.New("URL LDAP invalide (ldaps://hôte:636 attendu)")
	}
	conn, err := goldap.DialURL(s.URL, goldap.DialWithTLSConfig(tlsCfg), goldap.DialWithDialer(&netDialer))
	if err != nil {
		return nil, fmt.Errorf("connexion LDAP : %w", err)
	}
	conn.SetTimeout(10 * time.Second)
	if strings.HasPrefix(lower, "ldap://") {
		if err := conn.StartTLS(tlsCfg); err != nil {
			conn.Close()
			return nil, fmt.Errorf("StartTLS obligatoire : %w", err)
		}
	}
	if s.BindDN != "" {
		pw := ""
		if len(s.bindPasswordEnc) > 0 {
			b, err := p.secrets.Open(s.bindPasswordEnc)
			if err != nil {
				conn.Close()
				return nil, err
			}
			pw = string(b)
		}
		if err := conn.Bind(s.BindDN, pw); err != nil {
			conn.Close()
			return nil, fmt.Errorf("liaison du compte de service : %w", err)
		}
	}
	return conn, nil
}

type lookupResult struct {
	DN          string
	Username    string
	DisplayName string
	Email       string
	MemberOf    []string
	Matched     []Mapping
	Disabled    bool
}

// lookup authentifie l'utilisateur et calcule ses correspondances de groupes.
// Renvoie (nil, nil) si l'utilisateur est inconnu ou le mot de passe faux.
func (p *Provider) lookup(ctx context.Context, s Settings, username, password string) (*lookupResult, error) {
	if password == "" {
		return nil, nil // une liaison sans mot de passe serait « anonyme » et réussirait
	}
	conn, err := p.connect(s)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	filter := s.UserFilter
	if !strings.Contains(filter, "%s") {
		filter = "(&(objectClass=user)(sAMAccountName=%s))"
	}
	filter = strings.ReplaceAll(filter, "%s", goldap.EscapeFilter(username))
	res, err := conn.Search(goldap.NewSearchRequest(s.BaseDN, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases, 2, 10, false, filter,
		[]string{"dn", "sAMAccountName", "uid", "displayName", "cn", "mail", "memberOf", "userAccountControl"}, nil))
	if err != nil {
		return nil, fmt.Errorf("recherche utilisateur : %w", err)
	}
	if len(res.Entries) != 1 {
		return nil, nil // inconnu (ou ambigu) : pas géré par ce fournisseur
	}
	e := res.Entries[0]
	r := &lookupResult{DN: e.DN, Username: firstNonEmpty(e.GetAttributeValue("sAMAccountName"), e.GetAttributeValue("uid"), username),
		DisplayName: firstNonEmpty(e.GetAttributeValue("displayName"), e.GetAttributeValue("cn")), Email: e.GetAttributeValue("mail"),
		MemberOf: e.GetAttributeValues("memberOf")}
	if uac := e.GetAttributeValue("userAccountControl"); uac != "" {
		var v int
		_, _ = fmt.Sscanf(uac, "%d", &v)
		r.Disabled = v&2 != 0
	}
	mappings, err := loadMappings(ctx, p.db)
	if err != nil {
		return nil, err
	}
	// Appartenances calculées avec le compte de service, avant la liaison utilisateur.
	for _, m := range mappings {
		if slices.ContainsFunc(r.MemberOf, func(g string) bool { return strings.EqualFold(normDN(g), normDN(m.GroupDN)) }) {
			r.Matched = append(r.Matched, m)
			continue
		}
		// Groupes imbriqués (Active Directory : LDAP_MATCHING_RULE_IN_CHAIN).
		nested, err := conn.Search(goldap.NewSearchRequest(m.GroupDN, goldap.ScopeBaseObject, goldap.NeverDerefAliases, 1, 10, false,
			"(member:1.2.840.113556.1.4.1941:="+goldap.EscapeFilter(e.DN)+")", []string{"dn"}, nil))
		if err == nil && len(nested.Entries) > 0 {
			r.Matched = append(r.Matched, m)
		}
	}
	// Vérification du mot de passe par liaison sous l'identité de l'utilisateur.
	if err := conn.Bind(e.DN, password); err != nil {
		if goldap.IsErrorWithCode(err, goldap.LDAPResultInvalidCredentials) {
			return nil, nil
		}
		return nil, fmt.Errorf("liaison utilisateur : %w", err)
	}
	return r, nil
}

func normDN(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), ", ", ",") }

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// ErrNoMapping : l'utilisateur existe dans l'annuaire mais n'appartient à aucun groupe autorisé.
var ErrNoMapping = errors.New("aucun groupe AD autorisé pour cet utilisateur")

// Authenticate implémente auth.Provider.
func (p *Provider) Authenticate(ctx context.Context, username, password string) (*auth.ExternalIdentity, error) {
	s, err := loadSettings(ctx, p.db)
	if err != nil || !s.Enabled || s.URL == "" {
		return nil, nil
	}
	r, err := p.lookup(ctx, s, username, password)
	if err != nil || r == nil {
		return nil, err
	}
	if r.Disabled {
		return nil, errors.New("compte désactivé dans l'annuaire")
	}
	return identityFrom(r)
}

func identityFrom(r *lookupResult) (*auth.ExternalIdentity, error) {
	if len(r.Matched) == 0 {
		return nil, ErrNoMapping
	}
	win := r.Matched[0] // tri SQL : priorité la plus basse d'abord
	id := &auth.ExternalIdentity{Username: r.Username, DisplayName: r.DisplayName, Email: r.Email, Role: win.Role, AllGroups: win.AllGroups}
	for _, g := range r.MemberOf {
		id.LDAPGroups = append(id.LDAPGroups, core.NormDN(g))
	}
	for _, m := range r.Matched {
		// Un groupe imbriqué n'apparaît pas dans memberOf.
		if dn := core.NormDN(m.GroupDN); !slices.Contains(id.LDAPGroups, dn) {
			id.LDAPGroups = append(id.LDAPGroups, dn)
		}
		if m.Role != win.Role {
			continue
		}
		for _, g := range m.GroupIDs {
			if !slices.Contains(id.GroupIDs, g) {
				id.GroupIDs = append(id.GroupIDs, g)
			}
		}
		id.AllGroups = id.AllGroups || m.AllGroups
	}
	return id, nil
}

// ---------- API d'administration ----------

type handlers struct {
	d *deps.Deps
	p *Provider
}

func register(r chi.Router, d *deps.Deps) {
	h := &handlers{d: d, p: &Provider{db: d.DB, secrets: d.Secrets}}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Get("/api/settings/ldap", h.getSettings)
		r.Put("/api/settings/ldap", h.putSettings)
		r.Post("/api/settings/ldap/test", h.test)
		r.Get("/api/settings/ldap/mappings", h.listMappings)
		r.Post("/api/settings/ldap/mappings", h.saveMapping)
		r.Put("/api/settings/ldap/mappings/{id}", h.saveMapping)
		r.Delete("/api/settings/ldap/mappings/{id}", h.deleteMapping)
	})
}

func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	s, err := loadSettings(r.Context(), h.d.DB)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, s)
}

func (h *handlers) putSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	lower := strings.ToLower(in.URL)
	if in.URL != "" && !strings.HasPrefix(lower, "ldaps://") && !strings.HasPrefix(lower, "ldap://") {
		core.Fail(w, r, core.ErrBadRequest("URL invalide : ldaps://serveur:636 (ou ldap:// avec StartTLS)"))
		return
	}
	if in.Enabled && (in.URL == "" || in.BaseDN == "") {
		core.Fail(w, r, core.ErrBadRequest("URL et DN de base obligatoires pour activer l'annuaire"))
		return
	}
	if in.UserFilter == "" {
		in.UserFilter = "(&(objectClass=user)(sAMAccountName=%s))"
	}
	if !strings.Contains(in.UserFilter, "%s") {
		core.Fail(w, r, core.ErrBadRequest("Le filtre doit contenir %s (identifiant saisi)"))
		return
	}
	var err error
	if in.BindPassword != "" {
		enc, serr := h.d.Secrets.Seal([]byte(in.BindPassword))
		if serr != nil {
			core.Fail(w, r, serr)
			return
		}
		_, err = h.d.DB.Exec(r.Context(), `UPDATE ldap_settings SET bind_password_enc=$1 WHERE id=1`, enc)
	}
	if err == nil {
		_, err = h.d.DB.Exec(r.Context(), `UPDATE ldap_settings SET enabled=$1, url=$2, bind_dn=$3, base_dn=$4, user_filter=$5, insecure_skip_verify=$6, ca_pem=$7 WHERE id=1`,
			in.Enabled, strings.TrimSpace(in.URL), in.BindDN, in.BaseDN, in.UserFilter, in.InsecureSkipVerify, in.CAPEM)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = h.d.Audit.Record(r.Context(), "settings.ldap", in.URL, "", map[string]any{"enabled": in.Enabled, "bind_dn": in.BindDN, "base_dn": in.BaseDN, "insecure": in.InsecureSkipVerify})
	core.OK(w, map[string]any{"ok": true})
}

// test : vérifie la connexion et, si un compte est fourni, son authentification
// et ses correspondances de groupes, sans créer d'utilisateur.
func (h *handlers) test(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	s, err := loadSettings(r.Context(), h.d.DB)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Username == "" {
		conn, err := h.p.connect(s)
		if err != nil {
			core.OK(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		conn.Close()
		core.OK(w, map[string]any{"ok": true, "message": "Connexion et liaison du compte de service réussies"})
		return
	}
	res, err := h.p.lookup(r.Context(), s, in.Username, in.Password)
	_ = h.d.Audit.Record(r.Context(), "settings.ldap_test", in.Username, "", map[string]any{"ok": err == nil && res != nil})
	switch {
	case err != nil:
		core.OK(w, map[string]any{"ok": false, "error": err.Error()})
	case res == nil:
		core.OK(w, map[string]any{"ok": false, "error": "Utilisateur introuvable ou mot de passe incorrect"})
	default:
		id, ierr := identityFrom(res)
		out := map[string]any{"ok": ierr == nil, "dn": res.DN, "display_name": res.DisplayName, "member_of": core.NonNil(res.MemberOf), "disabled": res.Disabled}
		if ierr != nil {
			out["error"] = ierr.Error()
		} else {
			out["role"], out["all_groups"], out["group_ids"] = id.Role, id.AllGroups, core.NonNil(id.GroupIDs)
		}
		core.OK(w, out)
	}
}

func (h *handlers) listMappings(w http.ResponseWriter, r *http.Request) {
	list, err := loadMappings(r.Context(), h.d.DB)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

func (h *handlers) saveMapping(w http.ResponseWriter, r *http.Request) {
	var in Mapping
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.GroupDN) == "" || in.Role == "" {
		core.Fail(w, r, core.ErrBadRequest("DN du groupe et rôle obligatoires"))
		return
	}
	if in.Priority == 0 {
		in.Priority = 100
	}
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = h.d.DB.QueryRow(r.Context(), `INSERT INTO ldap_group_mappings(ad_group_dn, role, all_groups, group_ids, priority) VALUES ($1,$2,$3,$4::text[]::uuid[],$5) RETURNING id::text`,
			strings.TrimSpace(in.GroupDN), in.Role, in.AllGroups, core.NonNil(in.GroupIDs), in.Priority).Scan(&id)
	} else {
		_, err = h.d.DB.Exec(r.Context(), `UPDATE ldap_group_mappings SET ad_group_dn=$2, role=$3, all_groups=$4, group_ids=$5::text[]::uuid[], priority=$6 WHERE id=$1`,
			id, strings.TrimSpace(in.GroupDN), in.Role, in.AllGroups, core.NonNil(in.GroupIDs), in.Priority)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = h.d.Audit.Record(r.Context(), "settings.ldap_mapping", in.GroupDN, "", in)
	core.OK(w, map[string]any{"id": id})
}

func (h *handlers) deleteMapping(w http.ResponseWriter, r *http.Request) {
	if _, err := h.d.DB.Exec(r.Context(), `DELETE FROM ldap_group_mappings WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = h.d.Audit.Record(r.Context(), "settings.ldap_mapping_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}
