// Package upgrade (v1.2) : mise à jour de Régie depuis la console. Le serveur
// interroge les versions publiées sur le dépôt GitHub (privé : jeton en lecture
// seule, chiffré en base), signale une nouvelle version aux administrateurs,
// télécharge et vérifie l'archive signée, puis dépose une demande que le service
// root regie-update applique (voir internal/selfupdate).
package upgrade

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/rbac"
	"github.com/maxb1906/regie/server/internal/selfupdate"
)

func init() {
	deps.Add(deps.Feature{Name: "upgrade", Order: 96, Register: register, Start: start})
}

// helperUnit : présence du service root de mise à jour (installé par install.sh ≥ 1.2).
const helperUnit = "/etc/systemd/system/regie-update.path"

// Settings : réglages enregistrés (le jeton est stocké à part, chiffré).
type Settings struct {
	Repo               string `json:"repo"`
	AutoCheck          bool   `json:"auto_check"`
	IncludePrereleases bool   `json:"include_prereleases"`
}

// Release : version publiée retenue.
type Release struct {
	Version     string    `json:"version"`
	Name        string    `json:"name"`
	Notes       string    `json:"notes"`
	URL         string    `json:"url"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Signed      bool      `json:"signed"`      // SHA256SUMS et .sig présents
	HasArchive  bool      `json:"has_archive"` // archive pour l'architecture du serveur
}

type state struct {
	LastCheck *time.Time       `json:"last_check"`
	Latest    *Release         `json:"latest"`
	Error     string           `json:"error"`
	Assets    map[string]int64 `json:"assets"` // nom → identifiant GitHub (dernière version)
}

type feature struct {
	d  *deps.Deps
	mu sync.Mutex
	// téléchargement en cours (dans ce processus)
	busy     bool
	progress string
}

var f *feature

func register(r chi.Router, d *deps.Deps) {
	f = &feature{d: d}
	r.Group(func(r chi.Router) {
		r.Use(rbac.Require("settings.admin"))
		r.Get("/api/upgrade", f.get)
		r.Put("/api/upgrade/settings", f.putSettings)
		r.Post("/api/upgrade/check", f.checkNow)
		r.Post("/api/upgrade/apply", f.apply)
	})
}

func start(ctx context.Context, d *deps.Deps) {
	if f == nil {
		return
	}
	f.reportFinished(ctx)
	d.Every(ctx, "upgrade.check", 2*time.Minute, 6*time.Hour, func(ctx context.Context) {
		if f.settings(ctx).AutoCheck {
			_ = f.check(ctx)
		}
	})
}

func (f *feature) settings(ctx context.Context) Settings {
	s := Settings{Repo: "maxb1906/regie", AutoCheck: true}
	_, _ = core.GetSetting(ctx, f.d.DB, "upgrade", &s)
	return s
}

func (f *feature) token(ctx context.Context) string {
	var sealed struct {
		Sealed string `json:"sealed"`
	}
	if ok, _ := core.GetSetting(ctx, f.d.DB, "upgrade_token", &sealed); !ok || sealed.Sealed == "" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(sealed.Sealed)
	if err != nil {
		return ""
	}
	plain, err := f.d.Secrets.Open(raw)
	if err != nil {
		return ""
	}
	return string(plain)
}

func (f *feature) loadState(ctx context.Context) state {
	var s state
	_, _ = core.GetSetting(ctx, f.d.DB, "upgrade_state", &s)
	return s
}

func (f *feature) updatesDir() string { return f.d.Cfg.Path("updates") }

// capability : la mise à jour depuis la console est-elle possible ici ?
func (f *feature) capability() (bool, string) {
	if runtime.GOOS != "linux" {
		return false, "Serveur hors Linux (développement) : mise à jour manuelle uniquement"
	}
	if _, err := os.Stat(helperUnit); err != nil {
		return false, "Service regie-update absent : faire une fois la mise à jour à la main (sudo ./install.sh --upgrade depuis l'archive 1.2 ou plus récente), il sera installé"
	}
	return true, ""
}

func (f *feature) apiURL() string {
	if u := strings.TrimRight(f.d.Cfg.UpdateAPIURL, "/"); u != "" {
		return u
	}
	return "https://api.github.com"
}

func (f *feature) request(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "regie/"+f.d.Version)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if t := f.token(ctx); t != "" {
		req.Header.Set("Authorization", "Bearer "+t)
	}
	// Le client standard retire l'en-tête Authorization lors d'une redirection vers
	// un autre domaine (téléchargement des fichiers joints depuis le stockage GitHub).
	c := &http.Client{Timeout: 10 * time.Minute}
	return c.Do(req)
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"assets"`
}

