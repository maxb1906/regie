// Package indicator (1.5) : pendant une prise de main RustDesk sur un poste
// Windows (processus « rustdesk.exe --cm », fenêtre de gestion masquée),
// l'agent affiche dans la session de l'utilisateur un logo Régie « Prise de
// main en cours » dans le coin inférieur droit de l'écran : fenêtre toujours
// au-dessus, non cliquable, retirée à la fin de la connexion. macOS et Linux
// ne sont pas couverts.
package indicator

import (
	"strings"

	"github.com/maxb1906/regie/agent/internal/modules"
)

func init() {
	modules.RegisterTask("indicator", task)
}

// IsCMCommandLine : ligne de commande du gestionnaire de connexions RustDesk
// (« --cm », ou « --cm-no-ui » quand sa fenêtre est masquée).
func IsCMCommandLine(cmd string) bool {
	for _, f := range strings.Fields(cmd) {
		f = strings.Trim(f, `"`)
		if f == "--cm" || f == "--cm-no-ui" {
			return true
		}
	}
	return false
}
