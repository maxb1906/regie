// Package exec : exécution de scripts (PowerShell, Bash, zsh, sh, cmd) en
// contexte système ou utilisateur connecté. Réutilisé par les modules
// software, config et patch via Run().
package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleExec, handle)
}

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	if action != proto.ActionRun {
		return modules.Result{}, fmt.Errorf("action inconnue : %s", action)
	}
	var req proto.ExecRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return modules.Result{}, err
	}
	res, err := Run(j, j.Env.DataDir(), req, j.Progress)
	return modules.Result{ExitCode: res.ExitCode, Output: res.Output}, err
}

var paramName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Run exécute un script. Les paramètres sont transmis en variables
// d'environnement REGIE_PARAM_<NOM> (jamais interpolés dans le code : pas d'injection).
func Run(ctx context.Context, dataDir string, req proto.ExecRequest, onOutput func(string)) (platform.CmdResult, error) {
	var env []string
	if len(req.SecretParams) > 0 {
		if req.Params == nil {
			req.Params = map[string]string{}
		}
		for k, v := range req.SecretParams {
			req.Params[k] = v
		}
	}
	for k, v := range req.Params {
		if !paramName.MatchString(k) {
			return platform.CmdResult{ExitCode: -1}, fmt.Errorf("nom de paramètre invalide : %q", k)
		}
		env = append(env, "REGIE_PARAM_"+strings.ToUpper(k)+"="+v)
	}
	if req.Context == "user" {
		return runAsUser(ctx, dataDir, req, env)
	}
	return platform.Script(ctx, platform.RunOptions{Env: env, OnOutput: onOutput}, req.Language, req.Script)
}

// runAsUser exécute le script dans la session de l'utilisateur connecté.
func runAsUser(ctx context.Context, dataDir string, req proto.ExecRequest, env []string) (platform.CmdResult, error) {
	user := platform.LoggedUser(ctx)
	if user == "" {
		return platform.CmdResult{ExitCode: -1}, errors.New("aucun utilisateur connecté : exécution en contexte utilisateur impossible")
	}
	switch runtime.GOOS {
	case "windows":
		return platform.UserScriptWindows(ctx, user, platform.UserRun{Language: req.Language, Script: req.Script, Env: env})
	case "darwin":
		uid, err := platform.Run(ctx, "id", "-u", user)
		if err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		f, err := writeTemp(req.Script, ".sh")
		if err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		defer os.Remove(f)
		_ = os.Chmod(f, 0o755)
		args := []string{"asuser", strings.TrimSpace(uid.Output), "sudo", "-u", user, "env"}
		args = append(args, env...)
		args = append(args, interpreter(req.Language), f)
		return platform.Run(ctx, "launchctl", args...)
	default:
		f, err := writeTemp(req.Script, ".sh")
		if err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		defer os.Remove(f)
		_ = os.Chmod(f, 0o755)
		args := []string{"-u", user, "--", "env"}
		args = append(args, env...)
		args = append(args, interpreter(req.Language), f)
		if platform.Has("runuser") {
			return platform.Run(ctx, "runuser", args...)
		}
		return platform.Run(ctx, "sudo", append([]string{"-u", user, "env"}, append(env, interpreter(req.Language), f)...)...)
	}
}

func interpreter(lang string) string {
	switch lang {
	case "bash", "zsh":
		return lang
	default:
		return "sh"
	}
}

func writeTemp(content, ext string) (string, error) {
	f, err := os.CreateTemp("", "regie-user-*"+ext)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return f.Name(), err
}
