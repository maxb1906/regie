package apitokens

import (
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/server/internal/core"
)

// Description OpenAPI 3.1 : toutes les routes de l'API relevées dans le
// routeur, et les principales décrites en détail.

type op struct {
	Summary string
	Perm    string
	Body    map[string]any // schéma du corps JSON
	Query   []param
	Example string
}

type param struct {
	Name, Desc string
}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

var (
	str     = map[string]any{"type": "string"}
	integer = map[string]any{"type": "integer"}
	boolean = map[string]any{"type": "boolean"}
	strs    = map[string]any{"type": "array", "items": str}
	targets = obj(map[string]any{
		"machine_ids": strs, "group_ids": strs, "site_ids": strs, "all": boolean,
	})
)

// detailed : routes décrites en détail (méthode + chemin chi).
var detailed = map[string]op{
	"GET /api/machines": {Summary: "Liste des machines du périmètre", Perm: "machines.read",
		Query: []param{{"q", "recherche (nom, IP, utilisateur)"}, {"group_id", "groupe"}, {"online", "true / false"}, {"page", "page (1…)"}, {"per_page", "taille de page (≤ 500)"}}},
	"GET /api/machines/{id}":                    {Summary: "Fiche d'une machine (matériel, OS, état)", Perm: "machines.read"},
	"POST /api/machines/{id}/inventory/refresh": {Summary: "Demander un nouvel inventaire", Perm: "machines.write"},
	"GET /api/jobs":                             {Summary: "Jobs récents", Perm: "jobs.read", Query: []param{{"machine_id", "machine"}, {"status", "pending, running, success, failed…"}}},
	"GET /api/jobs/{id}":                        {Summary: "Détail d'un job et résultat par machine", Perm: "jobs.read"},
	"POST /api/jobs/{id}/cancel":                {Summary: "Annuler un job", Perm: "jobs.run"},
	"GET /api/scripts":                          {Summary: "Bibliothèque de scripts", Perm: "scripts.read"},
	"POST /api/scripts/{id}/run": {Summary: "Lancer un script de la bibliothèque", Perm: "scripts.run",
		Body:    obj(map[string]any{"targets": targets, "params": map[string]any{"type": "object", "additionalProperties": str}, "context": str}, "targets"),
		Example: `{"targets":{"machine_ids":["…"]},"params":{"Service":"Spooler"}}`},
	"GET /api/tickets": {Summary: "Tickets", Perm: "tickets.read",
		Query: []param{{"type", "clé du type (incident, request, change…)"}, {"status", "open, done, all ou clé de statut"}, {"status_category", "new, open, waiting, resolved, closed"}, {"variant", "variante du type"}, {"category", "clé de catégorie"}, {"tag", "étiquette"}, {"q", "recherche"}, {"assignee", "me ou identifiant"}}},
	"GET /api/tickets/{id}": {Summary: "Détail d'un ticket", Perm: "tickets.read"},
	"POST /api/tickets": {Summary: "Créer un ticket", Perm: "tickets.write",
		Body: obj(map[string]any{"type": str, "title": str, "description": str, "impact": integer, "urgency": integer, "category": str,
			"requester_contact_id": str, "queue_id": str, "assignee_id": str, "machine_ids": strs, "ci_ids": strs, "tags": strs, "custom": map[string]any{"type": "object"}}, "type", "title"),
		Example: `{"type":"incident","title":"Imprimante hors service","impact":2,"urgency":2}`},
	"PUT /api/tickets/{id}": {Summary: "Modifier un ticket (statut, priorité, assignation…)", Perm: "tickets.write",
		Body: obj(map[string]any{"status": str, "impact": integer, "urgency": integer, "category": str, "assignee_id": str, "queue_id": str, "resolution": str, "note": str,
			"transition": str, "tags": strs, "closure_code": str, "custom": map[string]any{"type": "object"}})},
	"GET /api/ticket-config": {Summary: "Configuration du ticketing : types, statuts, priorités, files, catégories, champs", Perm: "tickets.read"},
	"POST /api/tickets/{id}/comments": {Summary: "Ajouter un message au fil", Perm: "tickets.write",
		Body: obj(map[string]any{"body": str, "internal": boolean}, "body")},
	"GET /api/cmdb/cis": {Summary: "Éléments de configuration", Perm: "cmdb.read",
		Query: []param{{"class", "classe"}, {"q", "recherche"}, {"status", "statut"}}},
	"GET /api/cmdb/cis/{id}": {Summary: "Détail d'un CI (attributs, relations)", Perm: "cmdb.read"},
	"POST /api/cmdb/cis": {Summary: "Créer un CI", Perm: "cmdb.write",
		Body: obj(map[string]any{"class_id": str, "name": str, "status": str, "attrs": map[string]any{"type": "object"}}, "class_id", "name")},
	"PUT /api/cmdb/cis/{id}":    {Summary: "Modifier un CI", Perm: "cmdb.write"},
	"GET /api/alerts":           {Summary: "Alertes", Perm: "alerts.read", Query: []param{{"state", "open ou resolved"}, {"machine_id", "machine"}}},
	"POST /api/alerts/{id}/ack": {Summary: "Prendre une alerte en compte", Perm: "alerts.write"},
	"GET /api/probes":           {Summary: "Sondes et leur dernier résultat", Perm: "monitoring.read"},
	"GET /api/vulns":            {Summary: "Vulnérabilités (CVE) du parc", Perm: "patch.read"},
}

