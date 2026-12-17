//go:build !windows

package patch

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

var aptEnv = []string{"DEBIAN_FRONTEND=noninteractive", "LC_ALL=C"}

func pendingReboot(ctx context.Context) bool {
	if platform.FileExists("/var/run/reboot-required") {
		return true
	}
	if platform.Has("needs-restarting") {
		r, _ := platform.Run(ctx, "needs-restarting", "-r")
		return r.ExitCode == 1
	}
	return false
}

// Scan liste les mises à jour disponibles.
func Scan(ctx context.Context) (proto.PatchScanResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	switch {
	case runtime.GOOS == "darwin":
		return scanMac(ctx)
	case platform.Has("apt-get"):
		return scanApt(ctx)
	case platform.Has("dnf"):
		return scanDnf(ctx, "dnf")
	case platform.Has("yum"):
		return scanDnf(ctx, "yum")
	}
	return proto.PatchScanResult{}, errors.New("aucun gestionnaire de paquets pris en charge (apt, dnf, yum)")
}

func scanApt(ctx context.Context) (proto.PatchScanResult, error) {
	res := proto.PatchScanResult{Source: "apt", Missing: []proto.PatchInfo{}}
	if r, err := platform.RunWith(ctx, platform.RunOptions{Env: aptEnv}, "apt-get", "update", "-qq"); err != nil || r.ExitCode != 0 {
		return res, fmt.Errorf("apt-get update : %v %s", err, strings.TrimSpace(r.Output))
	}
	r, err := platform.RunWith(ctx, platform.RunOptions{Env: aptEnv, MaxBytes: 16 << 20}, "apt-get", "-s", "-o", "Debug::NoLocking=1", "dist-upgrade")
	if err != nil {
		return res, err
	}
	// Lignes « Inst paquet [ancienne] (nouvelle suite [arch]) ».
	for _, l := range strings.Split(r.Output, "\n") {
		if !strings.HasPrefix(l, "Inst ") {
			continue
		}
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		name := f[1]
		rest := l[strings.Index(l, "(")+1:]
		rest = strings.TrimSuffix(strings.TrimSpace(rest), ")")
		rf := strings.Fields(rest)
		ver := ""
		if len(rf) > 0 {
			ver = rf[0]
		}
		cat := "other"
		if strings.Contains(rest, "-security") || strings.Contains(rest, "Debian-Security") {
			cat = "security"
		}
		reboot := strings.HasPrefix(name, "linux-image") || strings.HasPrefix(name, "linux-firmware") || name == "libc6" || strings.HasPrefix(name, "systemd")
		res.Missing = append(res.Missing, proto.PatchInfo{ID: name, Title: name + " " + ver, Category: cat, Version: ver, RebootRequired: reboot})
	}
	res.PendingReboot = pendingReboot(ctx)
	return res, nil
}

func scanDnf(ctx context.Context, tool string) (proto.PatchScanResult, error) {
	res := proto.PatchScanResult{Source: tool, Missing: []proto.PatchInfo{}}
	r, err := platform.RunWith(ctx, platform.RunOptions{MaxBytes: 16 << 20}, tool, "-q", "check-update")
	if err != nil {
		return res, err
	}
	if r.ExitCode != 0 && r.ExitCode != 100 {
		return res, fmt.Errorf("%s check-update : %s", tool, strings.TrimSpace(r.Output))
	}
	security := map[string]string{}
	if s, err := platform.Run(ctx, tool, "-q", "updateinfo", "list", "--security"); err == nil {
		for _, l := range strings.Split(s.Output, "\n") {
			f := strings.Fields(l)
			if len(f) >= 3 {
				// ADVISORY  Important/Sec.  nom-version.arch
				pkg := f[len(f)-1]
				sev, _, _ := strings.Cut(f[1], "/")
				security[pkg] = sev
			}
		}
	}
	for _, l := range strings.Split(r.Output, "\n") {
		f := strings.Fields(l)
		if len(f) != 3 || strings.HasPrefix(l, " ") || strings.HasPrefix(f[0], "Obsoleting") {
			continue
		}
		nameArch, ver := f[0], f[1]
		name := nameArch
		if i := strings.LastIndex(nameArch, "."); i > 0 {
			name = nameArch[:i]
		}
		cat, sev := "other", ""
		for pkg, s := range security {
			if strings.HasPrefix(pkg, name+"-") {
				cat, sev = "security", s
				break
			}
		}
		reboot := name == "kernel" || strings.HasPrefix(name, "kernel-") || name == "glibc" || name == "systemd"
		res.Missing = append(res.Missing, proto.PatchInfo{ID: name, Title: name + " " + ver, Category: cat, Severity: sev, Version: ver, RebootRequired: reboot})
	}
	res.PendingReboot = pendingReboot(ctx)
	return res, nil
}

