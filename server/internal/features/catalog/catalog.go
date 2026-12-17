// Package catalog (lot L10) : catalogue d'applications, paquets hébergés
// (MSI/EXE/PKG/DEB/RPM…) avec empreinte SHA-256, déploiement et désinstallation
// sur cibles, état de conformité par machine.
package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/server/internal/agentgw"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "catalog", Order: 50, Register: register, RegisterAgent: registerAgent})
}

type feature struct{ d *deps.Deps }

var installerTypes = []string{"msi", "exe", "pkg", "deb", "rpm", "sh", "ps1", "zip", "dmg"}

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	d.Jobs.OnResult(proto.ModuleSoftware, f.onResult)
	d.Provide("catalog", f)
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("catalog.read"))
		r.Get("/api/catalog/packages", f.listPackages)
		r.Get("/api/catalog/apps", f.listApps)
		r.Get("/api/catalog/apps/{id}", f.getApp)
		r.Get("/api/catalog/apps/{id}/status", f.appStatus)
		r.Get("/api/catalog/assignments", f.listAssignments)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("catalog.write"))
		r.Post("/api/catalog/packages", f.upload)
		r.Delete("/api/catalog/packages/{id}", f.deletePackage)
		r.Post("/api/catalog/apps", f.saveApp)
		r.Put("/api/catalog/apps/{id}", f.saveApp)
		r.Delete("/api/catalog/apps/{id}", f.deleteApp)
		r.Delete("/api/catalog/assignments/{id}", f.deleteAssignment)
	})
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("catalog.deploy"))
		r.Post("/api/catalog/apps/{id}/deploy", f.deploy)
		r.Post("/api/catalog/apps/{id}/remediate", f.remediate)
	})
}

func registerAgent(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.Get("/packages/{id}", f.agentDownload)
}

// ---------- Paquets ----------

type Package struct {
	ID         string    `json:"id"`
	FileName   string    `json:"file_name"`
	Size       int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
	UploadedBy string    `json:"uploaded_by"`
	UploadedAt time.Time `json:"uploaded_at"`
	UsedBy     int       `json:"used_by"`
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._ +()-]`)

// sanitizeName retire tout composant de chemin et les caractères à risque.
func sanitizeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = unsafeName.ReplaceAllString(name, "_")
	name = strings.TrimLeft(name, ".")
	if name == "" || name == "_" {
		name = "paquet.bin"
	}
	if len(name) > 150 {
		name = name[len(name)-150:]
	}
	return name
}

func (f *feature) listPackages(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT p.id::text, p.file_name, p.size_bytes, p.sha256, p.uploaded_by, p.uploaded_at,
		(SELECT count(*) FROM apps a WHERE a.package_id=p.id) FROM packages p ORDER BY p.uploaded_at DESC`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Package{}
	for rows.Next() {
		var p Package
		if err := rows.Scan(&p.ID, &p.FileName, &p.Size, &p.SHA256, &p.UploadedBy, &p.UploadedAt, &p.UsedBy); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, p)
	}
	core.OK(w, out)
}

