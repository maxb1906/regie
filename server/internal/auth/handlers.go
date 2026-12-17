package auth

import (
	"encoding/base64"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func (s *Service) setCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   strings.HasPrefix(s.cfg.PublicURL, "https://"),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   maxAge,
	})
}

// PublicRoutes : routes accessibles sans session complète.
func (s *Service) PublicRoutes(r chi.Router) {
	r.Post("/api/auth/login", s.handleLogin)
	r.Post("/api/auth/mfa", s.handleMFA)
	r.Post("/api/auth/logout", s.handleLogout)
	r.Get("/api/auth/me", s.handleMe)
}

// ProtectedRoutes : routes nécessitant une session (montées derrière Middleware).
func (s *Service) ProtectedRoutes(r chi.Router) {
	r.Post("/api/auth/password", s.handleChangePassword)
	r.Post("/api/auth/totp/setup", s.handleTOTPSetup)
	r.Post("/api/auth/totp/enable", s.handleTOTPEnable)
	r.Post("/api/auth/totp/disable", s.handleTOTPDisable)
	r.Post("/api/auth/recovery-codes", s.handleRegenRecovery)

	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("users.admin"))
		r.Get("/api/users", s.handleListUsers)
		r.Post("/api/users", s.handleCreateUser)
		r.Put("/api/users/{id}", s.handleUpdateUser)
		r.Delete("/api/users/{id}", s.handleDeleteUser)
		r.Post("/api/users/{id}/reset-mfa", s.handleResetMFA)
		r.Post("/api/users/{id}/password", s.handleSetPassword)
		r.Get("/api/roles", s.handleRoles)
		r.Get("/api/settings/security", s.handleGetSecurity)
		r.Put("/api/settings/security", s.handlePutSecurity)
	})
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	res, err := s.Login(r.Context(), in.Username, in.Password, core.ClientIP(r, s.cfg.TrustProxy), r.UserAgent())
	if err != nil {
		time.Sleep(300 * time.Millisecond) // ralentit le bourrage d'identifiants
		core.Fail(w, r, err)
		return
	}
	s.setCookie(w, res.Token, s.cfg.SessionHours*3600)
	core.OK(w, map[string]any{"mfa_required": res.MFARequired, "csrf_token": res.CSRF})
}

