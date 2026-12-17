package inventory

import "strings"

// ParseSourceRPM extrait nom et version du paquet source d'un RPM, à partir de
// %{SOURCERPM} (ex. « openssl-3.0.7-27.el9.src.rpm ») et %{EPOCH} (« (none) »
// s'il n'y en a pas). Version au format OSV : « [epoch:]version-release ».
func ParseSourceRPM(srpm, epoch string) (name, version string) {
	s := strings.TrimSuffix(strings.TrimSpace(srpm), ".src.rpm")
	s = strings.TrimSuffix(s, ".nosrc.rpm")
	if s == "" || s == "(none)" {
		return "", ""
	}
	rel := strings.LastIndex(s, "-")
	if rel <= 0 {
		return "", ""
	}
	ver := strings.LastIndex(s[:rel], "-")
	if ver <= 0 {
		return "", ""
	}
	name, version = s[:ver], s[ver+1:]
	if e := strings.TrimSpace(epoch); e != "" && e != "(none)" && e != "0" {
		version = e + ":" + version
	}
	return name, version
}