// upload : multipart (champ « file »), écrit en flux sur disque avec calcul du SHA-256.
func (f *feature) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<30)
	mr, err := r.MultipartReader()
	if err != nil {
		core.Fail(w, r, core.ErrBadRequest("Envoi multipart attendu"))
		return
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			core.Fail(w, r, core.ErrBadRequest("Fichier manquant (champ « file »)"))
			return
		}
		if err != nil {
			core.Fail(w, r, core.ErrBadRequest("Envoi interrompu"))
			return
		}
		if part.FormName() != "file" {
			continue
		}
		name := sanitizeName(part.FileName())
		dir := f.d.Cfg.Path("packages", core.RandomToken(12))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			core.Fail(w, r, err)
			return
		}
		path := filepath.Join(dir, name)
		out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, h), part)
		out.Close()
		if err != nil {
			os.RemoveAll(dir)
			core.Fail(w, r, core.ErrBadRequest("Envoi interrompu : "+err.Error()))
			return
		}
		sum := hex.EncodeToString(h.Sum(nil))
		var id string
		if err := f.d.DB.QueryRow(r.Context(), `INSERT INTO packages(file_name, size_bytes, sha256, storage_path, uploaded_by) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			name, n, sum, path, rbac.From(r.Context()).Username).Scan(&id); err != nil {
			os.RemoveAll(dir)
			core.Fail(w, r, err)
			return
		}
		if err := f.d.Audit.Record(r.Context(), "package.upload", name, "", map[string]any{"id": id, "sha256": sum, "size": n}); err != nil {
			core.Fail(w, r, err)
			return
		}
		core.JSON(w, http.StatusCreated, Package{ID: id, FileName: name, Size: n, SHA256: sum})
		return
	}
}

func (f *feature) deletePackage(w http.ResponseWriter, r *http.Request) {
	var path, name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM packages WHERE id=$1 RETURNING storage_path, file_name`, chi.URLParam(r, "id")).Scan(&path, &name); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Ne supprime que sous data_dir/packages (défense en profondeur).
	if root := f.d.Cfg.Path("packages"); strings.HasPrefix(filepath.Clean(path), filepath.Clean(root)+string(os.PathSeparator)) {
		_ = os.RemoveAll(filepath.Dir(path))
	}
	if err := f.d.Audit.Record(r.Context(), "package.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) agentDownload(w http.ResponseWriter, r *http.Request) {
	machineID := agentgw.MachineFrom(r.Context())
	var path, name string
	if err := f.d.DB.QueryRow(r.Context(), `SELECT storage_path, file_name FROM packages WHERE id::text=$1`, chi.URLParam(r, "id")).Scan(&path, &name); err != nil {
		http.NotFound(w, r)
		return
	}
	fh, err := os.Open(path)
	if err != nil {
		http.Error(w, "paquet absent du stockage", http.StatusGone)
		return
	}
	defer fh.Close()
	st, _ := fh.Stat()
	f.d.Log.Info("téléchargement de paquet", "machine", machineID, "paquet", name)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, st.ModTime(), fh)
}

// ---------- Applications ----------

type App struct {
	ID            string              `json:"id"`
	Name          string              `json:"name"`
	Version       string              `json:"version"`
	Publisher     string              `json:"publisher"`
	OS            string              `json:"os"`
	PackageID     *string             `json:"package_id"`
	PackageName   *string             `json:"package_name"`
	PackageSHA256 *string             `json:"package_sha256"`
	InstallerType string              `json:"installer_type"`
	InstallArgs   string              `json:"install_args"`
	UninstallCmd  string              `json:"uninstall_cmd"`
	Detection     proto.DetectionRule `json:"detection"`
	SuccessCodes  []int32             `json:"success_codes"`
	Notes         string              `json:"notes"`
	Installed     int                 `json:"installed"`
	Failed        int                 `json:"failed"`
	CreatedAt     time.Time           `json:"created_at"`
	UpdatedAt     time.Time           `json:"updated_at"`
}

const appCols = `a.id::text, a.name, a.version, a.publisher, a.os, a.package_id::text, p.file_name, p.sha256, a.installer_type, a.install_args, a.uninstall_cmd,
	a.detection, a.success_codes, a.notes,
	(SELECT count(*) FROM app_status s WHERE s.app_id=a.id AND s.state='installed'),
	(SELECT count(*) FROM app_status s WHERE s.app_id=a.id AND s.state='failed'), a.created_at, a.updated_at`

func scanApp(row interface{ Scan(...any) error }) (App, error) {
	var a App
	var det []byte
	err := row.Scan(&a.ID, &a.Name, &a.Version, &a.Publisher, &a.OS, &a.PackageID, &a.PackageName, &a.PackageSHA256, &a.InstallerType, &a.InstallArgs, &a.UninstallCmd,
		&det, &a.SuccessCodes, &a.Notes, &a.Installed, &a.Failed, &a.CreatedAt, &a.UpdatedAt)
	_ = json.Unmarshal(det, &a.Detection)
	return a, err
}

