package inventory

import (
	"testing"

	"github.com/maxb1906/regie/proto"
)

func TestDiff(t *testing.T) {
	on, off := true, false
	old := &proto.Inventory{
		Hostname: "PC1",
		OS:       proto.OSInfo{Name: "Windows 11", Version: "23H2"},
		Hardware: proto.Hardware{MemoryBytes: 8 << 30},
		Software: []proto.Software{{Name: "7-Zip", Version: "22.01"}, {Name: "VLC", Version: "3.0"}},
		Disks:    []proto.Disk{{Mount: "C:", TotalBytes: 500 << 30}},
		Security: proto.SecurityState{FirewallEnabled: &on},
	}
	cur := &proto.Inventory{
		Hostname: "PC1",
		OS:       proto.OSInfo{Name: "Windows 11", Version: "24H2"},
		Hardware: proto.Hardware{MemoryBytes: 16 << 30},
		Software: []proto.Software{{Name: "7-Zip", Version: "24.08"}, {Name: "Firefox", Version: "133"}},
		Disks:    []proto.Disk{{Mount: "C:", TotalBytes: 500 << 30}, {Mount: "D:", TotalBytes: 1 << 40}},
		Security: proto.SecurityState{FirewallEnabled: &off},
	}
	changes := Diff(old, cur)
	want := map[string]string{
		"os/Version":        "modified",
		"hardware/Mémoire":  "modified",
		"software/7-Zip":    "modified",
		"software/Firefox":  "added",
		"software/VLC":      "removed",
		"disk/D:":           "added",
		"security/Pare-feu": "modified",
	}
	got := map[string]string{}
	for _, c := range changes {
		got[c.Category+"/"+c.Item] = c.Change
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s : attendu %s, obtenu %q", k, v, got[k])
		}
	}
	if len(changes) != len(want) {
		t.Errorf("attendu %d changements, obtenu %d : %+v", len(want), len(changes), changes)
	}
	if Diff(nil, cur) != nil {
		t.Error("premier inventaire : aucun changement attendu")
	}
}
