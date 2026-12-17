package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// UserScriptWindows exécute un script PowerShell (ou cmd) dans la session
// interactive de l'utilisateur connecté, par une tâche planifiée à son nom
// (l'agent tourne en SYSTEM, dans la session 0). Attend la fin et renvoie la
// sortie ; si le script écrit dans $env:REGIE_RESULT (UTF-8), ce fichier est
// renvoyé à la place de la sortie brute.
// UserRun : script à lancer dans la session de l'utilisateur.
type UserRun struct {
	Language string // powershell (défaut) ou cmd
	Script   string
	Env      []string
	// Headless : console invisible (conhost --headless), pour les tâches de fond.
	Headless bool
}

func UserScriptWindows(ctx context.Context, user string, o UserRun) (CmdResult, error) {
	language, script, env := o.Language, o.Script, o.Env
	base := filepath.Join(os.Getenv("ProgramData"), "Regie", "UserRun", fmt.Sprintf("%d", time.Now().UnixNano()))
	if err := os.MkdirAll(base, 0o755); err != nil {
		return CmdResult{ExitCode: -1}, err
	}
	defer os.RemoveAll(base)
	resultPath := filepath.Join(base, "result.txt")
	env = append(env, "REGIE_RESULT="+resultPath)
	var envLines strings.Builder
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		fmt.Fprintf(&envLines, "$env:%s = %s\n", k, PSQuote(v))
	}
	ext := ".ps1"
	if language == "cmd" || language == "batch" {
		ext = ".cmd"
	}
	scriptPath := filepath.Join(base, "script"+ext)
	outPath := filepath.Join(base, "output.txt")
	var wrapper string
	if ext == ".ps1" {
		if err := os.WriteFile(scriptPath, []byte("\xEF\xBB\xBF"+envLines.String()+script), 0o644); err != nil {
			return CmdResult{ExitCode: -1}, err
		}
		wrapper = fmt.Sprintf(`powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -Command "& { & '%s' *> '%s'; exit $LASTEXITCODE }"`, scriptPath, outPath)
	} else {
		var set strings.Builder
		for _, e := range env {
			fmt.Fprintf(&set, "set \"%s\"\r\n", e)
		}
		if err := os.WriteFile(scriptPath, []byte(set.String()+strings.ReplaceAll(script, "\n", "\r\n")), 0o644); err != nil {
			return CmdResult{ExitCode: -1}, err
		}
		wrapper = fmt.Sprintf(`cmd.exe /c ""%s" > "%s" 2>&1"`, scriptPath, outPath)
	}
	exe, prefix := "cmd.exe", "/c "
	if o.Headless {
		exe, prefix = HeadlessHost(), "--headless cmd.exe /c "
	}
	task := "RegieUserRun-" + filepath.Base(base)
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$dir = %s
icacls $dir /grant ("{0}:(OI)(CI)M" -f %s) | Out-Null
$action = New-ScheduledTaskAction -Execute %s -Argument (%s + %s)
$principal = New-ScheduledTaskPrincipal -UserId %s -LogonType Interactive -RunLevel Limited
Register-ScheduledTask -TaskName %s -Action $action -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName %s
Start-Sleep -Seconds 2
while ((Get-ScheduledTask -TaskName %s).State -eq 'Running') { Start-Sleep -Milliseconds 500 }
$code = (Get-ScheduledTaskInfo -TaskName %s).LastTaskResult
Unregister-ScheduledTask -TaskName %s -Confirm:$false
if (Test-Path %s) { Get-Content -Raw -Encoding UTF8 %s }
elseif (Test-Path %s) { Get-Content -Raw -Encoding UTF8 %s }
exit $code
`, PSQuote(base), PSQuote(user), PSQuote(exe), PSQuote(prefix), PSQuote(wrapper), PSQuote(user),
		PSQuote(task), PSQuote(task), PSQuote(task), PSQuote(task), PSQuote(task),
		PSQuote(resultPath), PSQuote(resultPath), PSQuote(outPath), PSQuote(outPath))
	return PowerShell(ctx, ps)
}

// StartUserTaskWindows lance une commande dans la session de l'utilisateur
// connecté sans attendre sa fin (tâche planifiée « name », remplacée si elle existe).
func StartUserTaskWindows(ctx context.Context, user, name, exe, args string) error {
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'Stop'
$action = New-ScheduledTaskAction -Execute %s -Argument %s
$principal = New-ScheduledTaskPrincipal -UserId %s -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName %s -Action $action -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName %s
`, PSQuote(exe), PSQuote(args), PSQuote(user), PSQuote(name), PSQuote(name))
	r, err := PowerShell(ctx, ps)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return fmt.Errorf("tâche %s : %s", name, strings.TrimSpace(r.Output))
	}
	return nil
}

// StopUserTaskWindows arrête et supprime la tâche « name » (sans erreur si elle n'existe pas).
func StopUserTaskWindows(ctx context.Context, name string) {
	_, _ = PowerShell(ctx, fmt.Sprintf(`
$t = Get-ScheduledTask -TaskName %s -ErrorAction SilentlyContinue
if ($t) { Stop-ScheduledTask -TaskName %s -ErrorAction SilentlyContinue; Unregister-ScheduledTask -TaskName %s -Confirm:$false }
`, PSQuote(name), PSQuote(name), PSQuote(name)))
}

// HeadlessHost : conhost.exe (option --headless : aucune fenêtre de console).
func HeadlessHost() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "conhost.exe")
}