// check interroge le dépôt et retient la version publiée la plus récente.
func (f *feature) check(ctx context.Context) error {
	s := f.settings(ctx)
	st := f.loadState(ctx)
	now := time.Now()
	st.LastCheck = &now
	err := func() error {
		if !strings.Contains(s.Repo, "/") {
			return errors.New("dépôt non renseigné (propriétaire/nom)")
		}
		res, err := f.request(ctx, fmt.Sprintf("%s/repos/%s/releases?per_page=30", f.apiURL(), s.Repo), "application/vnd.github+json")
		if err != nil {
			return fmt.Errorf("dépôt injoignable : %w", err)
		}
		defer res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
		case http.StatusUnauthorized:
			return errors.New("jeton GitHub refusé (expiré ou révoqué)")
		case http.StatusNotFound:
			return errors.New("dépôt introuvable : vérifier le nom, et le jeton s'il est privé")
		default:
			return fmt.Errorf("réponse inattendue de GitHub (%d)", res.StatusCode)
		}
		var list []ghRelease
		if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&list); err != nil {
			return errors.New("réponse de GitHub illisible")
		}
		var best *ghRelease
		for i := range list {
			r := &list[i]
			v := strings.TrimPrefix(r.TagName, "v")
			if r.Draft || !selfupdate.ValidVersion(v) || (r.Prerelease && !s.IncludePrereleases) {
				continue
			}
			if best == nil || selfupdate.CompareVersions(v, strings.TrimPrefix(best.TagName, "v")) > 0 {
				best = r
			}
		}
		st.Latest, st.Assets = nil, nil
		if best == nil {
			return nil
		}
		v := strings.TrimPrefix(best.TagName, "v")
		rel := &Release{Version: v, Name: best.Name, Notes: best.Body, URL: best.HTMLURL, Prerelease: best.Prerelease, PublishedAt: best.PublishedAt}
		st.Assets = map[string]int64{}
		for _, a := range best.Assets {
			st.Assets[a.Name] = a.ID
		}
		_, hasSums := st.Assets[selfupdate.SumsName(v)]
		_, hasSig := st.Assets[selfupdate.SigName(v)]
		_, rel.HasArchive = st.Assets[selfupdate.ArchiveName(v, runtime.GOARCH)]
		rel.Signed = hasSums && hasSig
		st.Latest = rel
		return nil
	}()
	st.Error = ""
	if err != nil {
		st.Error = err.Error()
	}
	if serr := core.SetSetting(ctx, f.d.DB, "upgrade_state", st); serr != nil {
		return serr
	}
	if err == nil && st.Latest != nil && selfupdate.CompareVersions(st.Latest.Version, f.d.Version) > 0 {
		var notified string
		_, _ = core.GetSetting(ctx, f.d.DB, "upgrade_notified", &notified)
		if notified != st.Latest.Version {
			f.d.Log.Info("nouvelle version de Régie disponible", "version", st.Latest.Version, "actuelle", f.d.Version)
			_ = core.SetSetting(ctx, f.d.DB, "upgrade_notified", st.Latest.Version)
		}
	}
	return err
}

func (f *feature) get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s := f.settings(ctx)
	st := f.loadState(ctx)
	can, why := f.capability()
	f.mu.Lock()
	busy, progress := f.busy, f.progress
	f.mu.Unlock()
	pending := false
	if _, err := os.Stat(filepath.Join(f.updatesDir(), selfupdate.RequestFile)); err == nil {
		pending = true
	}
	available := st.Latest != nil && selfupdate.CompareVersions(st.Latest.Version, f.d.Version) > 0
	core.OK(w, map[string]any{
		"current":          f.d.Version,
		"arch":             runtime.GOARCH,
		"latest":           st.Latest,
		"update_available": available,
		"last_check":       st.LastCheck,
		"error":            st.Error,
		"settings":         s,
		"token_set":        f.token(ctx) != "",
		"can_apply":        can,
		"cannot_reason":    why,
		"downloading":      busy,
		"progress":         progress,
		"pending":          pending,
		"status":           selfupdate.ReadStatus(f.updatesDir()),
	})
}

