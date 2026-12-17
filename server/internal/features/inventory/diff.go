package inventory

import (
	"fmt"
	"sort"
	"strings"

	"github.com/maxb1906/regie/proto"
)

// Change : différence entre deux inventaires.
type Change struct {
	Category string `json:"category"`
	Change   string `json:"change"` // added | removed | modified
	Item     string `json:"item"`
	Old      string `json:"old_value"`
	New      string `json:"new_value"`
}

// Diff compare deux inventaires (old peut être nil : premier inventaire, aucun changement).
func Diff(old, cur *proto.Inventory) []Change {
	if old == nil || cur == nil {
		return nil
	}
	var out []Change
	mod := func(cat, item, a, b string) {
		if a != b {
			out = append(out, Change{Category: cat, Change: "modified", Item: item, Old: a, New: b})
		}
	}
	mod("os", "Système", old.OS.Name, cur.OS.Name)
	mod("os", "Version", old.OS.Version, cur.OS.Version)
	mod("os", "Build", old.OS.Build, cur.OS.Build)
	mod("hardware", "Modèle", old.Hardware.Model, cur.Hardware.Model)
	mod("hardware", "Numéro de série", old.Hardware.Serial, cur.Hardware.Serial)
	mod("hardware", "Processeur", old.Hardware.CPUModel, cur.Hardware.CPUModel)
	mod("hardware", "Mémoire", humanBytes(old.Hardware.MemoryBytes), humanBytes(cur.Hardware.MemoryBytes))
	mod("hardware", "BIOS", old.Hardware.BIOS, cur.Hardware.BIOS)
	mod("os", "Nom d'hôte", old.Hostname, cur.Hostname)

	// Logiciels : par nom ; version différente = modifié.
	oldSW := map[string]string{}
	for _, s := range old.Software {
		oldSW[strings.ToLower(s.Name)] = s.Name + "\x00" + s.Version
	}
	curSW := map[string]string{}
	for _, s := range cur.Software {
		curSW[strings.ToLower(s.Name)] = s.Name + "\x00" + s.Version
	}
	for k, v := range curSW {
		name, ver, _ := strings.Cut(v, "\x00")
		if ov, ok := oldSW[k]; !ok {
			out = append(out, Change{Category: "software", Change: "added", Item: name, New: ver})
		} else if _, over, _ := strings.Cut(ov, "\x00"); over != ver {
			out = append(out, Change{Category: "software", Change: "modified", Item: name, Old: over, New: ver})
		}
	}
	for k, v := range oldSW {
		if _, ok := curSW[k]; !ok {
			name, ver, _ := strings.Cut(v, "\x00")
			out = append(out, Change{Category: "software", Change: "removed", Item: name, Old: ver})
		}
	}

	// Disques : par point de montage, taille totale.
	oldD := map[string]uint64{}
	for _, d := range old.Disks {
		oldD[d.Mount] = d.TotalBytes
	}
	curD := map[string]uint64{}
	for _, d := range cur.Disks {
		curD[d.Mount] = d.TotalBytes
		if ot, ok := oldD[d.Mount]; !ok {
			out = append(out, Change{Category: "disk", Change: "added", Item: d.Mount, New: humanBytes(d.TotalBytes)})
		} else if ot != d.TotalBytes && absDiff(ot, d.TotalBytes) > ot/100 {
			out = append(out, Change{Category: "disk", Change: "modified", Item: d.Mount, Old: humanBytes(ot), New: humanBytes(d.TotalBytes)})
		}
	}
	for m, t := range oldD {
		if _, ok := curD[m]; !ok {
			out = append(out, Change{Category: "disk", Change: "removed", Item: m, Old: humanBytes(t)})
		}
	}

	// Réseau : interfaces par MAC (ou nom), adresses IP.
	key := func(n proto.NetInterface) string {
		if n.MAC != "" {
			return n.MAC
		}
		return n.Name
	}
	oldN := map[string]proto.NetInterface{}
	for _, n := range old.Network {
		oldN[key(n)] = n
	}
	curN := map[string]bool{}
	for _, n := range cur.Network {
		k := key(n)
		curN[k] = true
		if o, ok := oldN[k]; !ok {
			out = append(out, Change{Category: "network", Change: "added", Item: n.Name, New: strings.Join(n.IPs, ", ")})
		} else if a, b := sortedJoin(o.IPs), sortedJoin(n.IPs); a != b {
			out = append(out, Change{Category: "network", Change: "modified", Item: n.Name, Old: a, New: b})
		}
	}
	for k, n := range oldN {
		if !curN[k] {
			out = append(out, Change{Category: "network", Change: "removed", Item: n.Name, Old: strings.Join(n.IPs, ", ")})
		}
	}

	// Sécurité.
	mod("security", "Pare-feu", boolPtr(old.Security.FirewallEnabled), boolPtr(cur.Security.FirewallEnabled))
	mod("security", "Chiffrement du disque", old.Security.DiskEncryption, cur.Security.DiskEncryption)
	mod("security", "Antivirus", avString(old.Security.Antivirus), avString(cur.Security.Antivirus))
	mod("security", "Administrateurs locaux", sortedJoin(old.LocalAdmins), sortedJoin(cur.LocalAdmins))

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Item < out[j].Item
	})
	return out
}

func absDiff(a, b uint64) uint64 {
	if a > b {
		return a - b
	}
	return b - a
}

func sortedJoin(s []string) string {
	c := append([]string{}, s...)
	sort.Strings(c)
	return strings.Join(c, ", ")
}

func boolPtr(b *bool) string {
	if b == nil {
		return "inconnu"
	}
	if *b {
		return "actif"
	}
	return "inactif"
}

func avString(list []proto.AVProduct) string {
	var parts []string
	for _, a := range list {
		st := "inactif"
		if a.Enabled {
			st = "actif"
		}
		parts = append(parts, a.Name+" ("+st+")")
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func humanBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d o", b)
	}
	div, exp := uint64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %co", float64(b)/float64(div), "KMGTPE"[exp])
}
