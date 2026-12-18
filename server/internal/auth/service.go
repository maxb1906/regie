// Package auth : comptes locaux (argon2id), MFA TOTP + codes de secours,
// sessions par cookie HttpOnly + jeton CSRF, et point d'extension pour les
// fournisseurs externes (LDAP/AD, lot L15).
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxb1906/regie/server/internal/audit"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

const (
	CookieName  = "regie_session"
	CSRFHeader  = "X-CSRF-Token"
	maxFailures = 5
	lockFor     = 15 * time.Minute
)

// ExternalIdentity : identité validée par un fournisseur externe.
type ExternalIdentity struct {
	Username    string
	DisplayName string
	Email       string
	Role        string
	AllGroups   bool
	GroupIDs    []string
	LDAPGroups  []string // groupes de l'annuaire, normalisés (1.6 : membres de file, approbateurs)
}

// Provider : fournisseur d'authentification externe (ex. LDAP).
// Authenticate retourne (nil, nil) si le fournisseur ne gère pas cet utilisateur
// ou n'est pas activé.
type Provider interface {
	Name() string
	Authenticate(ctx context.Context, username, password string) (*ExternalIdentity, error)
}

// ProviderFactory construit un fournisseur à partir des dépendances de base.
type ProviderFactory func(db *pgxpool.Pool, s *core.Secrets) Provider

var (
	factoriesMu sync.Mutex
	factories   []ProviderFactory
)

// RegisterProvider est appelé depuis init() par les paquets fournisseurs.
func RegisterProvider(f ProviderFactory) {
	factoriesMu.Lock()
	defer factoriesMu.Unlock()
	factories = append(factories, f)
}

// Service : authentification et sessions.
type Service struct {
	db        *pgxpool.Pool
	secrets   *core.Secrets
	audit     *audit.Log
	cfg       core.Config
	providers []Provider
}

// New instancie le service et les fournisseurs enregistrés.
func New(db *pgxpool.Pool, s *core.Secrets, a *audit.Log, cfg core.Config) *Service {
	svc := &Service{db: db, secrets: s, audit: a, cfg: cfg}
	factoriesMu.Lock()
	for _, f := range factories {
		svc.providers = append(svc.providers, f(db, s))
	}
	factoriesMu.Unlock()
	return svc
}

// SecuritySettings : réglages globaux de sécurité.
type SecuritySettings struct {
	RequireMFA bool `json:"require_mfa"`
}

// Security lit les réglages (MFA obligatoire par défaut hors mode dev).
func (s *Service) Security(ctx context.Context) SecuritySettings {
	st := SecuritySettings{RequireMFA: !s.cfg.Dev}
	_, _ = core.GetSetting(ctx, s.db, "security", &st)
	return st
}

type userRow struct {
	ID           string
	Username     string
	DisplayName  string
	Source       string
	PasswordHash *string
	Role         string
	AllGroups    bool
	TOTPEnabled  bool
	Disabled     bool
	Failed       int
	LockedUntil  *time.Time
}

func (s *Service) loadUserByName(ctx context.Context, username string) (*userRow, error) {
	var u userRow
	err := s.db.QueryRow(ctx, `SELECT id::text, username, display_name, source, password_hash, role, all_groups, totp_enabled, disabled, failed_logins, locked_until
		FROM users WHERE lower(username) = lower($1)`, username).Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.Source, &u.PasswordHash, &u.Role, &u.AllGroups, &u.TOTPEnabled, &u.Disabled, &u.Failed, &u.LockedUntil)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// LoginResult : issue d'une tentative de connexion.
type LoginResult struct {
	Token       string
	CSRF        string
	MFARequired bool
	UserID      string
}

var errBadCredentials = core.ErrUnauthorized("Identifiant ou mot de passe incorrect")

