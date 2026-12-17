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
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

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
		return runAsUserWindows(ctx, user, req, env)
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

// runAsUserWindows passe par une tâche planifiée interactive au nom de l'utilisateur.
func runAsUserWindows(ctx context.Context, user string, req proto.ExecRequest, env []string) (platform.CmdResult, error) {
	base := filepath.Join(os.Getenv("ProgramData"), "Regie", "UserRun", fmt.Sprintf("%d", time.Now().UnixNano()))
	if err := os.MkdirAll(base, 0o755); err != nil {
		return platform.CmdResult{ExitCode: -1}, err
	}
	defer os.RemoveAll(base)
	var envLines strings.Builder
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		fmt.Fprintf(&envLines, "$env:%s = %s\n", k, platform.PSQuote(v))
	}
	script := req.Script
	ext := ".ps1"
	if req.Language == "cmd" || req.Language == "batch" {
		ext = ".cmd"
	}
	scriptPath := filepath.Join(base, "script"+ext)
	outPath := filepath.Join(base, "output.txt")
	var wrapper string
	if ext == ".ps1" {
		if err := os.WriteFile(scriptPath, []byte("\xEF\xBB\xBF"+envLines.String()+script), 0o644); err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		wrapper = fmt.Sprintf(`powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -Command "& { & '%s' *> '%s'; exit $LASTEXITCODE }"`, scriptPath, outPath)
	} else {
		if err := os.WriteFile(scriptPath, []byte(strings.ReplaceAll(script, "\n", "\r\n")), 0o644); err != nil {
			return platform.CmdResult{ExitCode: -1}, err
		}
		wrapper = fmt.Sprintf(`cmd.exe /c ""%s" > "%s" 2>&1"`, scriptPath, outPath)
	}
	task := "RegieUserRun-" + filepath.Base(base)
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$dir = %s
icacls $dir /grant ("{0}:(OI)(CI)M" -f %s) | Out-Null
$action = New-ScheduledTaskAction -Execute 'cmd.exe' -Argument ('/c ' + %s)
$principal = New-ScheduledTaskPrincipal -UserId %s -LogonType Interactive -RunLevel Limited
Register-ScheduledTask -TaskName %s -Action $action -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName %s
Start-Sleep -Seconds 2
while ((Get-ScheduledTask -TaskName %s).State -eq 'Running') { Start-Sleep -Milliseconds 500 }
$code = (Get-ScheduledTaskInfo -TaskName %s).LastTaskResult
Unregister-ScheduledTask -TaskName %s -Confirm:$false
if (Test-Path %s) { Get-Content -Raw -Encoding UTF8 %s }
exit $code
`, platform.PSQuote(base), platform.PSQuote(user), platform.PSQuote(wrapper), platform.PSQuote(user),
		platform.PSQuote(task), platform.PSQuote(task), platform.PSQuote(task), platform.PSQuote(task), platform.PSQuote(task),
		platform.PSQuote(outPath), platform.PSQuote(outPath))
	return platform.PowerShell(ctx, ps)
}
