// genfeatures régénère les listes d'imports des fonctionnalités :
//   - server/internal/features/all/all.go  (une ligne par dossier de server/internal/features, + auth/ldap)
//   - agent/internal/modules/all/all.go    (une ligne par dossier de agent/internal/modules)
//
// Usage (depuis la racine du dépôt) : go run ./tools/genfeatures
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	// Permet aussi l'appel via go:generate depuis server/internal/features/all.
	for i := 0; i < 5; i++ {
		if _, err := os.Stat(filepath.Join(root, "go.work")); err == nil {
			break
		}
		root = filepath.Join(root, "..")
	}
	write(filepath.Join(root, "server/internal/features/all/all.go"), "all",
		"Package all importe toutes les fonctionnalités du serveur pour déclencher leur init().",
		"github.com/maxb1906/regie/server/internal/features/",
		dirs(filepath.Join(root, "server/internal/features"), "all"),
		[]string{"github.com/maxb1906/regie/server/internal/auth/ldap"})
	write(filepath.Join(root, "agent/internal/modules/all/all.go"), "all",
		"Package all importe tous les modules de l'agent (enregistrement par init()).",
		"github.com/maxb1906/regie/agent/internal/modules/",
		dirs(filepath.Join(root, "agent/internal/modules"), "all"), nil)
}

func dirs(path, skip string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && e.Name() != skip && !strings.HasPrefix(e.Name(), ".") {
			if m, _ := filepath.Glob(filepath.Join(path, e.Name(), "*.go")); len(m) > 0 {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out
}

func write(file, pkg, doc, prefix string, names, extra []string) {
	var b strings.Builder
	b.WriteString("// Code généré par tools/genfeatures ; NE PAS MODIFIER.\n\n")
	b.WriteString("// " + doc + "\n")
	b.WriteString("package " + pkg + "\n\nimport (\n")
	// Imports triés comme le ferait gofmt (la CI vérifie gofmt -l).
	all := append([]string{}, extra...)
	for _, n := range names {
		all = append(all, prefix+n)
	}
	sort.Strings(all)
	for _, p := range all {
		fmt.Fprintf(&b, "\t_ %q\n", p)
	}
	b.WriteString(")\n")
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("généré :", file, "(", len(names)+len(extra), "imports )")
}