// Login vérifie les identifiants (local puis fournisseurs externes) et ouvre une session.
func (s *Service) Login(ctx context.Context, username, password, ip, ua string) (*LoginResult, error) {
	username = strings.TrimSpace(username)
	ctx = core.WithActor(ctx, core.Actor{Username: username, IP: ip})
	if username == "" || password == "" {
		return nil, errBadCredentials
	}
	u, err := s.loadUserByName(ctx, username)
	if err != nil && !core.IsNoRows(err) {
		return nil, err
	}
	if u != nil && u.LockedUntil != nil && u.LockedUntil.After(time.Now()) {
		_ = s.audit.Record(ctx, "auth.login_locked", username, "", nil)
		return nil, core.ErrUnauthorized(fmt.Sprintf("Compte verrouillé jusqu'à %s après trop d'échecs", u.LockedUntil.Local().Format("15:04")))
	}

	authenticated := false
	if u != nil && u.Source == "local" && u.PasswordHash != nil {
		authenticated = VerifyPassword(password, *u.PasswordHash)
	} else if u == nil || u.Source != "local" {
		for _, p := range s.providers {
			id, perr := p.Authenticate(ctx, username, password)
			if perr != nil {
				_ = s.audit.Record(ctx, "auth.provider_error", username, "", map[string]any{"provider": p.Name(), "error": perr.Error()})
				continue
			}
			if id != nil {
				if u, err = s.upsertExternal(ctx, p.Name(), id); err != nil {
					return nil, err
				}
				authenticated = true
				break
			}
		}
	}
	if !authenticated {
		if u != nil {
			_, _ = s.db.Exec(ctx, `UPDATE users SET failed_logins = failed_logins + 1,
				locked_until = CASE WHEN failed_logins + 1 >= $2 THEN now() + $3::interval ELSE locked_until END
				WHERE id = $1`, u.ID, maxFailures, fmt.Sprintf("%d seconds", int(lockFor.Seconds())))
		}
		_ = s.audit.Record(ctx, "auth.login_failed", username, "", nil)
		return nil, errBadCredentials
	}
	if u.Disabled {
		_ = s.audit.Record(ctx, "auth.login_disabled", username, "", nil)
		return nil, core.ErrUnauthorized("Compte désactivé")
	}
	_, _ = s.db.Exec(ctx, `UPDATE users SET failed_logins = 0, locked_until = NULL WHERE id = $1`, u.ID)

	token := core.RandomToken(32)
	csrf := core.RandomToken(24)
	_, err = s.db.Exec(ctx, `INSERT INTO sessions(id_hash, user_id, csrf_token, mfa_ok, ip, user_agent, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6, now() + $7::interval)`,
		core.SHA256Hex(token), u.ID, csrf, !u.TOTPEnabled, ip, truncate(ua, 300), fmt.Sprintf("%d hours", s.cfg.SessionHours))
	if err != nil {
		return nil, err
	}
	if !u.TOTPEnabled {
		_, _ = s.db.Exec(ctx, `UPDATE users SET last_login = now() WHERE id = $1`, u.ID)
		ctx = core.WithActor(ctx, core.Actor{UserID: u.ID, Username: u.Username, IP: ip})
		_ = s.audit.Record(ctx, "auth.login", u.Username, "", map[string]any{"mfa": false})
	}
	return &LoginResult{Token: token, CSRF: csrf, MFARequired: u.TOTPEnabled, UserID: u.ID}, nil
}

func (s *Service) upsertExternal(ctx context.Context, source string, id *ExternalIdentity) (*userRow, error) {
	role := id.Role
	if role == "" {
		role = "readonly"
	}
	var uid string
	err := s.db.QueryRow(ctx, `INSERT INTO users(username, display_name, email, source, role, all_groups)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (lower(username)) DO UPDATE SET display_name = EXCLUDED.display_name, email = EXCLUDED.email,
			role = EXCLUDED.role, all_groups = EXCLUDED.all_groups, source = EXCLUDED.source
		RETURNING id::text`, id.Username, id.DisplayName, id.Email, source, role, id.AllGroups).Scan(&uid)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE users SET ldap_groups = $2 WHERE id = $1`, uid, core.NonNil(id.LDAPGroups)); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `DELETE FROM user_groups WHERE user_id = $1`, uid); err != nil {
		return nil, err
	}
	for _, g := range id.GroupIDs {
		if _, err := s.db.Exec(ctx, `INSERT INTO user_groups(user_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, uid, g); err != nil {
			return nil, err
		}
	}
	return s.loadUserByName(ctx, id.Username)
}