func (f *feature) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Settings
		Token      *string `json:"token"`
		ClearToken bool    `json:"clear_token"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	in.Repo = strings.Trim(strings.TrimSpace(in.Repo), "/")
	if parts := strings.Split(in.Repo, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		core.Fail(w, r, core.ErrBadRequest("Dépôt attendu sous la forme propriétaire/nom"))
		return
	}
	if err := core.SetSetting(ctx, f.d.DB, "upgrade", in.Settings); err != nil {
		core.Fail(w, r, err)
		return
	}
	tokenChange := ""
	switch {
	case in.ClearToken:
		if err := core.SetSetting(ctx, f.d.DB, "upgrade_token", map[string]string{"sealed": ""}); err != nil {
			core.Fail(w, r, err)
			return
		}
		tokenChange = "supprimé"
	case in.Token != nil && strings.TrimSpace(*in.Token) != "":
		sealed, err := f.d.Secrets.Seal([]byte(strings.TrimSpace(*in.Token)))
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if err := core.SetSetting(ctx, f.d.DB, "upgrade_token", map[string]string{"sealed": base64.StdEncoding.EncodeToString(sealed)}); err != nil {
			core.Fail(w, r, err)
			return
		}
		tokenChange = "remplacé"
	}
	_ = f.d.Audit.Record(ctx, "upgrade.settings", in.Repo, "", map[string]any{"auto_check": in.AutoCheck, "prereleases": in.IncludePrereleases, "token": tokenChange})
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) checkNow(w http.ResponseWriter, r *http.Request) {
	if err := f.check(r.Context()); err != nil {
		core.Fail(w, r, core.ErrBadRequest(err.Error()))
		return
	}
	f.get(w, r)
}

// apply télécharge et vérifie la version demandée, puis dépose la demande pour
// le service root. Le téléchargement se poursuit en arrière-plan.
func (f *feature) apply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version string `json:"version"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if can, why := f.capability(); !can {
		core.Fail(w, r, core.ErrConflict(why))
		return
	}
	st := f.loadState(ctx)
	if st.Latest == nil || st.Latest.Version != in.Version {
		core.Fail(w, r, core.ErrConflict("Version inconnue : relancez la vérification"))
		return
	}
	if selfupdate.CompareVersions(in.Version, f.d.Version) <= 0 {
		core.Fail(w, r, core.ErrConflict("Cette version n'est pas plus récente que la version installée"))
		return
	}
	if !st.Latest.Signed || !st.Latest.HasArchive {
		core.Fail(w, r, core.ErrConflict("Cette version n'est pas publiée avec une archive signée pour ce serveur"))
		return
	}
	if s := selfupdate.ReadStatus(f.updatesDir()); s != nil && s.State == "running" {
		core.Fail(w, r, core.ErrConflict("Une mise à jour est déjà en cours"))
		return
	}
	f.mu.Lock()
	if f.busy {
		f.mu.Unlock()
		core.Fail(w, r, core.ErrConflict("Téléchargement déjà en cours"))
		return
	}
	f.busy, f.progress = true, "Téléchargement"
	f.mu.Unlock()
	actor := core.ActorFrom(ctx)
	_ = f.d.Audit.Record(ctx, "upgrade.request", in.Version, "", map[string]any{"from": f.d.Version})
	go f.download(context.WithoutCancel(ctx), in.Version, st.Assets, actor.Username)
	core.OK(w, map[string]any{"ok": true})
}

