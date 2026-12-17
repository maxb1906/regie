//go:build windows

package patch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// wingetPath : winget.exe n'est pas dans le PATH du compte SYSTEM ; on prend
// la version la plus récente du paquet App Installer.
func wingetPath() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	m, _ := filepath.Glob(filepath.Join(pf, "WindowsApps", "Microsoft.DesktopAppInstaller_*_x64__8wekyb3d8bbwe", "winget.exe"))
	if len(m) == 0 {
		m, _ = filepath.Glob(filepath.Join(pf, "WindowsApps", "Microsoft.DesktopAppInstaller_*__8wekyb3d8bbwe", "winget.exe"))
	}
	if len(m) > 0 {
		sort.Strings(m)
		return m[len(m)-1]
	}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		p := filepath.Join(local, "Microsoft", "WindowsApps", "winget.exe")
		if platform.FileExists(p) {
			return p
		}
	}
	return ""
}

var wingetCommon = []string{"--accept-source-agreements", "--disable-interactivity"}

func scanThirdParty(ctx context.Context) ([]proto.PatchInfo, error) {
	exe := wingetPath()
	if exe == "" {
		return nil, errors.New("winget absent")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	r, err := platform.RunWith(ctx, platform.RunOptions{Dir: filepath.Dir(exe)}, exe, append([]string{"upgrade", "--include-unknown"}, wingetCommon...)...)
	if err != nil {
		return nil, err
	}
	res := parseWingetTable(r.Output)
	// Applications installées pour l'utilisateur connecté seul (1.5).
	if user := platform.LoggedUser(ctx); user != "" {
		if out, _ := userWinget(ctx, user, "upgrade --include-unknown"); out != "" {
			res = append(res, userOnly(res, parseWingetTable(out))...)
		}
	}
	return res, nil
}

// userWinget lance winget dans la session de l'utilisateur (console invisible) et renvoie sa sortie.
func userWinget(ctx context.Context, user, args string) (string, error) {
	script := "[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)\n" +
		"$o = winget " + args + " " + strings.Join(wingetCommon, " ") + " 2>&1 | Out-String -Width 400\n" +
		"$code = $LASTEXITCODE\n" +
		"[IO.File]::WriteAllText($env:REGIE_RESULT, $o, [Text.UTF8Encoding]::new($false))\n" +
		"exit $code\n"
	r, err := platform.UserScriptWindows(ctx, user, platform.UserRun{Script: script, Headless: true})
	if err != nil {
		return "", err
	}
	if r.ExitCode != 0 {
		return r.Output, fmt.Errorf("winget (session utilisateur) a renvoyé le code %d : %s", r.ExitCode, firstLine(lastLines(r.Output, 3)))
	}
	return r.Output, nil
}

func installThirdParty(ctx context.Context, id string, logf func(string, ...any)) error {
	if pkg, ok := strings.CutPrefix(id, "winget-user:"); ok {
		user := platform.LoggedUser(ctx)
		if user == "" {
			return errors.New("aucun utilisateur connecté : mise à jour en attente de sa prochaine session")
		}
		ctx, cancel := context.WithTimeout(ctx, time.Hour)
		defer cancel()
		logf("Mise à jour de %s dans la session de %s (winget)…", pkg, user)
		_, err := userWinget(ctx, user, "upgrade --id "+pkg+" --exact --silent --accept-package-agreements")
		return err
	}
	pkg, ok := strings.CutPrefix(id, "winget:")
	if !ok {
		return errors.New("gestionnaire non disponible sous Windows")
	}
	exe := wingetPath()
	if exe == "" {
		return errors.New("winget absent")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	logf("Mise à jour de %s (winget)…", pkg)
	args := append([]string{"upgrade", "--id", pkg, "--exact", "--silent", "--accept-package-agreements"}, wingetCommon...)
	r, err := platform.RunWith(ctx, platform.RunOptions{Dir: filepath.Dir(exe)}, exe, args...)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return fmt.Errorf("winget a renvoyé le code %d : %s", r.ExitCode, firstLine(lastLines(r.Output, 3)))
	}
	return nil
}

func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, " ")
}

// WingetPath : chemin de winget.exe utilisable par le compte SYSTEM ("" si absent).
func WingetPath() string { return wingetPath() }
