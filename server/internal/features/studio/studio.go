// Package studio (1.7) : studio de topologie. Il dessine le matériel de la CMDB
// (baies, plan de travail, façades, ports, câbles), enregistre les placements et
// les câbles d'alimentation, et simule une panne sans rien couper.
//
// La CMDB reste la source de la position en baie : le studio l'écrit, il ne la
// duplique pas.
package studio

import (
	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/deps"
)

func init() {
	deps.Add(deps.Feature{Name: "studio", Order: 61, Register: register})
}

// routes : chaque fichier du paquet y ajoute ses routes dans init().
//
//	func init() {
//		routes = append(routes, func(r chi.Router, d *deps.Deps) {
//			r.With(rbac.Require("cmdb.read")).Get("/api/topology/studio", ...)
//		})
//	}
//
// Le routeur reçu est partagé : poser les droits avec r.With ou r.Group, jamais
// avec r.Use directement.
var routes []func(r chi.Router, d *deps.Deps)

// register est appelé au démarrage du serveur, donc après tous les init() du
// paquet : l'ordre des fichiers n'a pas d'importance.
func register(r chi.Router, d *deps.Deps) {
	for _, add := range routes {
		add(r, d)
	}
}
