package platform

import (
	"context"
	"runtime"
	"strings"
)

// LoggedUser retourne l'utilisateur connecté en session interactive (vide si aucun).
func LoggedUser(ctx context.Context) string {
	switch runtime.GOOS {
	case "windows":
		r, err := PowerShell(ctx, `$u=(Get-CimInstance Win32_ComputerSystem).UserName; if ($u) { $u }`)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(r.Output)
	case "darwin":
		r, err := Run(ctx, "stat", "-f", "%Su", "/dev/console")
		if err != nil {
			return ""
		}
		u := strings.TrimSpace(r.Output)
		if u == "root" {
			return ""
		}
		return u
	default:
		// Session graphique ou console active (loginctl), sinon `who`.
		if Has("loginctl") {
			r, err := Run(ctx, "loginctl", "list-sessions", "--no-legend")
			if err == nil {
				for _, l := range strings.Split(r.Output, "\n") {
					f := strings.Fields(l)
					if len(f) >= 3 && f[2] != "gdm" && f[2] != "lightdm" && f[2] != "sddm" {
						return f[2]
					}
				}
			}
		}
		r, err := Run(ctx, "who")
		if err != nil {
			return ""
		}
		if f := strings.Fields(r.Output); len(f) > 0 {
			return f[0]
		}
		return ""
	}
}
