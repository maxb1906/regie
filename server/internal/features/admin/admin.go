// Package admin : journal d'audit (consultation, export, vérification de la
// chaîne de hachage), paramètres généraux et informations système.
package admin

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "admin", Order: 95, Register: register, RegisterPublic: func(r chi.Router, d *deps.Deps) {
		f := &feature{d: d}
		r.Get("/api/settings/general", f.getGeneral) // nom et bannière de l'écran de connexion
	}})
}

type feature struct{ d *deps.Deps }

// General : paramètres généraux affichés dans la console.
type General struct {
	OrgName  string `json:"org_name"`
	Banner   string `json:"banner"`   // message affiché sur l'écran de connexion
	Timezone string `json:"timezone"` // informatif (affichage)
}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("audit.read"))
		r.Get("/api/audit", f.list)
		r.Get("/api/audit/export.csv", f.export)
		r.Post("/api/audit/verify", f.verify)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Put("/api/settings/general", f.putGeneral)
		r.Get("/api/system", f.system)
	})
}

func (f *feature) list(w http.ResponseWriter, r *http.Request) {
	page, err := f.d.Audit.List(r.Context(), r, auditScope(r))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, page)
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (f *feature) export(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("per_page", "500")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="audit-`+time.Now().Format("20060102-1504")+`.csv"`)
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write([]string{"id", "date", "utilisateur", "ip", "action", "cible", "machine", "détail", "hash"})
	for p := 1; p <= 500; p++ {
		q.Set("page", strconv.Itoa(p))
		r.URL.RawQuery = q.Encode()
		page, err := f.d.Audit.List(r.Context(), r, auditScope(r))
		if err != nil || len(page.Items) == 0 {
			break
		}
		for _, e := range page.Items {
			mid := ""
			if e.MachineID != nil {
				mid = *e.MachineID
			}
			_ = cw.Write([]string{strconv.FormatInt(e.ID, 10), e.TS.Local().Format("2006-01-02 15:04:05"), csvSafe(e.Username), e.IP,
				csvSafe(e.Action), csvSafe(e.Target), mid, csvSafe(string(e.Detail)), e.Hash})
		}
		if len(page.Items) < 500 {
			break
		}
	}
	cw.Flush()
	_ = f.d.Audit.Record(r.Context(), "audit.export", "", "", nil)
}

func (f *feature) verify(w http.ResponseWriter, r *http.Request) {
	res, err := f.d.Audit.Verify(r.Context())
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "audit.verify", "", "", res)
	core.OK(w, res)
}

func (f *feature) getGeneral(w http.ResponseWriter, r *http.Request) {
	g := General{OrgName: "Régie", Timezone: time.Local.String()}
	_, _ = core.GetSetting(r.Context(), f.d.DB, "general", &g)
	core.OK(w, g)
}

func (f *feature) putGeneral(w http.ResponseWriter, r *http.Request) {
	var in General
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.OrgName = strings.TrimSpace(in.OrgName)
	if in.OrgName == "" {
		in.OrgName = "Régie"
	}
	if len(in.Banner) > 2000 {
		core.Fail(w, r, core.ErrBadRequest("Bannière trop longue (2000 caractères max.)"))
		return
	}
	if err := core.SetSetting(r.Context(), f.d.DB, "general", in); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "settings.general", in.OrgName, "", in)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) system(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"go_version": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH, "time": time.Now(),
		"agents_online": f.d.Hub.OnlineCount(), "public_url": f.d.Cfg.PublicURL, "agent_url": f.d.Cfg.AgentURL}
	var dbSize string
	_ = f.d.DB.QueryRow(ctx, `SELECT pg_size_pretty(pg_database_size(current_database()))`).Scan(&dbSize)
	out["db_size"] = dbSize
	var pgVersion string
	_ = f.d.DB.QueryRow(ctx, `SHOW server_version`).Scan(&pgVersion)
	out["postgres_version"] = pgVersion
	counts := map[string]int64{}
	for _, t := range []string{"machines", "users", "jobs", "audit_log", "metrics", "machine_events", "packages", "scripts", "policies"} {
		var n int64
		if f.d.DB.QueryRow(ctx, `SELECT count(*) FROM `+t).Scan(&n) == nil {
			counts[t] = n
		}
	}
	out["counts"] = counts
	var migrations []string
	if rows, err := f.d.DB.Query(ctx, `SELECT name FROM schema_migrations ORDER BY name`); err == nil {
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				migrations = append(migrations, v)
			}
		}
		rows.Close()
	}
	out["migrations"] = core.NonNil(migrations)
	out["ca_not_after"] = f.d.CA.NotAfter()
	out["dev"] = f.d.Cfg.Dev
	core.OK(w, out)
}

// auditScope : un compte limité à des groupes ne voit que les entrées
// concernant les machines de son périmètre, et ses propres actions.
func auditScope(r *http.Request) func(args *[]any) string {
	p := rbac.From(r.Context())
	if p.Unrestricted() {
		return nil
	}
	return func(args *[]any) string {
		s := p.Scope("m.group_id", args)
		*args = append(*args, p.UserID)
		return fmt.Sprintf("(machine_id IN (SELECT m.id FROM machines m WHERE %s) OR user_id::text = $%d)", s, len(*args))
	}
}
