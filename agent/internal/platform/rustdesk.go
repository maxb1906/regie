package platform

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// RustDeskPath retourne le chemin de l'exécutable RustDesk ("" s'il est absent).
func RustDeskPath() string {
	var cands []string
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if d := os.Getenv(env); d != "" {
				cands = append(cands, filepath.Join(d, "RustDesk", "rustdesk.exe"))
			}
		}
	case "darwin":
		cands = []string{"/Applications/RustDesk.app/Contents/MacOS/RustDesk"}
	default:
		cands = []string{"/usr/bin/rustdesk", "/usr/local/bin/rustdesk", "/opt/rustdesk/rustdesk"}
	}
	for _, c := range cands {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

var rustdeskIDRe = regexp.MustCompile(`\b\d{6,12}\b`)

// RustDeskID retourne l'identifiant RustDesk de la machine ("" si inconnu).
func RustDeskID(ctx context.Context) string {
	exe := RustDeskPath()
	if exe == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	r, err := Run(ctx, exe, "--get-id")
	if err != nil {
		return ""
	}
	ids := rustdeskIDRe.FindAllString(strings.TrimSpace(r.Output), -1)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}