var chiParam = regexp.MustCompile(`\{([^}:]+)(:[^}]*)?\}`)

func (f *feature) openapi(w http.ResponseWriter, r *http.Request) {
	routes, ok := f.router.(chi.Routes)
	if !ok {
		core.Fail(w, r, core.ErrNotFound("Routeur indisponible"))
		return
	}
	paths := map[string]map[string]any{}
	_ = chi.Walk(routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(route, "/api/") || strings.Contains(route, "*") || isTokenForbidden(route) {
			return nil
		}
		p := chiParam.ReplaceAllString(strings.TrimSuffix(route, "/"), "{$1}")
		if paths[p] == nil {
			paths[p] = map[string]any{}
		}
		paths[p][strings.ToLower(method)] = operation(method, route, p)
		return nil
	})
	keys := make([]string, 0, len(paths))
	for k := range paths {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := map[string]any{}
	for _, k := range keys {
		ordered[k] = paths[k]
	}
	base := strings.TrimRight(f.d.Cfg.PublicURL, "/")
	core.OK(w, map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "API Régie",
			"version": f.d.Version,
			"description": "API de la console Régie. Authentification : en-tête `Authorization: Bearer rg_…` (jeton créé dans " +
				"Administration › API). Les droits d'un jeton sont ses portées, limitées aux droits actuels de son propriétaire, " +
				"et son périmètre de groupes est celui du propriétaire. Les réponses d'erreur ont la forme {\"error\":{\"code\",\"message\"}}.",
		},
		"servers":    []any{map[string]any{"url": base}},
		"security":   []any{map[string]any{"bearer": []string{}}},
		"components": map[string]any{"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer", "description": "Jeton rg_…"}}},
		"paths":      ordered,
	})
}

func isTokenForbidden(route string) bool {
	return strings.HasPrefix(route, "/api/auth/") || strings.HasPrefix(route, "/api/portal/") || route == "/api/tokens" || strings.HasPrefix(route, "/api/tokens/")
}

func operation(method, route, path string) map[string]any {
	seg := strings.Split(strings.TrimPrefix(path, "/api/"), "/")
	tag := seg[0]
	o := map[string]any{"tags": []string{tag}, "responses": map[string]any{
		"200": map[string]any{"description": "Succès (JSON)"},
		"401": map[string]any{"description": "Jeton absent ou invalide"},
		"403": map[string]any{"description": "Droit manquant ou hors périmètre"},
	}}
	var params []any
	for _, m := range chiParam.FindAllStringSubmatch(route, -1) {
		params = append(params, map[string]any{"name": m[1], "in": "path", "required": true, "schema": str})
	}
	if d, ok := detailed[method+" "+route]; ok {
		o["summary"] = d.Summary
		if d.Perm != "" {
			o["description"] = "Droit requis : `" + d.Perm + "`."
			o["x-regie-permission"] = d.Perm
		}
		for _, q := range d.Query {
			params = append(params, map[string]any{"name": q.Name, "in": "query", "description": q.Desc, "schema": str})
		}
		if d.Body != nil {
			content := map[string]any{"schema": d.Body}
			if d.Example != "" {
				content["example"] = d.Example
			}
			o["requestBody"] = map[string]any{"required": true, "content": map[string]any{"application/json": content}}
		}
	} else {
		o["summary"] = strings.ToUpper(method[:1]) + strings.ToLower(method[1:]) + " " + strings.Join(seg, " / ")
		if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
			o["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"type": "object"}}}}
		}
	}
	if len(params) > 0 {
		o["parameters"] = params
	}
	return o
}
