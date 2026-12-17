package patch

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/maxb1906/regie/proto"
)

// Applications tierces (v1.1, L24) : winget sous Windows, Homebrew sous macOS
// (et Linux s'il est présent). Identifiants « winget:<Id> », « brew:<formule> »,
// « brew-cask:<cask> », catégorie « thirdparty ». Le serveur n'en approuve que
// les applications suivies par la politique de mise à jour.

var thirdPrefixes = []string{"winget:", "winget-user:", "brew:", "brew-cask:"}

func isThirdParty(id string) bool {
	for _, p := range thirdPrefixes {
		if strings.HasPrefix(id, p) {
			return true
		}
	}
	return false
}

// scanAll : mises à jour du système puis applications tierces (best effort).
func scanAll(ctx context.Context) (proto.PatchScanResult, error) {
	res, err := Scan(ctx)
	if err != nil {
		return res, err
	}
	if extra, terr := scanThirdParty(ctx); terr == nil {
		res.Missing = append(res.Missing, extra...)
	}
	return res, nil
}

// installAll répartit les identifiants entre le système et les gestionnaires tiers.
func installAll(ctx context.Context, req proto.PatchInstallRequest, logf func(string, ...any)) (proto.PatchInstallResult, error) {
	var sys, third []string
	for _, id := range req.IDs {
		if isThirdParty(id) {
			third = append(third, id)
		} else {
			sys = append(sys, id)
		}
	}
	res := proto.PatchInstallResult{}
	if len(sys) > 0 {
		r, err := Install(ctx, proto.PatchInstallRequest{IDs: sys, Reboot: req.Reboot}, logf)
		if err != nil {
			if len(third) == 0 {
				return r, err
			}
			logf("Mises à jour du système : %v", err)
			r.Failed = append(r.Failed, sys...)
		}
		res = r
	}
	for _, id := range third {
		if !safePkg.MatchString(id) {
			res.Failed = append(res.Failed, id)
			continue
		}
		if err := installThirdParty(ctx, id, logf); err != nil {
			logf("ÉCHEC %s : %v", id, err)
			res.Failed = append(res.Failed, id)
		} else {
			logf("OK  %s", id)
			res.Installed = append(res.Installed, id)
		}
	}
	return res, nil
}

// parseWingetTable lit le tableau de « winget upgrade » (en-têtes localisés) :
// les colonnes se repèrent à la position des intitulés de la ligne d'en-tête.
func parseWingetTable(out string) []proto.PatchInfo {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		// Indicateur de progression réécrit par « \r » : seul le dernier texte compte.
		l = strings.TrimRight(l, "\r")
		if k := strings.LastIndex(l, "\r"); k >= 0 {
			l = l[k+1:]
		}
		lines[i] = l
	}
	res := []proto.PatchInfo{}
	for i := 1; i < len(lines); i++ {
		sep := strings.TrimSpace(lines[i])
		if len(sep) < 10 || strings.Trim(sep, "-─") != "" {
			continue
		}
		header := []rune(lines[i-1])
		// Débuts de colonnes : caractère non blanc précédé d'un blanc.
		var cols []int
		for j, r := range header {
			if r != ' ' && (j == 0 || header[j-1] == ' ') {
				cols = append(cols, j)
			}
		}
		if len(cols) < 4 {
			return res
		}
		field := func(row []rune, k int) string {
			if cols[k] >= len(row) {
				return ""
			}
			end := len(row)
			if k+1 < len(cols) && cols[k+1] < end {
				end = cols[k+1]
			}
			return strings.TrimSpace(string(row[cols[k]:end]))
		}
		for _, l := range lines[i+1:] {
			if strings.TrimSpace(l) == "" || !utf8.ValidString(l) {
				break
			}
			row := []rune(l)
			if len(row) < cols[3] {
				break // ligne de synthèse (« 3 mises à niveau disponibles. »)
			}
			name, id, cur, avail := field(row, 0), field(row, 1), field(row, 2), field(row, 3)
			if id == "" || avail == "" || strings.ContainsAny(id, " ") {
				continue
			}
			res = append(res, proto.PatchInfo{ID: "winget:" + id, Title: strings.TrimSpace(name + " " + avail + " (" + cur + ")"),
				Category: "thirdparty", Version: avail})
		}
		break
	}
	return res
}

// userOnly (1.5) : mises à jour vues par winget dans la session de
// l'utilisateur et absentes du contexte système, c.-à-d. les applications
// installées pour cet utilisateur seul. Identifiants « winget-user:<Id> ».
func userOnly(system, user []proto.PatchInfo) []proto.PatchInfo {
	seen := map[string]bool{}
	for _, p := range system {
		seen[p.ID] = true
	}
	out := []proto.PatchInfo{}
	for _, p := range user {
		id, ok := strings.CutPrefix(p.ID, "winget:")
		if !ok || seen[p.ID] {
			continue
		}
		p.ID = "winget-user:" + id
		p.Title += " — profil utilisateur"
		out = append(out, p)
	}
	return out
}