// VerifyMFA valide le second facteur d'une session en attente.
func (s *Service) VerifyMFA(ctx context.Context, token, code, ip string) error {
	sess, err := s.lookupSession(ctx, token)
	if err != nil {
		return err
	}
	if sess.MFAOK {
		return nil
	}
	var secretEnc []byte
	var recovery []string
	var username string
	if err := s.db.QueryRow(ctx, `SELECT username, totp_secret, recovery_codes FROM users WHERE id = $1`, sess.UserID).
		Scan(&username, &secretEnc, &recovery); err != nil {
		return err
	}
	ctx = core.WithActor(ctx, core.Actor{UserID: sess.UserID, Username: username, IP: ip})
	secret, err := s.secrets.Open(secretEnc)
	if err != nil {
		return err
	}
	ok := VerifyTOTP(string(secret), code, time.Now())
	usedRecovery := false
	if !ok {
		h := core.SHA256Hex(strings.ToLower(strings.TrimSpace(code)))
		for i, rc := range recovery {
			if rc == h {
				recovery = append(recovery[:i], recovery[i+1:]...)
				ok, usedRecovery = true, true
				break
			}
		}
	}
	if !ok {
		_ = s.audit.Record(ctx, "auth.mfa_failed", username, "", nil)
		return core.ErrUnauthorized("Code de vérification invalide")
	}
	if usedRecovery {
		if _, err := s.db.Exec(ctx, `UPDATE users SET recovery_codes = $2 WHERE id = $1`, sess.UserID, core.NonNil(recovery)); err != nil {
			return err
		}
	}
	if _, err := s.db.Exec(ctx, `UPDATE sessions SET mfa_ok = true WHERE id_hash = $1`, core.SHA256Hex(token)); err != nil {
		return err
	}
	_, _ = s.db.Exec(ctx, `UPDATE users SET last_login = now() WHERE id = $1`, sess.UserID)
	return s.audit.Record(ctx, "auth.login", username, "", map[string]any{"mfa": true, "recovery_code": usedRecovery, "recovery_left": len(recovery)})
}

// Session : session active.
type Session struct {
	UserID string
	CSRF   string
	MFAOK  bool
}

func (s *Service) lookupSession(ctx context.Context, token string) (*Session, error) {
	if token == "" {
		return nil, core.ErrUnauthorized("Session absente")
	}
	var sess Session
	err := s.db.QueryRow(ctx, `SELECT s.user_id::text, s.csrf_token, s.mfa_ok FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id_hash = $1 AND s.expires_at > now() AND NOT u.disabled`, core.SHA256Hex(token)).Scan(&sess.UserID, &sess.CSRF, &sess.MFAOK)
	if core.IsNoRows(err) {
		return nil, core.ErrUnauthorized("Session expirée")
	}
	return &sess, err
}

// LoadPrincipal charge les droits d'un utilisateur.
func (s *Service) LoadPrincipal(ctx context.Context, userID string) (*rbac.Principal, bool, error) {
	p := &rbac.Principal{}
	var totp bool
	err := s.db.QueryRow(ctx, `SELECT u.id::text, u.username, u.display_name, u.role, r.permissions, u.all_groups, u.totp_enabled,
		coalesce((SELECT array_agg(group_id::text) FROM user_groups WHERE user_id = u.id), '{}')
		FROM users u JOIN roles r ON r.name = u.role WHERE u.id = $1`, userID).
		Scan(&p.UserID, &p.Username, &p.DisplayName, &p.Role, &p.Permissions, &p.AllGroups, &totp, &p.GroupIDs)
	return p, totp, err
}

// Logout supprime la session.
func (s *Service) Logout(ctx context.Context, token string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE id_hash = $1`, core.SHA256Hex(token))
	return err
}

// CleanupSessions purge les sessions expirées.
func (s *Service) CleanupSessions(ctx context.Context) {
	_, _ = s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now()`)
}

