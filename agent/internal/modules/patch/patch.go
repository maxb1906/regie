// Package patch : mises à jour du système (Windows Update, apt, dnf,
// softwareupdate). Actions scan / install ; tâche de fond : analyse
// 10 min après la connexion puis toutes les 12 h, rapport au serveur.
package patch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModulePatch, handle)
	modules.RegisterTask("patch.scan", task)
}

var safePkg = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.+_:~@-]{0,200}$`)

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	switch action {
	case proto.PatchScan:
		j.Progressf("Recherche des mises à jour…")
		res, err := scanAll(j)
		if err != nil {
			return modules.Result{}, err
		}
		return modules.Result{Data: res, Output: fmt.Sprintf("%d mise(s) à jour disponible(s) (%s)%s", len(res.Missing), res.Source, rebootNote(res.PendingReboot))}, nil
	case proto.PatchInstall:
		var req proto.PatchInstallRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return modules.Result{}, err
		}
		if len(req.IDs) == 0 {
			return modules.Result{Output: "aucune mise à jour à installer", Data: proto.PatchInstallResult{Installed: []string{}, Failed: []string{}}}, nil
		}
		res, err := installAll(j, req, j.Progressf)
		if err != nil {
			return modules.Result{}, err
		}
		if res.Installed == nil {
			res.Installed = []string{}
		}
		if res.Failed == nil {
			res.Failed = []string{}
		}
		if (req.Reboot == "always" || (req.Reboot == "if_required" && res.RebootRequired)) && len(res.Installed) > 0 {
			j.Progressf("Redémarrage programmé dans 2 minutes.")
			if err := scheduleReboot(j); err == nil {
				res.Rebooting = true
			}
		}
		out := fmt.Sprintf("%d installée(s), %d en échec%s", len(res.Installed), len(res.Failed), rebootNote(res.RebootRequired && !res.Rebooting))
		return modules.Result{Data: res, Output: out, Failed: len(res.Failed) > 0 && len(res.Installed) == 0}, nil
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

func rebootNote(b bool) string {
	if b {
		return ", redémarrage requis"
	}
	return ""
}

func task(ctx context.Context, env modules.Env) {
	timer := time.NewTimer(10 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if res, err := scanAll(ctx); err == nil {
			_ = env.Report(proto.ReportPatches, res)
		}
		timer.Reset(12 * time.Hour)
	}
}

func scheduleReboot(ctx context.Context) error {
	switch runtime.GOOS {
	case "windows":
		_, err := platform.Run(ctx, "shutdown.exe", "/r", "/t", "120", "/c", "Redémarrage planifié par Régie après installation des mises à jour")
		return err
	default:
		r, err := platform.Run(ctx, "shutdown", "-r", "+2", "Redémarrage planifié par Régie (mises à jour)")
		if err == nil && r.ExitCode != 0 {
			return errors.New(r.Output)
		}
		return err
	}
}
