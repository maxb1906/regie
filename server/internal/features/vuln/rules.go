package vuln

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------- Règles pures (testées) ----------

// Ecosystem : écosystème OSV d'une machine Linux d'après son système
// (nom PRETTY_NAME et VERSION_ID de /etc/os-release). "" : non pris en charge.
func Ecosystem(osName, osVersion string) string {
	n := strings.ToLower(osName)
	v := strings.TrimSpace(osVersion)
	major := v
	if i := strings.IndexByte(v, '.'); i > 0 {
		major = v[:i]
	}
	if v == "" {
		return ""
	}
	switch {
	case strings.Contains(n, "ubuntu"):
		if strings.Contains(n, "lts") {
			return "Ubuntu:" + v + ":LTS"
		}
		return "Ubuntu:" + v
	case strings.Contains(n, "debian"):
		return "Debian:" + major
	case strings.Contains(n, "rocky"):
		return "Rocky Linux:" + major
	case strings.Contains(n, "almalinux"):
		return "AlmaLinux:" + major
	}
	return ""
}

// Record : fiche OSV (champs utiles seulement).
type Record struct {
	ID       string     `json:"id"`
	Modified string     `json:"modified"`
	Summary  string     `json:"summary"`
	Details  string     `json:"details"`
	Aliases  []string   `json:"aliases"`
	Upstream []string   `json:"upstream"`
	Related  []string   `json:"related"`
	Severity []Severity `json:"severity"`
	Affected []struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Severity []Severity `json:"severity"`
		Ranges   []struct {
			Type   string              `json:"type"`
			Events []map[string]string `json:"events"`
		} `json:"ranges"`
	} `json:"affected"`
}

type Severity struct {
	Type  string `json:"type"`
	Score string `json:"score"`
}

var cveRe = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)

// CVEs : identifiants CVE d'une fiche (l'identifiant lui-même, DEBIAN-CVE-…,
// UBUNTU-CVE-…, alias et amont). Sans CVE, l'identifiant OSV seul.
func (r Record) CVEs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		for _, c := range cveRe.FindAllString(s, -1) {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	add(r.ID)
	for _, a := range r.Aliases {
		add(a)
	}
	for _, a := range r.Upstream {
		add(a)
	}
	if len(out) == 0 {
		return []string{r.ID}
	}
	sort.Strings(out)
	return out
}

// sameEcosystem : « Debian:13 » correspond à « Debian:13 » et à « Debian » (sans version).
func sameEcosystem(rec, want string) bool {
	if rec == want {
		return true
	}
	base, _, _ := strings.Cut(want, ":")
	return rec == base
}

// Fixed : version qui corrige la fiche pour ce paquet dans cet écosystème
// ("" si aucune) et sévérité propre au paquet s'il y en a une.
func (r Record) Fixed(ecosystem, name string) (fixed string, sev []Severity) {
	for _, a := range r.Affected {
		if a.Package.Name != name || !sameEcosystem(a.Package.Ecosystem, ecosystem) {
			continue
		}
		if len(a.Severity) > 0 {
			sev = a.Severity
		}
		for _, rg := range a.Ranges {
			for _, ev := range rg.Events {
				if f := ev["fixed"]; f != "" {
					fixed = f
				}
			}
		}
	}
	return fixed, sev
}

// Title : résumé court (summary, sinon première ligne des détails).
func (r Record) Title() string {
	s := strings.TrimSpace(r.Summary)
	if s == "" {
		s, _, _ = strings.Cut(strings.TrimSpace(r.Details), "\n")
	}
	for _, p := range []string{"Issue summary:", "Summary:"} {
		if len(s) >= len(p) && strings.EqualFold(s[:len(p)], p) {
			s = strings.TrimSpace(s[len(p):])
		}
	}
	if len([]rune(s)) > 300 {
		s = string([]rune(s)[:297]) + "…"
	}
	return s
}

// Score : note sur 10 et niveau (critical, high, medium, low, ""). CVSS v3 de
// préférence ; priorité Ubuntu à défaut. Score < 0 : inconnu.
func Score(sevs []Severity) (float64, string) {
	level := ""
	for _, s := range sevs {
		if s.Type == "CVSS_V3" {
			if v, ok := CVSS3(s.Score); ok {
				return v, Level(v)
			}
		}
	}
	for _, s := range sevs {
		switch strings.ToLower(s.Type) {
		case "ubuntu":
			switch p := strings.ToLower(s.Score); p {
			case "critical", "high", "medium", "low":
				level = p
			case "negligible":
				level = "low"
			}
		case "cvss_v4":
			// Le calcul CVSS 4 n'est pas fait ici : niveau tiré d'un score explicite éventuel.
			if v, err := strconv.ParseFloat(s.Score, 64); err == nil {
				return v, Level(v)
			}
		}
	}
	return -1, level
}

