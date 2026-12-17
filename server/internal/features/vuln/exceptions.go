package vuln

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/rbac"
)

// Exceptions (1.5) : une CVE ou un correctif accepté pour tout le parc ou un
// groupe, avec un motif et une échéance obligatoire (un an au plus). Masqué
// jusqu'à l'échéance, puis réaffiché sans rien faire.

// MaxExceptionAge : durée maximale d'une exception.
const MaxExceptionAge = 366 * 24 * time.Hour

// ExceptionActive : l'exception masque-t-elle encore la vulnérabilité ?
func ExceptionActive(expires, now time.Time) bool { return now.Before(expires) }

// exceptionSQL : condition « pas d'exception active » pour une ligne v de
// vuln_machine_cves sur une machine m.
const exceptionSQL = `NOT EXISTS (SELECT 1 FROM vuln_exceptions x WHERE x.expires_at > now()
	AND (x.group_id IS NULL OR x.group_id = m.group_id)
	AND ((x.kind = 'cve' AND x.value = v.cve) OR (x.kind = 'fix' AND x.value = v.fix_id AND v.fix_id <> '')))`

var (
	cveID = regexp.MustCompile(`^CVE-\d{4}-\d{4,}$`)
	fixID = regexp.MustCompile(`^(pkg|kb|winget):\S+$`)
)

type exception struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Value     string    `json:"value"`
	GroupID   *string   `json:"group_id"`
	GroupName *string   `json:"group_name"`
	Reason    string    `json:"reason"`
	ExpiresAt time.Time `json:"expires_at"`
	Active    bool      `json:"active"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

func (f *feature) listExceptions(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT x.id::text, x.kind, x.value, x.group_id::text, g.name, x.reason, x.expires_at, x.created_by, x.created_at
		FROM vuln_exceptions x LEFT JOIN groups g ON g.id = x.group_id ORDER BY x.expires_at`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []exception{}
	now := time.Now()
	p := rbac.From(r.Context())
	for rows.Next() {
		var x exception
		if err := rows.Scan(&x.ID, &x.Kind, &x.Value, &x.GroupID, &x.GroupName, &x.Reason, &x.ExpiresAt, &x.CreatedBy, &x.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		if x.GroupID != nil && !p.CanGroup(*x.GroupID) {
			continue
		}
		x.Active = ExceptionActive(x.ExpiresAt, now)
		out = append(out, x)
	}
	core.OK(w, out)
}

func (f *feature) createException(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind      string    `json:"kind"`
		Value     string    `json:"value"`
		GroupID   string    `json:"group_id"`
		Reason    string    `json:"reason"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Value = strings.TrimSpace(in.Value)
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case in.Kind == "cve" && !cveID.MatchString(strings.ToUpper(in.Value)):
		core.Fail(w, r, core.ErrBadRequest("Identifiant de CVE invalide"))
		return
	case in.Kind == "fix" && !fixID.MatchString(in.Value):
		core.Fail(w, r, core.ErrBadRequest("Identifiant de correctif invalide"))
		return
	case in.Kind != "cve" && in.Kind != "fix":
		core.Fail(w, r, core.ErrBadRequest("Type d’exception invalide"))
		return
	case in.Reason == "":
		core.Fail(w, r, core.ErrBadRequest("Motif obligatoire"))
		return
	case in.ExpiresAt.IsZero() || !in.ExpiresAt.After(time.Now()):
		core.Fail(w, r, core.ErrBadRequest("Échéance obligatoire, dans le futur"))
		return
	case in.ExpiresAt.After(time.Now().Add(MaxExceptionAge)):
		core.Fail(w, r, core.ErrBadRequest("Échéance à un an au plus"))
		return
	}
	if in.Kind == "cve" {
		in.Value = strings.ToUpper(in.Value)
	}
	p := rbac.From(r.Context())
	var gid any
	if in.GroupID != "" {
		if !p.CanGroup(in.GroupID) {
			core.Fail(w, r, core.ErrForbidden("Groupe hors de votre périmètre"))
			return
		}
		gid = in.GroupID
	} else if !p.Unrestricted() {
		core.Fail(w, r, core.ErrForbidden("Choisissez un groupe de votre périmètre"))
		return
	}
	var id string
	if err := f.d.DB.QueryRow(r.Context(), `INSERT INTO vuln_exceptions(kind, value, group_id, reason, expires_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id::text`, in.Kind, in.Value, gid, in.Reason, in.ExpiresAt, p.Username).Scan(&id); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.exception", in.Value, "", map[string]any{"kind": in.Kind, "group_id": in.GroupID, "reason": in.Reason, "expires_at": in.ExpiresAt})
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteException(w http.ResponseWriter, r *http.Request) {
	var value string
	var gid *string
	err := f.d.DB.QueryRow(r.Context(), `SELECT value, group_id::text FROM vuln_exceptions WHERE id::text=$1`, chi.URLParam(r, "id")).Scan(&value, &gid)
	p := rbac.From(r.Context())
	if core.IsNoRows(err) || (err == nil && ((gid == nil && !p.Unrestricted()) || (gid != nil && !p.CanGroup(*gid)))) {
		core.Fail(w, r, core.ErrNotFound("Exception introuvable"))
		return
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM vuln_exceptions WHERE id::text=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "vuln.exception.delete", value, "", nil)
	core.OK(w, map[string]any{"deleted": true})
}
