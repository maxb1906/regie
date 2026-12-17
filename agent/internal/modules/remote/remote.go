// Package remote : client de prise de main RustDesk (serveur auto-hébergé).
//
// setup : installe RustDesk si besoin (paquet du catalogue), le pointe vers
// les serveurs hbbs/hbbr de l'organisation avec leur clé, fixe le mot de passe
// permanent généré par Régie, sans demande d'accord (1.5 : la fenêtre de
// gestion des connexions est masquée, un indicateur Régie s'affiche), puis
// renvoie l'ID RustDesk.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/modules/software"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleRemote, handle)
}

var safeOpt = regexp.MustCompile(`^[A-Za-z0-9.:_+/=\[\]-]*$`)

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	switch action {
	case proto.RemoteStatus:
		st := status(j)
		return modules.Result{Data: st, Output: fmt.Sprintf("installé : %v, ID : %s", st.Installed, st.ID)}, nil
	case proto.RemoteSetup:
		var req proto.RemoteSetupRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return modules.Result{}, err
		}
		return setup(j, req)
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

func status(ctx context.Context) proto.RemoteStatusResult {
	exe := platform.RustDeskPath()
	if exe == "" {
		return proto.RemoteStatusResult{}
	}
	st := proto.RemoteStatusResult{Installed: true, ID: platform.RustDeskID(ctx)}
	vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if r, err := platform.Run(vctx, exe, "--version"); err == nil {
		st.Version = strings.TrimSpace(r.Output)
	}
	return st
}

func setup(j *modules.Job, req proto.RemoteSetupRequest) (modules.Result, error) {
	for _, v := range []string{req.IDServer, req.RelayServer, req.Key} {
		if !safeOpt.MatchString(v) || strings.HasPrefix(v, "-") {
			return modules.Result{}, errors.New("paramètre de serveur RustDesk invalide")
		}
	}
	if req.IDServer == "" {
		return modules.Result{}, errors.New("serveur d'identification RustDesk non configuré dans Régie")
	}
	if platform.RustDeskPath() == "" {
		if req.InstallerURL == "" {
			return modules.Result{Failed: true, Output: "RustDesk n'est pas installé et aucun installeur n'est associé à ce système dans Réglages > Prise de main"}, nil
		}
		j.Progressf("Installation du client RustDesk…")
		sreq := proto.SoftwareRequest{Name: "RustDesk", PackageURL: req.InstallerURL, PackageSHA256: req.InstallerSHA256,
			InstallerType: req.InstallerType, FileName: "rustdesk-setup" + extFor(req.InstallerType, req.InstallerURL)}
		if req.InstallerType == "exe" {
			sreq.InstallArgs = "--silent-install"
		}
		if _, err := software.InstallPackage(j, sreq); err != nil {
			return modules.Result{}, err
		}
		for i := 0; i < 30 && platform.RustDeskPath() == ""; i++ {
			time.Sleep(2 * time.Second)
		}
		if platform.RustDeskPath() == "" {
			return modules.Result{Failed: true, Output: "installeur exécuté mais RustDesk introuvable"}, nil
		}
		time.Sleep(10 * time.Second) // démarrage du service RustDesk
	}
	exe := platform.RustDeskPath()
	opts := [][2]string{
		{"custom-rendezvous-server", req.IDServer},
		{"relay-server", req.RelayServer},
		{"key", req.Key},
		// 1.5 : prise de main sans accord (mot de passe permanent seul), fenêtre de
		// gestion des connexions masquée ; l'indicateur Régie signale la session.
		{"approve-mode", "password"},
		{"verification-method", "use-permanent-password"},
		{"allow-hide-cm", "Y"},
	}
	ctx, cancel := context.WithTimeout(j, 5*time.Minute)
	defer cancel()
	for _, o := range opts {
		if r, err := platform.Run(ctx, exe, "--option", o[0], o[1]); err != nil || r.ExitCode != 0 {
			return modules.Result{}, fmt.Errorf("option %s : %v %s", o[0], err, strings.TrimSpace(r.Output))
		}
		j.Progressf("Option %s appliquée", o[0])
	}
	if req.Password != "" {
		if r, err := platform.Run(ctx, exe, "--password", req.Password); err != nil || r.ExitCode != 0 {
			return modules.Result{}, fmt.Errorf("mot de passe permanent : %v", err)
		}
		j.Progressf("Mot de passe permanent défini")
	}
	var st proto.RemoteStatusResult
	for i := 0; i < 10; i++ {
		if st = status(j); st.ID != "" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if st.ID == "" {
		return modules.Result{Failed: true, Output: "RustDesk configuré mais ID non disponible (service arrêté ?)", Data: st}, nil
	}
	return modules.Result{Output: "RustDesk configuré, ID " + st.ID, Data: st}, nil
}

func extFor(typ, url string) string {
	switch typ {
	case "msi", "exe", "deb", "rpm", "pkg", "dmg", "sh", "zip":
		return "." + typ
	}
	return path.Ext(url)
}