func scanMac(ctx context.Context) (proto.PatchScanResult, error) {
	res := proto.PatchScanResult{Source: "softwareupdate", Missing: []proto.PatchInfo{}}
	r, err := platform.Run(ctx, "softwareupdate", "-l")
	if err != nil {
		return res, err
	}
	var cur *proto.PatchInfo
	for _, l := range strings.Split(r.Output, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "* Label:") {
			label := strings.TrimSpace(strings.TrimPrefix(t, "* Label:"))
			res.Missing = append(res.Missing, proto.PatchInfo{ID: label, Title: label, Category: "other"})
			cur = &res.Missing[len(res.Missing)-1]
			continue
		}
		if cur != nil && strings.HasPrefix(t, "Title:") {
			for _, kv := range strings.Split(t, ",") {
				k, v, _ := strings.Cut(strings.TrimSpace(kv), ":")
				v = strings.TrimSpace(v)
				switch k {
				case "Title":
					cur.Title = v
				case "Version":
					cur.Version = v
				case "Action":
					cur.RebootRequired = strings.Contains(v, "restart")
				case "Recommended":
					if v == "YES" {
						cur.Category = "security"
					}
				}
			}
			if strings.Contains(cur.Title, "macOS") {
				cur.Category = "feature"
			}
		}
	}
	return res, nil
}

// Install installe les mises à jour demandées.
func Install(ctx context.Context, req proto.PatchInstallRequest, logf func(string, ...any)) (proto.PatchInstallResult, error) {
	for _, id := range req.IDs {
		if !safePkg.MatchString(id) && runtime.GOOS != "darwin" {
			return proto.PatchInstallResult{}, fmt.Errorf("nom de paquet invalide : %q", id)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	o := platform.RunOptions{OnOutput: func(s string) { logf("%s", strings.TrimRight(s, "\n")) }}
	var r platform.CmdResult
	var err error
	switch {
	case runtime.GOOS == "darwin":
		res := proto.PatchInstallResult{}
		for _, id := range req.IDs {
			r, err = platform.RunWith(ctx, o, "softwareupdate", "-i", id, "--agree-to-license")
			if err == nil && r.ExitCode == 0 {
				res.Installed = append(res.Installed, id)
				if strings.Contains(r.Output, "restart") {
					res.RebootRequired = true
				}
			} else {
				res.Failed = append(res.Failed, id)
			}
		}
		return res, nil
	case platform.Has("apt-get"):
		o.Env = aptEnv
		args := append([]string{"install", "-y", "--only-upgrade", "-o", "Dpkg::Options::=--force-confold", "-o", "Dpkg::Options::=--force-confdef", "--"}, req.IDs...)
		r, err = platform.RunWith(ctx, o, "apt-get", args...)
	case platform.Has("dnf"):
		r, err = platform.RunWith(ctx, o, "dnf", append([]string{"upgrade", "-y", "--"}, req.IDs...)...)
	case platform.Has("yum"):
		r, err = platform.RunWith(ctx, o, "yum", append([]string{"update", "-y", "--"}, req.IDs...)...)
	default:
		return proto.PatchInstallResult{}, errors.New("aucun gestionnaire de paquets pris en charge")
	}
	if err != nil {
		return proto.PatchInstallResult{}, err
	}
	res := proto.PatchInstallResult{RebootRequired: pendingReboot(ctx)}
	if r.ExitCode == 0 {
		res.Installed = req.IDs
	} else {
		res.Failed = req.IDs
	}
	return res, nil
}
