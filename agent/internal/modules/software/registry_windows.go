//go:build windows

package software

import (
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/maxb1906/regie/proto"
)

// detectRegistry : Value = HKLM\chemin (ou HKCU\, HKU\…), Name = valeur facultative.
func detectRegistry(r proto.DetectionRule) (bool, string) {
	root, path, ok := splitRegPath(r.Value)
	if !ok {
		return false, "chemin de registre invalide"
	}
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		defer k.Close()
		if r.Name == "" {
			return true, "clé " + r.Value
		}
		if s, _, err := k.GetStringValue(r.Name); err == nil {
			return VersionMatches(s, r.Version), "valeur " + r.Name + " = " + s
		}
		if _, _, err := k.GetIntegerValue(r.Name); err == nil {
			return true, "valeur " + r.Name
		}
	}
	return false, "registre " + r.Value + " absent"
}

func splitRegPath(p string) (registry.Key, string, bool) {
	head, rest, ok := strings.Cut(strings.ReplaceAll(p, "/", `\`), `\`)
	if !ok {
		return 0, "", false
	}
	switch strings.ToUpper(strings.TrimSuffix(head, ":")) {
	case "HKLM", "HKEY_LOCAL_MACHINE":
		return registry.LOCAL_MACHINE, rest, true
	case "HKCU", "HKEY_CURRENT_USER":
		return registry.CURRENT_USER, rest, true
	case "HKU", "HKEY_USERS":
		return registry.USERS, rest, true
	case "HKCR", "HKEY_CLASSES_ROOT":
		return registry.CLASSES_ROOT, rest, true
	}
	return 0, "", false
}