// CreateLocalUser crée un compte local (utilisé par la CLI d'installation et l'admin).
func (s *Service) CreateLocalUser(ctx context.Context, username, displayName, email, password, role string, allGroups bool, groupIDs []string) (string, error) {
	if err := CheckPasswordPolicy(password); err != nil {
		return "", core.ErrBadRequest(err.Error())
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", err
	}
	var id string
	err = s.db.QueryRow(ctx, `INSERT INTO users(username, display_name, email, source, password_hash, role, all_groups)
		VALUES ($1,$2,$3,'local',$4,$5,$6) RETURNING id::text`, strings.TrimSpace(username), displayName, email, hash, role, allGroups).Scan(&id)
	if err != nil {
		return "", err
	}
	for _, g := range groupIDs {
		if _, err := s.db.Exec(ctx, `INSERT INTO user_groups(user_id, group_id) VALUES ($1,$2)`, id, g); err != nil {
			return "", err
		}
	}
	return id, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// tokenFrom lit le cookie de session.
func tokenFrom(r *http.Request) string {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

var errMFASetup = &core.APIError{Status: http.StatusForbidden, Code: "mfa_setup_required", Message: "Activez la double authentification (TOTP) pour continuer"}

// Middleware authentifie la requête, vérifie le CSRF sur les méthodes non sûres
// et place le principal et l'acteur dans le contexte. Les routes d'authentification
// (/api/auth/*) restent accessibles pendant l'activation obligatoire du MFA.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			s.serveToken(w, r, next, strings.TrimSpace(bearer))
			return
		}
		token := tokenFrom(r)
		sess, err := s.lookupSession(r.Context(), token)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if !sess.MFAOK {
			core.Fail(w, r, &core.APIError{Status: http.StatusUnauthorized, Code: "mfa_required", Message: "Second facteur requis"})
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if r.Header.Get(CSRFHeader) != sess.CSRF {
				core.Fail(w, r, core.ErrForbidden("Jeton CSRF invalide"))
				return
			}
		}
		p, totp, err := s.LoadPrincipal(r.Context(), sess.UserID)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if !totp && !strings.HasPrefix(r.URL.Path, "/api/auth/") && s.Security(r.Context()).RequireMFA {
			core.Fail(w, r, errMFASetup)
			return
		}
		ctx := rbac.With(r.Context(), p)
		ctx = core.WithActor(ctx, core.Actor{UserID: p.UserID, Username: p.Username, IP: core.ClientIP(r, s.cfg.TrustProxy)})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ErrNoUsers est renvoyé quand aucun compte n'existe encore.
var ErrNoUsers = errors.New("aucun utilisateur")

// CountUsers retourne le nombre de comptes.
func (s *Service) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// ---------- Jetons d'API (1.5) ----------

// TokenResolver : rend le principal d'un jeton d'API (droits du propriétaire ∩
// portées) et le nom du jeton, ou une erreur.
type TokenResolver func(ctx context.Context, token, ip string) (*rbac.Principal, string, error)

var tokenResolver TokenResolver

// RegisterTokenResolver installe la résolution des jetons (fonctionnalité apitokens).
func RegisterTokenResolver(fn TokenResolver) { tokenResolver = fn }

// tokenForbidden : routes refusées à un jeton (compte, double authentification,
// gestion des jetons eux-mêmes).
func tokenForbidden(path string) bool {
	return strings.HasPrefix(path, "/api/auth/") || path == "/api/tokens" || strings.HasPrefix(path, "/api/tokens/")
}

func (s *Service) serveToken(w http.ResponseWriter, r *http.Request, next http.Handler, token string) {
	if tokenResolver == nil {
		core.Fail(w, r, core.ErrUnauthorized("Jetons d'API indisponibles"))
		return
	}
	ip := core.ClientIP(r, s.cfg.TrustProxy)
	p, name, err := tokenResolver(r.Context(), token, ip)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tokenForbidden(r.URL.Path) {
		core.Fail(w, r, core.ErrForbidden("Route non accessible avec un jeton d'API"))
		return
	}
	// Pas de CSRF : le jeton n'est jamais envoyé automatiquement par un navigateur.
	ctx := rbac.With(r.Context(), p)
	ctx = core.WithActor(ctx, core.Actor{UserID: p.UserID, Username: p.Username, IP: ip, Via: "jeton " + name})
	next.ServeHTTP(w, r.WithContext(ctx))
}
