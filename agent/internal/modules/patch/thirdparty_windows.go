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
	return parseWingetTable(r.Output), nil
}

func installThirdParty(ctx context.Context, id string, logf func(string, ...any)) error {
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
