// Package inventory : collecte de l'inventaire matériel / logiciel / sécurité.
//
// Tâche de fond : envoi 30 s après la connexion puis toutes les
// InventoryMinutes, uniquement si le contenu a changé (hachage SHA-256).
// Action "collect" : collecte et envoi immédiats (bouton « Actualiser »).
package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	gnet "github.com/shirou/gopsutil/v4/net"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register("inventory", handle)
	modules.RegisterTask("inventory", task)
}

var (
	lastMu   sync.Mutex
	lastHash string
)

func handle(j *modules.Job, action string, _ json.RawMessage) (modules.Result, error) {
	if action != "collect" {
		return modules.Result{}, fmt.Errorf("action inconnue %q", action)
	}
	j.Progressf("Collecte de l'inventaire…")
	inv := Collect(j)
	if err := j.Env.Report(proto.ReportInventory, inv); err != nil {
		return modules.Result{}, err
	}
	setLast(inv.Hash)
	return modules.Result{Output: fmt.Sprintf("Inventaire envoyé : %d logiciels, %d disques, %d interfaces", len(inv.Software), len(inv.Disks), len(inv.Network))}, nil
}

func setLast(h string) {
	lastMu.Lock()
	lastHash = h
	lastMu.Unlock()
}

func task(ctx context.Context, env modules.Env) {
	first := true
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		inv := Collect(ctx)
		lastMu.Lock()
		changed := inv.Hash != lastHash
		lastMu.Unlock()
		if first || changed {
			if env.Report(proto.ReportInventory, inv) == nil {
				setLast(inv.Hash)
				first = false
			}
		}
		every := time.Duration(env.Ack().InventoryMinutes) * time.Minute
		if every < 5*time.Minute {
			every = 60 * time.Minute
		}
		timer.Reset(every)
	}
}

// Collect rassemble l'inventaire complet. Chaque section est best-effort :
// une erreur n'empêche pas l'envoi du reste.
func Collect(ctx context.Context) proto.Inventory {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	inv := proto.Inventory{Disks: []proto.Disk{}, Network: []proto.NetInterface{}, Software: []proto.Software{}}
	inv.Hostname, _ = os.Hostname()
	if hi, err := host.InfoWithContext(ctx); err == nil {
		inv.OS = proto.OSInfo{Family: runtime.GOOS, Name: strings.TrimSpace(hi.Platform), Version: hi.PlatformVersion, Kernel: hi.KernelVersion,
			Arch: runtime.GOARCH, BootTime: int64(hi.BootTime)}
		inv.Hardware.IsVirtual = hi.VirtualizationRole == "guest"
	} else {
		inv.OS = proto.OSInfo{Family: runtime.GOOS, Arch: runtime.GOARCH}
	}
	if ci, err := cpu.InfoWithContext(ctx); err == nil && len(ci) > 0 {
		inv.Hardware.CPUModel = strings.TrimSpace(ci[0].ModelName)
	}
	inv.Hardware.CPUCores, _ = cpu.CountsWithContext(ctx, false)
	inv.Hardware.CPUThreads, _ = cpu.CountsWithContext(ctx, true)
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		inv.Hardware.MemoryBytes = vm.Total
	}
	inv.Disks = Disks(ctx)
	if ifs, err := gnet.InterfacesWithContext(ctx); err == nil {
		for _, i := range ifs {
			if slices.Contains(i.Flags, "loopback") || i.HardwareAddr == "" {
				continue
			}
			n := proto.NetInterface{Name: i.Name, MAC: i.HardwareAddr}
			for _, a := range i.Addrs {
				ip, pfx, _ := strings.Cut(a.Addr, "/")
				if strings.HasPrefix(ip, "fe80:") || strings.HasPrefix(ip, "169.254.") {
					continue
				}
				n.IPs = append(n.IPs, ip)
				p, _ := strconv.Atoi(pfx)
				n.Prefixes = append(n.Prefixes, p)
			}
			if len(n.IPs) > 0 || slices.Contains(i.Flags, "up") {
				inv.Network = append(inv.Network, n)
			}
		}
	}
	collectOS(ctx, &inv) // matériel détaillé, logiciels, sécurité, administrateurs
	if u := platform.LoggedUser(ctx); u != "" {
		inv.LoggedUsers = []string{u}
	}
	inv.RustDeskID = platform.RustDeskID(ctx)
	inv.Gateways = Gateways(ctx)

	slices.SortFunc(inv.Software, func(a, b proto.Software) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	inv.Software = slices.CompactFunc(inv.Software, func(a, b proto.Software) bool { return a.Name == b.Name && a.Version == b.Version })
	slices.Sort(inv.LocalAdmins)
	inv.Hash = Hash(inv)
	return inv
}

// Disks : volumes locaux (hors pseudo-systèmes de fichiers).
func Disks(ctx context.Context) []proto.Disk {
	out := []proto.Disk{}
	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return out
	}
	skip := []string{"tmpfs", "devtmpfs", "squashfs", "overlay", "proc", "sysfs", "autofs", "devfs", "nullfs", "fuse.snapfuse"}
	seen := map[string]bool{}
	for _, p := range parts {
		if slices.Contains(skip, p.Fstype) || seen[p.Mountpoint] {
			continue
		}
		if runtime.GOOS == "darwin" && strings.HasPrefix(p.Mountpoint, "/System/Volumes/") && p.Mountpoint != "/System/Volumes/Data" {
			continue
		}
		if strings.HasPrefix(p.Mountpoint, "/snap/") || strings.HasPrefix(p.Mountpoint, "/boot/efi") {
			continue
		}
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seen[p.Mountpoint] = true
		out = append(out, proto.Disk{Mount: p.Mountpoint, FSType: p.Fstype, TotalBytes: u.Total, FreeBytes: u.Free, UsedPct: round1(u.UsedPercent)})
	}
	return out
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// Hash : empreinte stable de l'inventaire (hors champs volatils).
func Hash(inv proto.Inventory) string {
	inv.Hash = ""
	inv.OS.BootTime = 0
	inv.LoggedUsers = nil
	disks := make([]proto.Disk, len(inv.Disks))
	for i, d := range inv.Disks {
		d.FreeBytes, d.UsedPct = 0, float64(int(d.UsedPct/5)*5) // l'espace libre varie sans cesse
		disks[i] = d
	}
	inv.Disks = disks
	b, _ := json.Marshal(inv)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func boolPtr(b bool) *bool { return &b }
