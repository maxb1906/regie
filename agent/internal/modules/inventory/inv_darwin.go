//go:build darwin

package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func collectOS(ctx context.Context, inv *proto.Inventory) {
	inv.Hardware.Manufacturer = "Apple"
	if r, err := platform.Run(ctx, "system_profiler", "SPHardwareDataType", "-json"); err == nil {
		var hw struct {
			Items []struct {
				Model  string `json:"machine_model"`
				Name   string `json:"machine_name"`
				Serial string `json:"serial_number"`
				Boot   string `json:"boot_rom_version"`
			} `json:"SPHardwareDataType"`
		}
		if json.Unmarshal([]byte(r.Output), &hw) == nil && len(hw.Items) > 0 {
			h := hw.Items[0]
			inv.Hardware.Model = strings.TrimSpace(h.Name + " (" + h.Model + ")")
			inv.Hardware.Serial, inv.Hardware.BIOS = h.Serial, h.Boot
		}
	}
	if r, err := platform.Run(ctx, "sw_vers", "-productVersion"); err == nil {
		inv.OS.Name = "macOS " + strings.TrimSpace(r.Output)
		inv.OS.Version = strings.TrimSpace(r.Output)
	}
	if r, err := platform.Run(ctx, "sw_vers", "-buildVersion"); err == nil {
		inv.OS.Build = strings.TrimSpace(r.Output)
	}

	inv.Software = InstalledSoftware(ctx)
	collectSecurity(ctx, inv)
}

// InstalledSoftware : applications (system_profiler) et paquets Homebrew.
func InstalledSoftware(ctx context.Context) []proto.Software {
	inv := &proto.Inventory{Software: []proto.Software{}}
	sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if r, err := platform.Run(sctx, "system_profiler", "SPApplicationsDataType", "-json", "-detailLevel", "mini"); err == nil {
		var apps struct {
			Items []struct {
				Name    string `json:"_name"`
				Version string `json:"version"`
				Path    string `json:"path"`
				Info    string `json:"info"`
			} `json:"SPApplicationsDataType"`
		}
		if json.Unmarshal([]byte(r.Output), &apps) == nil {
			for _, a := range apps.Items {
				if strings.HasPrefix(a.Path, "/System/") || strings.Contains(a.Path, "/Library/Apple/") {
					continue
				}
				inv.Software = append(inv.Software, proto.Software{Name: a.Name, Version: a.Version, Source: "app"})
			}
		}
	}
	if platform.Has("brew") {
		if r, err := platform.Run(ctx, "brew", "list", "--versions"); err == nil {
			for _, l := range strings.Split(r.Output, "\n") {
				if f := strings.Fields(l); len(f) >= 2 {
					inv.Software = append(inv.Software, proto.Software{Name: f[0], Version: f[len(f)-1], Source: "brew"})
				}
			}
		}
	}

	return inv.Software
}

func collectSecurity(ctx context.Context, inv *proto.Inventory) {
	if r, err := platform.Run(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate"); err == nil {
		inv.Security.FirewallEnabled = boolPtr(strings.Contains(r.Output, "enabled"))
	}
	inv.Security.DiskEncryption = "unknown"
	if r, err := platform.Run(ctx, "fdesetup", "status"); err == nil {
		if strings.Contains(r.Output, "is On") {
			inv.Security.DiskEncryption = "on"
		} else if strings.Contains(r.Output, "is Off") {
			inv.Security.DiskEncryption = "off"
		}
	}
	if r, err := platform.Run(ctx, "defaults", "read", "/Library/Preferences/com.apple.SoftwareUpdate", "AutomaticCheckEnabled"); err == nil {
		inv.Security.AutoUpdate = boolPtr(strings.TrimSpace(r.Output) == "1")
	}
	// XProtect est intégré : on le déclare comme antivirus actif.
	inv.Security.Antivirus = []proto.AVProduct{{Name: "XProtect", Enabled: true, UpToDate: true}}
	if r, err := platform.Run(ctx, "dscl", ".", "-read", "/Groups/admin", "GroupMembership"); err == nil {
		if _, list, ok := strings.Cut(r.Output, ":"); ok {
			inv.LocalAdmins = strings.Fields(list)
		}
	}
	if r, err := platform.Run(ctx, "dsconfigad", "-show"); err == nil {
		for _, l := range strings.Split(r.Output, "\n") {
			if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == "Active Directory Domain" {
				inv.Domain = strings.TrimSpace(v)
			}
		}
	}
}