func (f *feature) listApps(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT `+appCols+` FROM apps a LEFT JOIN packages p ON p.id=a.package_id ORDER BY lower(a.name), a.version`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	core.OK(w, out)
}

func (f *feature) loadApp(ctx context.Context, id string) (App, error) {
	return scanApp(f.d.DB.QueryRow(ctx, `SELECT `+appCols+` FROM apps a LEFT JOIN packages p ON p.id=a.package_id WHERE a.id::text=$1`, id))
}

func (f *feature) getApp(w http.ResponseWriter, r *http.Request) {
	a, err := f.loadApp(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, a)
}

func (f *feature) saveApp(w http.ResponseWriter, r *http.Request) {
	var in App
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		core.Fail(w, r, core.ErrBadRequest("Nom obligatoire"))
		return
	}
	if !slices.Contains([]string{"windows", "linux", "darwin"}, in.OS) {
		core.Fail(w, r, core.ErrBadRequest("Système cible invalide"))
		return
	}
	if !slices.Contains(installerTypes, in.InstallerType) {
		core.Fail(w, r, core.ErrBadRequest("Type d'installeur invalide"))
		return
	}
	if !slices.Contains([]string{"software", "file", "registry", "command", ""}, in.Detection.Type) {
		core.Fail(w, r, core.ErrBadRequest("Règle de détection invalide"))
		return
	}
	if in.Detection.Type == "" {
		in.Detection = proto.DetectionRule{Type: "software", Value: in.Name}
	}
	if in.PackageID != nil && *in.PackageID == "" {
		in.PackageID = nil
	}
	if len(in.SuccessCodes) == 0 {
		in.SuccessCodes = []int32{0, 3010}
	}
	det, _ := json.Marshal(in.Detection)
	id := chi.URLParam(r, "id")
	var err error
	if id == "" {
		err = f.d.DB.QueryRow(r.Context(), `INSERT INTO apps(name, version, publisher, os, package_id, installer_type, install_args, uninstall_cmd, detection, success_codes, notes)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id::text`,
			in.Name, in.Version, in.Publisher, in.OS, in.PackageID, in.InstallerType, in.InstallArgs, in.UninstallCmd, det, in.SuccessCodes, in.Notes).Scan(&id)
	} else {
		_, err = f.d.DB.Exec(r.Context(), `UPDATE apps SET name=$2, version=$3, publisher=$4, os=$5, package_id=$6, installer_type=$7, install_args=$8,
			uninstall_cmd=$9, detection=$10, success_codes=$11, notes=$12, updated_at=now() WHERE id=$1`,
			id, in.Name, in.Version, in.Publisher, in.OS, in.PackageID, in.InstallerType, in.InstallArgs, in.UninstallCmd, det, in.SuccessCodes, in.Notes)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "app.save", in.Name+" "+in.Version, "", map[string]any{"id": id, "package_id": in.PackageID, "args": in.InstallArgs}); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": id})
}

func (f *feature) deleteApp(w http.ResponseWriter, r *http.Request) {
	var name string
	if err := f.d.DB.QueryRow(r.Context(), `DELETE FROM apps WHERE id=$1 RETURNING name || ' ' || version`, chi.URLParam(r, "id")).Scan(&name); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := f.d.Audit.Record(r.Context(), "app.delete", name, "", nil); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// Request construit le payload agent d'une application.
func (a App) Request() proto.SoftwareRequest {
	codes := make([]int, len(a.SuccessCodes))
	for i, c := range a.SuccessCodes {
		codes[i] = int(c)
	}
	req := proto.SoftwareRequest{
		AppID: a.ID, Name: a.Name, Version: a.Version, InstallerType: a.InstallerType,
		InstallArgs: a.InstallArgs, UninstallCmd: a.UninstallCmd, Detection: a.Detection, SuccessCodes: codes,
	}
	if a.PackageID != nil {
		req.PackageURL = "/agent/x/packages/" + *a.PackageID
		req.PackageSHA256 = deref(a.PackageSHA256)
		req.FileName = deref(a.PackageName)
	}
	return req
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DeployApp lance l'installation (ou la désinstallation / détection) d'une application.
// Exposé aux autres fonctionnalités via d.Service("catalog") (ex. prise de main).
func (f *feature) DeployApp(ctx context.Context, appID, action string, t core.Targets) (string, error) {
	a, err := f.loadApp(ctx, appID)
	if err != nil {
		return "", err
	}
	if action == proto.SoftwareInstall && a.PackageID == nil && a.InstallerType != "sh" && a.InstallerType != "ps1" {
		return "", core.ErrBadRequest("Aucun paquet associé à cette application")
	}
	// Ne cible que les machines du bon système.
	ids, err := core.ResolveTargets(ctx, f.d.DB, t)
	if err != nil {
		return "", err
	}
	var filtered []string
	rows, err := f.d.DB.Query(ctx, `SELECT id::text FROM machines WHERE id::text = ANY($1::text[]) AND os=$2`, core.NonNil(ids), a.OS)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			filtered = append(filtered, id)
		}
	}
	rows.Close()
	if len(filtered) == 0 {
		return "", core.ErrBadRequest("Aucune machine ciblée ne tourne sous " + a.OS)
	}
	label := map[string]string{proto.SoftwareInstall: "Installation", proto.SoftwareUninstall: "Désinstallation", proto.SoftwareDetect: "Détection"}[action]
	jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{
		Module: proto.ModuleSoftware, Action: action, Description: fmt.Sprintf("%s : %s %s", label, a.Name, a.Version),
		Payload: a.Request(), Targets: core.Targets{MachineIDs: filtered}, TimeoutSeconds: 3600, Source: "app:" + a.ID,
	})
	if err != nil {
		return "", err
	}
	for _, m := range filtered {
		_, _ = f.d.DB.Exec(ctx, `INSERT INTO app_status(app_id, machine_id, state, job_id) VALUES ($1,$2,'pending',$3)
			ON CONFLICT (app_id, machine_id) DO UPDATE SET state='pending', job_id=EXCLUDED.job_id, detail='', updated_at=now()`, a.ID, m, jobID)
	}
	return jobID, nil
}

func (f *feature) deploy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Targets core.Targets `json:"targets"`
		Action  string       `json:"action"` // install | uninstall | detect
		Assign  bool         `json:"assign"` // enregistrer comme affectation (conformité)
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Action == "" {
		in.Action = proto.SoftwareInstall
	}
	if !slices.Contains([]string{proto.SoftwareInstall, proto.SoftwareUninstall, proto.SoftwareDetect}, in.Action) {
		core.Fail(w, r, core.ErrBadRequest("Action invalide"))
		return
	}
	if err := rbac.CheckTargets(r.Context(), f.d.DB, rbac.From(r.Context()), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	appID := chi.URLParam(r, "id")
	jobID, err := f.DeployApp(r.Context(), appID, in.Action, in.Targets)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if in.Assign && in.Action != proto.SoftwareDetect {
		t, _ := json.Marshal(in.Targets)
		_, _ = f.d.DB.Exec(r.Context(), `INSERT INTO app_assignments(app_id, targets, intent, created_by) VALUES ($1,$2,$3,$4)`,
			appID, t, in.Action, rbac.From(r.Context()).Username)
	}
	core.OK(w, map[string]any{"job_id": jobID})
}

// onResult met à jour l'état de l'application sur la machine.
func (f *feature) onResult(ctx context.Context, res jobs.Result) {
	var req proto.SoftwareRequest
	if json.Unmarshal(res.Payload, &req) != nil || req.AppID == "" {
		return
	}
	var out proto.SoftwareResult
	_ = json.Unmarshal(res.Data, &out)
	state := "not_installed"
	switch {
	case res.Status != proto.StatusSuccess && res.Action != proto.SoftwareDetect:
		state = "failed"
	case out.Installed:
		state = "installed"
	}
	detail := res.Error
	if out.RebootRequired {
		detail = strings.TrimSpace(detail + " Redémarrage requis.")
	}
	_, _ = f.d.DB.Exec(ctx, `INSERT INTO app_status(app_id, machine_id, state, detail, job_id) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (app_id, machine_id) DO UPDATE SET state=EXCLUDED.state, detail=EXCLUDED.detail, job_id=EXCLUDED.job_id, updated_at=now()`,
		req.AppID, res.MachineID, state, detail, res.JobID)
}

type statusRow struct {
	MachineID string     `json:"machine_id"`
	Hostname  string     `json:"hostname"`
	Online    bool       `json:"online"`
	State     string     `json:"state"`
	Detail    string     `json:"detail"`
	Assigned  bool       `json:"assigned"`
	JobID     *string    `json:"job_id"`
	UpdatedAt *time.Time `json:"updated_at"`
}

// compliance calcule l'état par machine : machines affectées + machines ayant un état connu.
func (f *feature) compliance(ctx context.Context, p *rbac.Principal, appID string) ([]statusRow, error) {
	a, err := f.loadApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	assigned := map[string]bool{}
	rows, err := f.d.DB.Query(ctx, `SELECT targets FROM app_assignments WHERE app_id=$1 AND intent='install'`, appID)
	if err != nil {
		return nil, err
	}
	var specs []core.Targets
	for rows.Next() {
		var raw []byte
		var t core.Targets
		if rows.Scan(&raw) == nil && json.Unmarshal(raw, &t) == nil {
			specs = append(specs, t)
		}
	}
	rows.Close()
	for _, t := range specs {
		ids, _ := core.ResolveTargets(ctx, f.d.DB, t)
		for _, id := range ids {
			assigned[id] = true
		}
	}
	keys := make([]string, 0, len(assigned))
	for k := range assigned {
		keys = append(keys, k)
	}
	args := []any{appID, core.NonNil(keys), a.OS, likeLiteral(detectionPattern(a))}
	scope := p.Scope("m.group_id", &args)
	rows, err = f.d.DB.Query(ctx, `SELECT m.id::text, m.hostname, m.online, coalesce(s.state,'unknown'), coalesce(s.detail,''), s.job_id::text, s.updated_at,
		EXISTS(SELECT 1 FROM inventory_software sw WHERE sw.machine_id=m.id AND sw.name ILIKE '%' || $4 || '%')
		FROM machines m LEFT JOIN app_status s ON s.machine_id=m.id AND s.app_id=$1
		WHERE NOT m.revoked AND m.os=$3 AND (s.app_id IS NOT NULL OR m.id::text = ANY($2::text[])) AND `+scope+` ORDER BY lower(m.hostname)`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []statusRow{}
	for rows.Next() {
		var s statusRow
		var inInventory bool
		if err := rows.Scan(&s.MachineID, &s.Hostname, &s.Online, &s.State, &s.Detail, &s.JobID, &s.UpdatedAt, &inInventory); err != nil {
			return nil, err
		}
		// La règle « software » se vérifie aussi par l'inventaire, plus récent qu'un ancien job.
		if a.Detection.Type == "software" && s.State != "pending" {
			if inInventory {
				s.State = "installed"
			} else if s.State == "installed" || s.State == "unknown" {
				s.State = "not_installed"
			}
		}
		s.Assigned = assigned[s.MachineID]
		out = append(out, s)
	}
	return out, rows.Err()
}

func detectionPattern(a App) string {
	if a.Detection.Type == "software" && a.Detection.Value != "" {
		return a.Detection.Value
	}
	return a.Name
}

func likeLiteral(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (f *feature) appStatus(w http.ResponseWriter, r *http.Request) {
	list, err := f.compliance(r.Context(), rbac.From(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, list)
}

// remediate déploie l'application sur les machines affectées non conformes.
func (f *feature) remediate(w http.ResponseWriter, r *http.Request) {
	appID := chi.URLParam(r, "id")
	p := rbac.From(r.Context())
	list, err := f.compliance(r.Context(), p, appID)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	var ids []string
	for _, s := range list {
		if s.Assigned && s.State != "installed" && s.State != "pending" {
			ids = append(ids, s.MachineID)
		}
	}
	if len(ids) == 0 {
		core.OK(w, map[string]any{"job_id": nil, "machines": 0})
		return
	}
	jobID, err := f.DeployApp(r.Context(), appID, proto.SoftwareInstall, core.Targets{MachineIDs: ids})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"job_id": jobID, "machines": len(ids)})
}

func (f *feature) listAssignments(w http.ResponseWriter, r *http.Request) {
	rows, err := f.d.DB.Query(r.Context(), `SELECT s.id::text, s.app_id::text, a.name || ' ' || a.version, s.targets, s.intent, s.created_by, s.created_at
		FROM app_assignments s JOIN apps a ON a.id=s.app_id ORDER BY s.created_at DESC`)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	defer rows.Close()
	type asg struct {
		ID        string          `json:"id"`
		AppID     string          `json:"app_id"`
		AppName   string          `json:"app_name"`
		Targets   json.RawMessage `json:"targets"`
		Intent    string          `json:"intent"`
		CreatedBy string          `json:"created_by"`
		CreatedAt time.Time       `json:"created_at"`
	}
	out := []asg{}
	for rows.Next() {
		var a asg
		if err := rows.Scan(&a.ID, &a.AppID, &a.AppName, &a.Targets, &a.Intent, &a.CreatedBy, &a.CreatedAt); err != nil {
			core.Fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	core.OK(w, out)
}

func (f *feature) deleteAssignment(w http.ResponseWriter, r *http.Request) {
	if _, err := f.d.DB.Exec(r.Context(), `DELETE FROM app_assignments WHERE id=$1`, chi.URLParam(r, "id")); err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(r.Context(), "app.assignment_delete", chi.URLParam(r, "id"), "", nil)
	core.OK(w, map[string]any{"ok": true})
}