func (f *feature) download(ctx context.Context, version string, assets map[string]int64, by string) {
	setProgress := func(p string) {
		f.mu.Lock()
		f.progress = p
		f.mu.Unlock()
	}
	err := func() error {
		dir := filepath.Join(f.updatesDir(), version)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		names := []string{selfupdate.SumsName(version), selfupdate.SigName(version), selfupdate.ArchiveName(version, runtime.GOARCH)}
		for _, n := range names {
			setProgress("Téléchargement de " + n)
			if err := f.fetchAsset(ctx, assets[n], filepath.Join(dir, n)); err != nil {
				return fmt.Errorf("%s : %w", n, err)
			}
		}
		setProgress("Vérification de la signature")
		sums, _ := os.ReadFile(filepath.Join(dir, names[0]))
		sig, _ := os.ReadFile(filepath.Join(dir, names[1]))
		if err := selfupdate.VerifyArchive(version, runtime.GOARCH, sums, sig, filepath.Join(dir, names[2])); err != nil {
			return err
		}
		setProgress("Demande transmise au service de mise à jour")
		// Statut initial : la console suit l'avancement jusqu'au redémarrage.
		_ = selfupdate.WriteJSON(filepath.Join(f.updatesDir(), selfupdate.StatusFile),
			selfupdate.Status{State: "queued", Version: version, From: f.d.Version, Step: "En attente", Message: "Demande transmise au service de mise à jour", StartedAt: time.Now()}, 0o644)
		return selfupdate.WriteJSON(filepath.Join(f.updatesDir(), selfupdate.RequestFile),
			selfupdate.Request{Version: version, Arch: runtime.GOARCH, RequestedBy: by, RequestedAt: time.Now()}, 0o640)
	}()
	f.mu.Lock()
	f.busy = false
	f.mu.Unlock()
	if err != nil {
		f.d.Log.Error("mise à jour de Régie : téléchargement refusé", "version", version, "err", err)
		now := time.Now()
		_ = selfupdate.WriteJSON(filepath.Join(f.updatesDir(), selfupdate.StatusFile),
			selfupdate.Status{State: "failed", Version: version, From: f.d.Version, Step: "Téléchargement", Message: err.Error(), StartedAt: now, FinishedAt: &now}, 0o644)
		_ = f.d.Audit.Record(core.WithActor(ctx, core.Actor{Username: by}), "upgrade.failed", version, "", map[string]any{"error": err.Error()})
	}
}

func (f *feature) fetchAsset(ctx context.Context, id int64, path string) error {
	if id == 0 {
		return errors.New("fichier absent de la version publiée")
	}
	s := f.settings(ctx)
	res, err := f.request(ctx, fmt.Sprintf("%s/repos/%s/releases/assets/%d", f.apiURL(), s.Repo, id), "application/octet-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("téléchargement refusé (%d)", res.StatusCode)
	}
	out, err := os.OpenFile(path+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	const max = 200 << 20
	n, err := io.Copy(out, io.LimitReader(res.Body, max+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = errors.New("fichier trop volumineux")
	}
	if err != nil {
		_ = os.Remove(path + ".part")
		return err
	}
	return os.Rename(path+".part", path)
}

// reportFinished : au démarrage, inscrit au journal d'audit le résultat d'une
// mise à jour appliquée par le service root (une seule fois par version).
func (f *feature) reportFinished(ctx context.Context) {
	s := selfupdate.ReadStatus(f.updatesDir())
	if s == nil || (s.State != "done" && s.State != "failed") || s.Step == "Téléchargement" {
		// Échec de téléchargement : déjà inscrit au journal par ce processus.
		return
	}
	key := s.State + ":" + s.Version + ":" + s.StartedAt.Format(time.RFC3339)
	var last string
	_, _ = core.GetSetting(ctx, f.d.DB, "upgrade_reported", &last)
	if last == key {
		return
	}
	actx := core.WithActor(ctx, core.Actor{Username: "regie-update"})
	if s.State == "done" {
		_ = f.d.Audit.Record(actx, "upgrade.done", s.Version, "", map[string]any{"from": s.From})
	} else {
		_ = f.d.Audit.Record(actx, "upgrade.failed", s.Version, "", map[string]any{"from": s.From, "error": s.Message})
	}
	_ = core.SetSetting(ctx, f.d.DB, "upgrade_reported", key)
}
