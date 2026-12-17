package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// ApplyOptions : paramètres du service de mise à jour (exécuté en root).
type ApplyOptions struct {
	UpdatesDir string // data_dir/updates (écrit par le compte regie)
	Current    string // version du binaire installé (celui qui exécute Apply)
	BinPath    string // binaire installé, ex. /opt/regie/bin/regie-server
	WorkParent string // dossier root où extraire (défaut : dossier parent de bin/, ex. /opt/regie)
	Timeout    time.Duration
}

// Apply traite une demande déposée par le serveur : nouvelle vérification de la
// signature et de l'empreinte dans un dossier privé, extraction, contrôle de la
// version du nouveau binaire, puis install.sh --upgrade (sauvegarde de la base
// incluse). En cas d'échec, l'ancien binaire est remis en place et relancé.
func Apply(ctx context.Context, o ApplyOptions) error {
	reqPath := filepath.Join(o.UpdatesDir, RequestFile)
	b, err := os.ReadFile(reqPath)
	if err != nil {
		return fmt.Errorf("aucune demande de mise à jour : %w", err)
	}
	// Retirer la demande tout de suite : l'unité .path ne doit pas relancer en boucle.
	_ = os.Remove(reqPath)
	var req Request
	if err := json.Unmarshal(b, &req); err != nil {
		return errors.New("demande illisible")
	}
	st := Status{State: "running", Version: req.Version, From: o.Current, StartedAt: time.Now()}
	save := func(step, msg string) {
		st.Step, st.Message = step, msg
		_ = WriteJSON(filepath.Join(o.UpdatesDir, StatusFile), st, 0o644)
	}
	fail := func(err error) error {
		now := time.Now()
		st.State, st.FinishedAt = "failed", &now
		save(st.Step, err.Error())
		return err
	}
	save("Vérification", "Contrôle de la signature de l'éditeur")

	if !ValidVersion(req.Version) {
		return fail(fmt.Errorf("version invalide : %q", req.Version))
	}
	if req.Arch != runtime.GOARCH {
		return fail(fmt.Errorf("architecture %s demandée, %s installée", req.Arch, runtime.GOARCH))
	}
	if CompareVersions(req.Version, o.Current) <= 0 {
		return fail(fmt.Errorf("la version %s n'est pas plus récente que la version installée %s", req.Version, o.Current))
	}
	// Dossier de travail sous /opt/regie (root) : ni /tmp (souvent noexec) ni un dossier
	// modifiable par le compte regie, qui pourrait substituer les fichiers vérifiés.
	parent := o.WorkParent
	if parent == "" {
		parent = filepath.Dir(filepath.Dir(o.BinPath))
	}
	work, err := os.MkdirTemp(parent, ".update-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(work)
	_ = os.Chmod(work, 0o700)
	src := filepath.Join(o.UpdatesDir, req.Version)
	names := []string{ArchiveName(req.Version, req.Arch), SumsName(req.Version), SigName(req.Version)}
	for _, n := range names {
		if err := copyFile(filepath.Join(src, n), filepath.Join(work, n), 200<<20); err != nil {
			return fail(fmt.Errorf("fichier %s : %w", n, err))
		}
	}
	sums, _ := os.ReadFile(filepath.Join(work, names[1]))
	sig, _ := os.ReadFile(filepath.Join(work, names[2]))
	if err := VerifyArchive(req.Version, req.Arch, sums, sig, filepath.Join(work, names[0])); err != nil {
		return fail(err)
	}

	save("Extraction", "Décompression de l'archive")
	root := filepath.Join(work, "x")
	if err := extract(filepath.Join(work, names[0]), root); err != nil {
		return fail(fmt.Errorf("archive : %w", err))
	}
	pkg := filepath.Join(root, strings.TrimSuffix(names[0], ".tar.gz"))
	newBin := filepath.Join(pkg, "bin", "regie-server")
	out, err := exec.CommandContext(ctx, newBin, "version").Output()
	if err != nil || strings.TrimSpace(string(out)) != req.Version {
		return fail(fmt.Errorf("le nouveau binaire n'annonce pas la version %s", req.Version))
	}

	save("Installation", "Sauvegarde de la base puis installation (le service redémarre)")
	prev := o.BinPath + ".prev"
	if err := copyFile(o.BinPath, prev, 0); err != nil {
		return fail(fmt.Errorf("copie de sécurité du binaire : %w", err))
	}
	_ = os.Chmod(prev, 0o755)
	timeout := o.Timeout
	if timeout == 0 {
		timeout = 30 * time.Minute
	}
	ictx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ictx, "bash", filepath.Join(pkg, "install.sh"), "--upgrade")
	cmd.Dir = pkg
	var logBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logBuf, &logBuf
	runErr := cmd.Run()
	logText := logBuf.String()
	_ = os.WriteFile(filepath.Join(src, "install.log"), []byte(logText), 0o644)
	st.Log = tail(logText, 4000)
	if runErr != nil {
		save("Retour arrière", "Échec de l'installation : remise en place de l'ancienne version")
		rbErr := rollback(prev, o.BinPath)
		msg := "installation échouée (" + runErr.Error() + ")"
		if rbErr != nil {
			msg += " ; retour arrière impossible : " + rbErr.Error()
		} else {
			msg += " ; version " + o.Current + " remise en service. La base a pu être migrée : une sauvegarde est dans data_dir/backups"
		}
		return fail(errors.New(msg))
	}
	now := time.Now()
	st.State, st.FinishedAt = "done", &now
	save("Terminé", "Régie "+req.Version+" est en service")
	return nil
}

func rollback(prev, bin string) error {
	if err := copyFile(prev, bin+".new", 0); err != nil {
		return err
	}
	_ = os.Chmod(bin+".new", 0o755)
	if err := os.Rename(bin+".new", bin); err != nil {
		return err
	}
	return exec.Command("systemctl", "restart", "regie").Run()
}

func copyFile(from, to string, max int64) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if fi, err := in.Stat(); err != nil || !fi.Mode().IsRegular() {
		return errors.New("pas un fichier ordinaire")
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var r io.Reader = in
	if max > 0 {
		r = io.LimitReader(in, max+1)
	}
	n, err := io.Copy(out, r)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && max > 0 && n > max {
		err = errors.New("fichier trop volumineux")
	}
	return err
}

// extract décompresse une archive tar.gz en refusant les chemins qui sortent
// du dossier cible, les liens et les fichiers spéciaux.
func extract(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if strings.HasPrefix(h.Name, "/") || strings.ContainsAny(h.Name, "\\:") {
			return fmt.Errorf("chemin refusé : %s", h.Name)
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("chemin refusé : %s", h.Name)
		}
		p := filepath.Join(dest, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			total += h.Size
			if total > 1<<30 {
				return errors.New("archive trop volumineuse")
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			w, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(h.Mode)&0o755)
			if err != nil {
				return err
			}
			_, err = io.CopyN(w, tr, h.Size)
			if cerr := w.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		default:
			return fmt.Errorf("type d'entrée refusé : %s", h.Name)
		}
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