func (s *Service) handleMFA(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.VerifyMFA(r.Context(), tokenFrom(r), in.Code, core.ClientIP(r, s.cfg.TrustProxy)); err != nil {
		time.Sleep(300 * time.Millisecond)
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	if t := tokenFrom(r); t != "" {
		if sess, err := s.lookupSession(r.Context(), t); err == nil {
			// Le CSRF protège aussi la déconnexion.
			if r.Header.Get(CSRFHeader) != sess.CSRF {
				core.Fail(w, r, core.ErrForbidden("Jeton CSRF invalide"))
				return
			}
		}
		_ = s.Logout(r.Context(), t)
	}
	s.setCookie(w, "", -1)
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) {
	sess, err := s.lookupSession(r.Context(), tokenFrom(r))
	if err != nil {
		core.OK(w, map[string]any{"authenticated": false})
		return
	}
	if !sess.MFAOK {
		core.OK(w, map[string]any{"authenticated": false, "mfa_required": true, "csrf_token": sess.CSRF})
		return
	}
	p, totp, err := s.LoadPrincipal(r.Context(), sess.UserID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{
		"authenticated":      true,
		"csrf_token":         sess.CSRF,
		"user":               p,
		"totp_enabled":       totp,
		"mfa_setup_required": !totp && s.Security(r.Context()).RequireMFA,
	})
}

func (s *Service) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	var hash *string
	var source string
	if err := s.db.QueryRow(r.Context(), `SELECT password_hash, source FROM users WHERE id=$1`, p.UserID).Scan(&hash, &source); err != nil {
		core.Fail(w, r, err)
		return
	}
	if source != "local" || hash == nil {
		core.Fail(w, r, core.ErrBadRequest("Le mot de passe de ce compte est géré par l'annuaire"))
		return
	}
	if !VerifyPassword(in.Current, *hash) {
		core.Fail(w, r, core.ErrBadRequest("Mot de passe actuel incorrect"))
		return
	}
	if err := CheckPasswordPolicy(in.New); err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	nh, err := HashPassword(in.New)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET password_hash=$2 WHERE id=$1`, p.UserID, nh); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Invalide les autres sessions.
	_, _ = s.db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1 AND id_hash <> $2`, p.UserID, core.SHA256Hex(tokenFrom(r)))
	if err := s.audit.Record(r.Context(), "auth.password_changed", p.Username, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleTOTPSetup(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	var enabled bool
	if err := s.db.QueryRow(r.Context(), `SELECT totp_enabled FROM users WHERE id=$1`, p.UserID).Scan(&enabled); err != nil {
		core.Fail(w, r, err)
		return
	}
	if enabled {
		core.Fail(w, r, core.ErrConflict("La double authentification est déjà active"))
		return
	}
	secret := NewTOTPSecret()
	enc, err := s.secrets.Seal([]byte(secret))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET totp_secret=$2 WHERE id=$1`, p.UserID, enc); err != nil {
		core.Fail(w, r, err)
		return
	}
	uri := TOTPURL("Régie", p.Username, secret)
	png, err := qrcode.Encode(uri, qrcode.Medium, 220)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"secret": secret, "otpauth_url": uri, "qr_png": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
}

func (s *Service) handleTOTPEnable(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	var in struct {
		Code string `json:"code"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	var enc []byte
	if err := s.db.QueryRow(r.Context(), `SELECT totp_secret FROM users WHERE id=$1`, p.UserID).Scan(&enc); err != nil || enc == nil {
		core.Fail(w, r, core.ErrBadRequest("Lancez d'abord la configuration TOTP"))
		return
	}
	secret, err := s.secrets.Open(enc)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if !VerifyTOTP(string(secret), in.Code, time.Now()) {
		core.Fail(w, r, core.ErrBadRequest("Code incorrect : vérifiez l'heure de votre téléphone"))
		return
	}
	codes := NewRecoveryCodes()
	hashed := make([]string, len(codes))
	for i, c := range codes {
		hashed[i] = core.SHA256Hex(c)
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET totp_enabled=true, recovery_codes=$2 WHERE id=$1`, p.UserID, hashed); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.audit.Record(r.Context(), "auth.mfa_enabled", p.Username, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"recovery_codes": codes})
}

func (s *Service) handleRegenRecovery(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	codes := NewRecoveryCodes()
	hashed := make([]string, len(codes))
	for i, c := range codes {
		hashed[i] = core.SHA256Hex(c)
	}
	tag, err := s.db.Exec(r.Context(), `UPDATE users SET recovery_codes=$2 WHERE id=$1 AND totp_enabled`, p.UserID, hashed)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrBadRequest("La double authentification n'est pas active"))
		return
	}
	if err := s.audit.Record(r.Context(), "auth.recovery_regenerated", p.Username, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"recovery_codes": codes})
}

func (s *Service) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	p := rbac.From(r.Context())
	if s.Security(r.Context()).RequireMFA {
		core.Fail(w, r, core.ErrForbidden("La double authentification est obligatoire sur cette instance"))
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	var hash *string
	if err := s.db.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, p.UserID).Scan(&hash); err != nil {
		core.Fail(w, r, err)
		return
	}
	if hash == nil || !VerifyPassword(in.Password, *hash) {
		core.Fail(w, r, core.ErrBadRequest("Mot de passe incorrect"))
		return
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE users SET totp_enabled=false, totp_secret=NULL, recovery_codes='{}' WHERE id=$1`, p.UserID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.audit.Record(r.Context(), "auth.mfa_disabled", p.Username, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// UserView : représentation API d'un utilisateur.
type UserView struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Source      string     `json:"source"`
	Role        string     `json:"role"`
	AllGroups   bool       `json:"all_groups"`
	GroupIDs    []string   `json:"group_ids"`
	TOTPEnabled bool       `json:"totp_enabled"`
	Disabled    bool       `json:"disabled"`
	LastLogin   *time.Time `json:"last_login"`
	CreatedAt   time.Time  `json:"created_at"`
}

func (s *Service) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT u.id::text, u.username, u.display_name, u.email, u.source, u.role, u.all_groups,
		coalesce((SELECT array_agg(group_id::text) FROM user_groups WHERE user_id=u.id), '{}'), u.totp_enabled, u.disabled, u.last_login, u.created_at
		FROM users u ORDER BY lower(u.username)`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []UserView{}
	for rows.Next() {
		var u UserView
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Source, &u.Role, &u.AllGroups, &u.GroupIDs, &u.TOTPEnabled, &u.Disabled, &u.LastLogin, &u.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, u)
	}
	core.OK(w, out)
}

type userInput struct {
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Email       string   `json:"email"`
	Password    string   `json:"password"`
	Role        string   `json:"role"`
	AllGroups   bool     `json:"all_groups"`
	GroupIDs    []string `json:"group_ids"`
	Disabled    bool     `json:"disabled"`
}

func (s *Service) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var in userInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Username) == "" || in.Role == "" {
		core.Fail(w, r, core.ErrBadRequest("Identifiant et rôle obligatoires"))
		return
	}
	id, err := s.CreateLocalUser(r.Context(), in.Username, in.DisplayName, in.Email, in.Password, in.Role, in.AllGroups, in.GroupIDs)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.audit.Record(r.Context(), "user.create", in.Username, "", map[string]any{"role": in.Role, "all_groups": in.AllGroups, "groups": in.GroupIDs}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.JSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (s *Service) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in userInput
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	p := rbac.From(r.Context())
	if id == p.UserID && (in.Disabled || in.Role != p.Role) {
		core.Fail(w, r, core.ErrBadRequest("Vous ne pouvez pas modifier votre propre rôle ni désactiver votre compte"))
		return
	}
	tag, err := s.db.Exec(r.Context(), `UPDATE users SET display_name=$2, email=$3, role=$4, all_groups=$5, disabled=$6 WHERE id=$1`,
		id, in.DisplayName, in.Email, in.Role, in.AllGroups, in.Disabled)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		core.Fail(w, r, core.ErrNotFound("Utilisateur introuvable"))
		return
	}
	_, _ = s.db.Exec(r.Context(), `DELETE FROM user_groups WHERE user_id=$1`, id)
	for _, g := range in.GroupIDs {
		if _, err := s.db.Exec(r.Context(), `INSERT INTO user_groups(user_id, group_id) VALUES ($1,$2)`, id, g); err != nil {
			core.Fail(w, r, err)
			return
		}
	}
	if in.Disabled {
		_, _ = s.db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id)
	}
	if err := s.audit.Record(r.Context(), "user.update", id, "", map[string]any{"role": in.Role, "all_groups": in.AllGroups, "groups": in.GroupIDs, "disabled": in.Disabled}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == rbac.From(r.Context()).UserID {
		core.Fail(w, r, core.ErrBadRequest("Vous ne pouvez pas supprimer votre propre compte"))
		return
	}
	var name string
	if err := s.db.QueryRow(r.Context(), `DELETE FROM users WHERE id=$1 RETURNING username`, id).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.audit.Record(r.Context(), "user.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleResetMFA(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var name string
	if err := s.db.QueryRow(r.Context(), `UPDATE users SET totp_enabled=false, totp_secret=NULL, recovery_codes='{}' WHERE id=$1 RETURNING username`, id).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = s.db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id)
	if err := s.audit.Record(r.Context(), "user.mfa_reset", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleSetPassword(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var in struct {
		Password string `json:"password"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := CheckPasswordPolicy(in.Password); err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	h, err := HashPassword(in.Password)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var name string
	if err := s.db.QueryRow(r.Context(), `UPDATE users SET password_hash=$2, failed_logins=0, locked_until=NULL WHERE id=$1 AND source='local' RETURNING username`, id, h).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	_, _ = s.db.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id)
	if err := s.audit.Record(r.Context(), "user.password_reset", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (s *Service) handleRoles(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT name, label, permissions FROM roles ORDER BY name`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type role struct {
		Name        string   `json:"name"`
		Label       string   `json:"label"`
		Permissions []string `json:"permissions"`
	}
	out := []role{}
	for rows.Next() {
		var ro role
		if err := rows.Scan(&ro.Name, &ro.Label, &ro.Permissions); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, ro)
	}
	core.OK(w, out)
}

func (s *Service) handleGetSecurity(w http.ResponseWriter, r *http.Request) {
	core.OK(w, s.Security(r.Context()))
}

func (s *Service) handlePutSecurity(w http.ResponseWriter, r *http.Request) {
	var in SecuritySettings
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := core.SetSetting(r.Context(), s.db, "security", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := s.audit.Record(r.Context(), "settings.security", "security", "", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, in)
}
