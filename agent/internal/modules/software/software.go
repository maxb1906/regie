// Package software : déploiement d'applications du catalogue.
//
// install : détection préalable (rien à faire si déjà installé), téléchargement
// depuis la passerelle (mTLS, reprise, contrôle SHA-256), installation silencieuse
// selon le type (msi, exe, ps1, pkg, dmg, deb, rpm, sh, zip), puis re-détection.
// uninstall : commande fournie ou méthode native du type. detect : détection seule.
package software

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/modules/inventory"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleSoftware, handle)
}

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	var req proto.SoftwareRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return modules.Result{}, err
	}
	switch action {
	case proto.SoftwareDetect:
		ok, how := Detect(j, req.Detection)
		j.Progressf("Détection (%s) : %v", how, ok)
		return modules.Result{Data: proto.SoftwareResult{Installed: ok}, Output: how}, nil
	case proto.SoftwareInstall:
		return install(j, req)
	case proto.SoftwareUninstall:
		return uninstall(j, req)
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

func successCodes(req proto.SoftwareRequest) []int {
	if len(req.SuccessCodes) > 0 {
		return req.SuccessCodes
	}
	return []int{0, 3010, 1641}
}

func install(j *modules.Job, req proto.SoftwareRequest) (modules.Result, error) {
	if req.Detection.Type != "" {
		if ok, how := Detect(j, req.Detection); ok {
			j.Progressf("%s est déjà installé (%s) : rien à faire.", req.Name, how)
			return modules.Result{Data: proto.SoftwareResult{Installed: true}, Output: "déjà installé"}, nil
		}
	}
	path, err := download(j, req)
	if err != nil {
		return modules.Result{}, err
	}
	j.Progressf("Installation de %s %s (%s)…", req.Name, req.Version, req.InstallerType)
	res, err := runInstaller(j, req, path)
	if err != nil {
		return modules.Result{ExitCode: res.ExitCode, Output: res.Output}, err
	}
	j.Progress(res.Output)
	reboot := res.ExitCode == 3010 || res.ExitCode == 1641
	if !slices.Contains(successCodes(req), res.ExitCode) {
		return modules.Result{ExitCode: res.ExitCode, Output: fmt.Sprintf("échec de l'installeur (code %d)", res.ExitCode), Failed: true,
			Data: proto.SoftwareResult{Installed: false}}, nil
	}
	installed := true
	if req.Detection.Type != "" {
		time.Sleep(3 * time.Second)
		var how string
		installed, how = Detect(j, req.Detection)
		j.Progressf("Détection après installation (%s) : %v", how, installed)
	}
	if !installed {
		return modules.Result{ExitCode: res.ExitCode, Failed: true, Output: "installeur terminé mais application non détectée",
			Data: proto.SoftwareResult{Installed: false, RebootRequired: reboot}}, nil
	}
	_ = os.Remove(path) // le cache ne garde que les paquets en cours
	return modules.Result{ExitCode: 0, Output: "installé", Data: proto.SoftwareResult{Installed: true, RebootRequired: reboot}}, nil
}

func uninstall(j *modules.Job, req proto.SoftwareRequest) (modules.Result, error) {
	ctx, cancel := context.WithTimeout(j, 2*time.Hour)
	defer cancel()
	o := platform.RunOptions{OnOutput: j.Progress}
	var res platform.CmdResult
	var err error
	switch {
	case strings.TrimSpace(req.UninstallCmd) != "":
		if runtime.GOOS == "windows" {
			res, err = platform.RunCmdLine(ctx, o, os.Getenv("ComSpec"), "/c "+req.UninstallCmd)
		} else {
			res, err = platform.RunWith(ctx, o, "/bin/sh", "-c", req.UninstallCmd)
		}
	case req.InstallerType == "msi":
		path, derr := download(j, req)
		if derr != nil {
			return modules.Result{}, derr
		}
		res, err = platform.RunCmdLine(ctx, o, "msiexec.exe", `/x "`+path+`" /qn /norestart`)
	case (req.InstallerType == "deb" || req.InstallerType == "rpm") && req.Detection.Type == "software" && req.Detection.Value != "":
		pkg := req.Detection.Value
		if req.InstallerType == "deb" {
			res, err = platform.RunWith(ctx, platform.RunOptions{OnOutput: j.Progress, Env: []string{"DEBIAN_FRONTEND=noninteractive"}}, "apt-get", "remove", "-y", pkg)
		} else if platform.Has("dnf") {
			res, err = platform.RunWith(ctx, o, "dnf", "remove", "-y", pkg)
		} else {
			res, err = platform.RunWith(ctx, o, "rpm", "-e", pkg)
		}
	default:
		return modules.Result{Failed: true, Output: "aucune commande de désinstallation définie pour cette application"}, nil
	}
	if err != nil {
		return modules.Result{ExitCode: res.ExitCode, Output: res.Output}, err
	}
	if !slices.Contains(successCodes(req), res.ExitCode) {
		return modules.Result{ExitCode: res.ExitCode, Failed: true, Output: fmt.Sprintf("échec de la désinstallation (code %d)", res.ExitCode)}, nil
	}
	installed := false
	if req.Detection.Type != "" {
		installed, _ = Detect(j, req.Detection)
	}
	if installed {
		return modules.Result{Failed: true, Output: "toujours détecté après désinstallation", Data: proto.SoftwareResult{Installed: true}}, nil
	}
	return modules.Result{Output: "désinstallé", Data: proto.SoftwareResult{Installed: false, RebootRequired: res.ExitCode == 3010}}, nil
}

// ---------- Téléchargement ----------

func safeName(s string) string {
	s = filepath.Base(strings.ReplaceAll(s, `\`, "/"))
	if s == "." || s == "/" || s == "" {
		return "package.bin"
	}
	return s
}

func download(j *modules.Job, req proto.SoftwareRequest) (string, error) {
	if req.PackageURL == "" || req.PackageSHA256 == "" {
		return "", errors.New("aucun paquet associé à cette application")
	}
	if !strings.HasPrefix(req.PackageURL, "/agent/") {
		return "", errors.New("URL de paquet refusée (doit être servie par la passerelle)")
	}
	dir := filepath.Join(j.Env.DataDir(), "cache", strings.ToLower(req.PackageSHA256)[:16])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, safeName(req.FileName))
	if sum, err := fileSHA256(dst); err == nil && strings.EqualFold(sum, req.PackageSHA256) {
		j.Progressf("Paquet déjà présent en cache.")
		return dst, nil
	}
	part := dst + ".part"
	var offset int64
	if fi, err := os.Stat(part); err == nil {
		offset = fi.Size()
	}
	for attempt := 1; ; attempt++ {
		err := fetch(j, req.PackageURL, part, &offset)
		if err == nil {
			break
		}
		if attempt >= 4 || j.Err() != nil {
			return "", fmt.Errorf("téléchargement : %w", err)
		}
		j.Progressf("Téléchargement interrompu (%v), nouvelle tentative…", err)
		time.Sleep(time.Duration(attempt*5) * time.Second)
	}
	sum, err := fileSHA256(part)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(sum, req.PackageSHA256) {
		_ = os.Remove(part)
		return "", fmt.Errorf("empreinte SHA-256 invalide (attendu %s, obtenu %s)", req.PackageSHA256, sum)
	}
	if err := os.Rename(part, dst); err != nil {
		return "", err
	}
	j.Progressf("Paquet téléchargé et vérifié (SHA-256).")
	return dst, nil
}

func fetch(j *modules.Job, url, part string, offset *int64) error {
	hreq, err := http.NewRequestWithContext(j, http.MethodGet, j.Env.GatewayURL()+url, nil)
	if err != nil {
		return err
	}
	if *offset > 0 {
		hreq.Header.Set("Range", "bytes="+strconv.FormatInt(*offset, 10)+"-")
	}
	resp, err := j.Env.HTTP().Do(hreq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		flags |= os.O_TRUNC
		*offset = 0
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(part, flags, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	total := resp.ContentLength + *offset
	buf := make([]byte, 256<<10)
	lastPct := -1
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			*offset += int64(n)
			if total > 0 {
				if pct := int(*offset * 100 / total); pct/10 != lastPct/10 {
					lastPct = pct
					j.Progressf("Téléchargement : %d %%", pct)
				}
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---------- Installation ----------

func runInstaller(j *modules.Job, req proto.SoftwareRequest, path string) (platform.CmdResult, error) {
	ctx, cancel := context.WithTimeout(j, 2*time.Hour)
	defer cancel()
	o := platform.RunOptions{OnOutput: j.Progress, Dir: filepath.Dir(path)}
	args := strings.TrimSpace(req.InstallArgs)
	switch strings.ToLower(req.InstallerType) {
	case "msi":
		return platform.RunCmdLine(ctx, o, "msiexec.exe", `/i "`+path+`" /qn /norestart `+args)
	case "exe":
		return platform.RunCmdLine(ctx, o, path, args)
	case "ps1":
		return platform.PowerShellWith(ctx, o, "& "+platform.PSQuote(path)+" "+args+"\nexit $LASTEXITCODE")
	case "cmd", "bat":
		return platform.RunCmdLine(ctx, o, os.Getenv("ComSpec"), `/c ""`+path+`" `+args+`"`)
	case "pkg":
		return platform.RunWith(ctx, o, "installer", "-pkg", path, "-target", "/")
	case "dmg":
		return installDMG(ctx, o, path)
	case "deb":
		o.Env = []string{"DEBIAN_FRONTEND=noninteractive"}
		if platform.Has("apt-get") {
			return platform.RunWith(ctx, o, "apt-get", "install", "-y", "--allow-downgrades", path)
		}
		return platform.RunWith(ctx, o, "dpkg", "-i", path)
	case "rpm":
		if platform.Has("dnf") {
			return platform.RunWith(ctx, o, "dnf", "install", "-y", path)
		}
		if platform.Has("yum") {
			return platform.RunWith(ctx, o, "yum", "install", "-y", path)
		}
		return platform.RunWith(ctx, o, "rpm", "-Uvh", path)
	case "sh":
		_ = os.Chmod(path, 0o700)
		return platform.RunCmdLine(ctx, o, "/bin/sh", platform.ShQuote(path)+" "+args)
	case "zip":
		dir := strings.TrimSuffix(path, filepath.Ext(path)) + "_x"
		_ = os.RemoveAll(dir)
		if err := unzip(path, dir); err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		defer os.RemoveAll(dir)
		if args == "" {
			return platform.CmdResult{ExitCode: -1}, errors.New("archive zip : indiquez la commande d'installation dans les arguments (ex. install.cmd)")
		}
		o.Dir = dir
		if runtime.GOOS == "windows" {
			return platform.RunCmdLine(ctx, o, os.Getenv("ComSpec"), "/c "+args)
		}
		return platform.RunWith(ctx, o, "/bin/sh", "-c", args)
	}
	return platform.CmdResult{ExitCode: -1}, fmt.Errorf("type d'installeur non pris en charge : %s", req.InstallerType)
}

func installDMG(ctx context.Context, o platform.RunOptions, path string) (platform.CmdResult, error) {
	mnt, err := os.MkdirTemp("", "regie-dmg-")
	if err != nil {
		return platform.CmdResult{ExitCode: -1}, err
	}
	defer os.RemoveAll(mnt)
	if r, err := platform.Run(ctx, "hdiutil", "attach", "-nobrowse", "-noautoopen", "-mountpoint", mnt, path); err != nil || r.ExitCode != 0 {
		return r, fmt.Errorf("montage de l'image impossible : %s", r.Output)
	}
	defer platform.Run(context.WithoutCancel(ctx), "hdiutil", "detach", mnt, "-force") //nolint:errcheck
	des, _ := os.ReadDir(mnt)
	for _, d := range des {
		if strings.HasSuffix(d.Name(), ".pkg") {
			return platform.RunWith(ctx, o, "installer", "-pkg", filepath.Join(mnt, d.Name()), "-target", "/")
		}
	}
	for _, d := range des {
		if strings.HasSuffix(d.Name(), ".app") {
			dst := filepath.Join("/Applications", d.Name())
			_ = os.RemoveAll(dst)
			return platform.RunWith(ctx, o, "cp", "-R", filepath.Join(mnt, d.Name()), "/Applications/")
		}
	}
	return platform.CmdResult{ExitCode: -1}, errors.New("aucun .pkg ni .app dans l'image disque")
}

func unzip(src, dst string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	root, _ := filepath.Abs(dst)
	for _, f := range zr.File {
		p := filepath.Join(root, f.Name)
		if !strings.HasPrefix(p, root+string(os.PathSeparator)) && p != root {
			return fmt.Errorf("chemin interdit dans l'archive : %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode()|0o600)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		rc.Close()
		out.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// ---------- Détection ----------

// Detect évalue une règle de détection ; how décrit le résultat.
func Detect(ctx context.Context, r proto.DetectionRule) (bool, string) {
	switch r.Type {
	case "", "none":
		return false, "aucune règle"
	case "file":
		p := os.ExpandEnv(r.Value)
		if runtime.GOOS == "windows" {
			p = expandWinEnv(p)
		}
		_, err := os.Stat(p)
		return err == nil, "fichier " + p
	case "registry":
		return detectRegistry(r)
	case "command":
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var res platform.CmdResult
		var err error
		if runtime.GOOS == "windows" {
			res, err = platform.RunCmdLine(cctx, platform.RunOptions{}, os.Getenv("ComSpec"), "/c "+r.Value)
		} else {
			res, err = platform.RunWith(cctx, platform.RunOptions{}, "/bin/sh", "-c", r.Value)
		}
		return err == nil && res.ExitCode == 0, fmt.Sprintf("commande (code %d)", res.ExitCode)
	case "software":
		pat := strings.ToLower(r.Value)
		for _, s := range inventory.InstalledSoftware(ctx) {
			if strings.Contains(strings.ToLower(s.Name), pat) && VersionMatches(s.Version, r.Version) {
				return true, "logiciel " + s.Name + " " + s.Version
			}
		}
		return false, "logiciel « " + r.Value + " » absent"
	}
	return false, "règle inconnue " + r.Type
}

// expandWinEnv développe les variables %VAR%.
func expandWinEnv(s string) string {
	for {
		i := strings.Index(s, "%")
		if i < 0 {
			return s
		}
		k := strings.Index(s[i+1:], "%")
		if k < 0 {
			return s
		}
		name := s[i+1 : i+1+k]
		s = s[:i] + os.Getenv(name) + s[i+2+k:]
	}
}

// VersionMatches : want vide = toute version ; ">=x.y" = minimum ; sinon préfixe exact.
func VersionMatches(have, want string) bool {
	want = strings.TrimSpace(want)
	switch {
	case want == "":
		return true
	case strings.HasPrefix(want, ">="):
		return CompareVersions(have, strings.TrimSpace(want[2:])) >= 0
	default:
		return have == want || strings.HasPrefix(have, want+".")
	}
}

// CompareVersions compare deux versions numériques pointées (1.10 > 1.9).
func CompareVersions(a, b string) int {
	split := func(s string) []int {
		var out []int
		for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '-' || r == '_' || r == '+' || r == ' ' }) {
			n := 0
			for _, c := range p {
				if c < '0' || c > '9' {
					break
				}
				n = n*10 + int(c-'0')
			}
			out = append(out, n)
		}
		return out
	}
	x, y := split(a), split(b)
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			if p < q {
				return -1
			}
			return 1
		}
	}
	return 0
}

// InstallPackage télécharge (avec vérification SHA-256) puis exécute un
// installeur ; utilisé par d'autres modules (ex. client RustDesk).
func InstallPackage(j *modules.Job, req proto.SoftwareRequest) (platform.CmdResult, error) {
	path, err := download(j, req)
	if err != nil {
		return platform.CmdResult{ExitCode: -1}, err
	}
	res, err := runInstaller(j, req, path)
	if err == nil && !slices.Contains(successCodes(req), res.ExitCode) {
		err = fmt.Errorf("échec de l'installeur (code %d)", res.ExitCode)
	}
	return res, err
}
