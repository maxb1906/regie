//go:build !windows

package patch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// brewCmd : Homebrew refuse de tourner en root ; il s'exécute sous le compte
// propriétaire de l'installation.
func brewCmd() (exe, owner string, err error) {
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew", "/home/linuxbrew/.linuxbrew/bin/brew"} {
		fi, e := os.Stat(p)
		if e != nil {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			return "", "", errors.New("propriétaire de Homebrew inconnu")
		}
		u, e := user.LookupId(strconv.FormatUint(uint64(st.Uid), 10))
		if e != nil {
			return "", "", e
		}
		return p, u.Username, nil
	}
	return "", "", errors.New("Homebrew absent")
}

func runBrew(ctx context.Context, o platform.RunOptions, args ...string) (platform.CmdResult, error) {
	exe, owner, err := brewCmd()
	if err != nil {
		return platform.CmdResult{}, err
	}
	o.Env = append(o.Env, "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_INSTALL_CLEANUP=1", "HOMEBREW_NO_ENV_HINTS=1")
	if os.Geteuid() == 0 && owner != "root" {
		return platform.RunWith(ctx, o, "sudo", append([]string{"-u", owner, "-H", "--preserve-env=HOMEBREW_NO_AUTO_UPDATE,HOMEBREW_NO_INSTALL_CLEANUP,HOMEBREW_NO_ENV_HINTS", exe}, args...)...)
	}
	return platform.RunWith(ctx, o, exe, args...)
}

func scanThirdParty(ctx context.Context) ([]proto.PatchInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	r, err := runBrew(ctx, platform.RunOptions{}, "outdated", "--json=v2")
	if err != nil {
		return nil, err
	}
	var out struct {
		Formulae []struct {
			Name      string   `json:"name"`
			Installed []string `json:"installed_versions"`
			Current   string   `json:"current_version"`
			Pinned    bool     `json:"pinned"`
		} `json:"formulae"`
		Casks []struct {
			Name      string   `json:"name"`
			Installed []string `json:"installed_versions"`
			Current   string   `json:"current_version"`
		} `json:"casks"`
	}
	if err := json.Unmarshal([]byte(r.Output[strings.Index(r.Output+"{", "{"):]), &out); err != nil {
		return nil, fmt.Errorf("brew outdated : %w", err)
	}
	res := []proto.PatchInfo{}
	for _, f := range out.Formulae {
		if f.Pinned {
			continue
		}
		res = append(res, proto.PatchInfo{ID: "brew:" + f.Name, Title: fmt.Sprintf("%s %s (%s)", f.Name, f.Current, strings.Join(f.Installed, ", ")),
			Category: "thirdparty", Version: f.Current})
	}
	for _, c := range out.Casks {
		res = append(res, proto.PatchInfo{ID: "brew-cask:" + c.Name, Title: fmt.Sprintf("%s %s (%s)", c.Name, c.Current, strings.Join(c.Installed, ", ")),
			Category: "thirdparty", Version: c.Current})
	}
	return res, nil
}

func installThirdParty(ctx context.Context, id string, logf func(string, ...any)) error {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	o := platform.RunOptions{OnOutput: func(s string) { logf("%s", strings.TrimRight(s, "\n")) }}
	var args []string
	switch {
	case strings.HasPrefix(id, "brew-cask:"):
		args = []string{"upgrade", "--cask", "--", strings.TrimPrefix(id, "brew-cask:")}
	case strings.HasPrefix(id, "brew:"):
		args = []string{"upgrade", "--", strings.TrimPrefix(id, "brew:")}
	default:
		return errors.New("gestionnaire non disponible sur ce système")
	}
	r, err := runBrew(ctx, o, args...)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return fmt.Errorf("brew a renvoyé le code %d", r.ExitCode)
	}
	return nil
}