// Level : niveau qualitatif CVSS.
func Level(v float64) string {
	switch {
	case v >= 9:
		return "critical"
	case v >= 7:
		return "high"
	case v >= 4:
		return "medium"
	case v > 0:
		return "low"
	}
	return ""
}

// CVSS3 calcule le score de base d'un vecteur CVSS 3.0 ou 3.1.
func CVSS3(vector string) (float64, bool) {
	parts := strings.Split(vector, "/")
	if len(parts) < 9 || !strings.HasPrefix(parts[0], "CVSS:3") {
		return 0, false
	}
	m := map[string]string{}
	for _, p := range parts[1:] {
		k, v, ok := strings.Cut(p, ":")
		if ok {
			m[k] = v
		}
	}
	w := map[string]map[string]float64{
		"AV": {"N": 0.85, "A": 0.62, "L": 0.55, "P": 0.2},
		"AC": {"L": 0.77, "H": 0.44},
		"UI": {"N": 0.85, "R": 0.62},
		"C":  {"H": 0.56, "L": 0.22, "N": 0},
		"I":  {"H": 0.56, "L": 0.22, "N": 0},
		"A":  {"H": 0.56, "L": 0.22, "N": 0},
	}
	get := func(k string) (float64, bool) {
		v, ok := w[k][m[k]]
		return v, ok
	}
	av, ok1 := get("AV")
	ac, ok2 := get("AC")
	ui, ok3 := get("UI")
	c, ok4 := get("C")
	i, ok5 := get("I")
	a, ok6 := get("A")
	scope := m["S"]
	if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6) || (scope != "U" && scope != "C") {
		return 0, false
	}
	var pr float64
	switch m["PR"] {
	case "N":
		pr = 0.85
	case "L":
		pr = 0.62
		if scope == "C" {
			pr = 0.68
		}
	case "H":
		pr = 0.27
		if scope == "C" {
			pr = 0.5
		}
	default:
		return 0, false
	}
	iss := 1 - (1-c)*(1-i)*(1-a)
	var impact float64
	if scope == "U" {
		impact = 6.42 * iss
	} else {
		impact = 7.52*(iss-0.029) - 3.25*math.Pow(iss-0.02, 15)
	}
	if impact <= 0 {
		return 0, true
	}
	expl := 8.22 * av * ac * pr * ui
	if scope == "U" {
		return roundUp(math.Min(impact+expl, 10)), true
	}
	return roundUp(math.Min(1.08*(impact+expl), 10)), true
}

// roundUp : arrondi au dixième supérieur selon CVSS 3.1.
func roundUp(x float64) float64 {
	n := int64(math.Round(x * 100000))
	if n%10000 == 0 {
		return float64(n) / 100000
	}
	return (math.Floor(float64(n)/10000) + 1) / 10
}

// PackageKey : paquet source tel qu'interrogé dans OSV.
type PackageKey struct{ Ecosystem, Name, Version string }

// MachinePackages : paquets source d'une machine d'après son inventaire brut.
// Les agents antérieurs à la 1.4.1 n'envoient pas le paquet source : le nom du
// paquet binaire sert alors (correspondance partielle).
func MachinePackages(inv json.RawMessage) []PackageKey {
	var d struct {
		OS struct {
			Family  string `json:"family"`
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"os"`
		Software []struct {
			Name          string `json:"name"`
			Version       string `json:"version"`
			Source        string `json:"source"`
			SourceName    string `json:"source_name"`
			SourceVersion string `json:"source_version"`
		} `json:"software"`
	}
	if json.Unmarshal(inv, &d) != nil || (d.OS.Family != "" && d.OS.Family != "linux") {
		return nil
	}
	eco := Ecosystem(d.OS.Name, d.OS.Version)
	if eco == "" {
		return nil
	}
	seen := map[PackageKey]bool{}
	var out []PackageKey
	for _, s := range d.Software {
		if s.Source != "dpkg" && s.Source != "rpm" {
			continue
		}
		k := PackageKey{eco, s.Name, s.Version}
		if s.SourceName != "" && s.SourceVersion != "" {
			k.Name, k.Version = s.SourceName, s.SourceVersion
		}
		if k.Name == "" || k.Version == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}
