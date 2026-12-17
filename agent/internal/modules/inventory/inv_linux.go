//go:build linux

package inventory

import (
	"context"
	"os"
	"strings"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func osRelease() map[string]string {
	out := map[string]string{}
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return out
	}
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok {
			out[k] = strings.Trim(v, `"'`)
		}
	}
	return out
}

func collectOS(ctx context.Context, inv *proto.Inventory) {
	dmi := "/sys/class/dmi/id/"
	inv.Hardware.Manufacturer = readTrim(dmi + "sys_vendor")
	inv.Hardware.Model = readTrim(dmi + "product_name")
	inv.Hardware.Serial = readTrim(dmi + "product_serial") // lisible en root uniquement
	inv.Hardware.BIOS = readTrim(dmi + "bios_version")
	if rel := osRelease(); rel["PRETTY_NAME"] != "" {
		inv.OS.Name = rel["PRETTY_NAME"]
		inv.OS.Version = rel["VERSION_ID"]
	}
	if r, err := platform.Run(ctx, "hostname", "-d"); err == nil {
		inv.Domain = strings.TrimSpace(r.Output)
	}

	inv.Software = InstalledSoftware(ctx)
	collectSecurity(ctx, inv)
}

// InstalledSoftware : paquets dpkg ou rpm, puis snap / flatpak.
func InstalledSoftware(ctx context.Context) []proto.Software {
	inv := &proto.Inventory{Software: []proto.Software{}}
	switch {
	case platform.Has("dpkg-query"):
		r, err := platform.Run(ctx, "dpkg-query", "-W", "-f=${db:Status-Abbrev}\t${Package}\t${Version}\t${Maintainer}\t${source:Package}\t${source:Version}\n")
		if err != nil || r.ExitCode != 0 {
			// dpkg trop ancien pour les champs « source:* » : format de la 1.4.0.
			r, err = platform.Run(ctx, "dpkg-query", "-W", "-f=${db:Status-Abbrev}\t${Package}\t${Version}\t${Maintainer}\n")
		}
		if err == nil {
			for _, l := range strings.Split(r.Output, "\n") {
				f := strings.Split(l, "\t")
				if len(f) >= 3 && strings.HasPrefix(f[0], "ii") {
					pub := ""
					if len(f) > 3 {
						pub = f[3]
					}
					sw := proto.Software{Name: f[1], Version: f[2], Publisher: pub, Source: "dpkg"}
					if len(f) > 5 {
						sw.SourceName, sw.SourceVersion = f[4], f[5]
					}
					inv.Software = append(inv.Software, sw)
				}
			}
		}
	case platform.Has("rpm"):
		if r, err := platform.Run(ctx, "rpm", "-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{VENDOR}\t%{SOURCERPM}\t%{EPOCH}\n"); err == nil {
			for _, l := range strings.Split(r.Output, "\n") {
				f := strings.Split(l, "\t")
				if len(f) >= 2 && f[0] != "" && f[0] != "gpg-pubkey" {
					pub := ""
					if len(f) > 2 && f[2] != "(none)" {
						pub = f[2]
					}
					sw := proto.Software{Name: f[0], Version: f[1], Publisher: pub, Source: "rpm"}
					if len(f) > 4 {
						sw.SourceName, sw.SourceVersion = ParseSourceRPM(f[3], f[4])
					}
					inv.Software = append(inv.Software, sw)
				}
			}
		}
	}
	if platform.Has("snap") {
		if r, err := platform.Run(ctx, "snap", "list"); err == nil {
			for i, l := range strings.Split(r.Output, "\n") {
				f := strings.Fields(l)
				if i > 0 && len(f) >= 2 {
					inv.Software = append(inv.Software, proto.Software{Name: f[0], Version: f[1], Source: "snap"})
				}
			}
		}
	}
	if platform.Has("flatpak") {
		if r, err := platform.Run(ctx, "flatpak", "list", "--app", "--columns=application,version"); err == nil {
			for _, l := range strings.Split(r.Output, "\n") {
				f := strings.Split(l, "\t")
				if len(f) >= 1 && f[0] != "" {
					v := ""
					if len(f) > 1 {
						v = f[1]
					}
					inv.Software = append(inv.Software, proto.Software{Name: f[0], Version: v, Source: "flatpak"})
				}
			}
		}
	}

	return inv.Software
}

func collectSecurity(ctx context.Context, inv *proto.Inventory) {
	inv.Security.FirewallEnabled = linuxFirewall(ctx)
	inv.Security.DiskEncryption = "off"
	if r, err := platform.Run(ctx, "lsblk", "-rno", "TYPE"); err == nil && strings.Contains(r.Output, "crypt") {
		inv.Security.DiskEncryption = "on"
	} else if err != nil {
		inv.Security.DiskEncryption = "unknown"
	}
	auto := platform.FileExists("/etc/apt/apt.conf.d/20auto-upgrades") && strings.Contains(readTrim("/etc/apt/apt.conf.d/20auto-upgrades"), `Unattended-Upgrade "1"`)
	if !auto && platform.Has("systemctl") {
		if r, _ := platform.Run(ctx, "systemctl", "is-enabled", "dnf-automatic.timer"); strings.TrimSpace(r.Output) == "enabled" {
			auto = true
		}
	}
	inv.Security.AutoUpdate = boolPtr(auto)
	inv.Security.PendingReboot = platform.FileExists("/var/run/reboot-required")
	if !inv.Security.PendingReboot && platform.Has("needs-restarting") {
		if r, _ := platform.Run(ctx, "needs-restarting", "-r"); r.ExitCode == 1 {
			inv.Security.PendingReboot = true
		}
	}
	for _, av := range []string{"clamav-daemon", "clamd@scan", "falcon-sensor", "mdatp", "sav-protect", "esets"} {
		if platform.Has("systemctl") {
			if r, _ := platform.Run(ctx, "systemctl", "is-active", av); strings.TrimSpace(r.Output) == "active" {
				inv.Security.Antivirus = append(inv.Security.Antivirus, proto.AVProduct{Name: av, Enabled: true, UpToDate: true})
			}
		}
	}

	// Administrateurs : membres de sudo / wheel / admin.
	if b, err := os.ReadFile("/etc/group"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Split(l, ":")
			if len(f) == 4 && (f[0] == "sudo" || f[0] == "wheel" || f[0] == "admin") && f[3] != "" {
				inv.LocalAdmins = append(inv.LocalAdmins, strings.Split(f[3], ",")...)
			}
		}
	}
	inv.LocalAdmins = append(inv.LocalAdmins, "root")
}

func linuxFirewall(ctx context.Context) *bool {
	if platform.Has("ufw") {
		if r, err := platform.Run(ctx, "ufw", "status"); err == nil {
			return boolPtr(strings.Contains(r.Output, "Status: active"))
		}
	}
	if platform.Has("firewall-cmd") {
		if r, err := platform.Run(ctx, "firewall-cmd", "--state"); err == nil {
			return boolPtr(strings.TrimSpace(r.Output) == "running")
		}
	}
	if platform.Has("nft") {
		if r, err := platform.Run(ctx, "nft", "list", "ruleset"); err == nil {
			return boolPtr(strings.Contains(r.Output, "chain"))
		}
	}
	return nil
}
