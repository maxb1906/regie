package inventory

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
)

// Gateways : passerelles par défaut IPv4, triées (topologie logique, v1.1).
func Gateways(ctx context.Context) []string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out []string
	switch runtime.GOOS {
	case "windows":
		if r, err := platform.Run(ctx, "route.exe", "print", "-4", "0.0.0.0"); err == nil {
			out = parseWindowsRoutes(r.Output)
		}
	case "linux":
		if b, err := os.ReadFile("/proc/net/route"); err == nil {
			out = parseProcRoute(string(b))
		}
	default:
		if r, err := platform.Run(ctx, "route", "-n", "get", "default"); err == nil {
			out = parseRouteGet(r.Output)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func ipv4(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.To4() != nil && !ip.IsUnspecified()
}

// parseWindowsRoutes : lignes « 0.0.0.0  0.0.0.0  <passerelle>  <interface>  <métrique> ».
func parseWindowsRoutes(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		if len(f) >= 5 && f[0] == "0.0.0.0" && f[1] == "0.0.0.0" && ipv4(f[2]) {
			out = append(out, f[2])
		}
	}
	return out
}

// parseProcRoute : destination 00000000, passerelle en hexadécimal petit-boutiste.
func parseProcRoute(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n")[1:] {
		f := strings.Fields(l)
		if len(f) < 3 || f[1] != "00000000" {
			continue
		}
		b, err := hex.DecodeString(f[2])
		if err != nil || len(b) != 4 {
			continue
		}
		ip := make(net.IP, 4)
		binary.BigEndian.PutUint32(ip, binary.LittleEndian.Uint32(b))
		if ipv4(ip.String()) {
			out = append(out, ip.String())
		}
	}
	return out
}

// parseRouteGet : « gateway: 192.168.1.1 » (macOS, BSD).
func parseRouteGet(s string) []string {
	for _, l := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && k == "gateway" && ipv4(strings.TrimSpace(v)) {
			return []string{strings.TrimSpace(v)}
		}
	}
	return nil
}
