package ticketconfig

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDiff(t *testing.T) {
	a, b := preset(), preset()
	if l := Diff(&a.Types, &b.Types); len(l) != 0 {
		t.Fatalf("documents identiques : %v", l)
	}
	b.Types.Types[0].Prefix = "PAN"
	b.Types.Types[1].Archived = true
	b.Types.Types = append(b.Types.Types[:2], TicketType{Item: Item{Key: "probleme", Label: "Problème"}})
	got := map[string]string{}
	for _, c := range Diff(&a.Types, &b.Types) {
		got[c.Path] = c.Kind + ":" + c.From + ">" + c.To
	}
	want := map[string]string{"Types › Incident › Préfixe": "changed:INC>PAN", "Types › Demande": "archived:>", "Types › Changement": "removed:>", "Types › Problème": "added:>"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
	w := workflowIR(false)
	w.Layout["new"] = Point{9, 9}
	if l := Diff(workflowIR(false), w); len(l) != 0 {
		t.Errorf("la disposition ne compte pas : %v", l)
	}
	p := preset()
	p.Priorities.Levels[0], p.Priorities.Levels[1] = p.Priorities.Levels[1], p.Priorities.Levels[0]
	if l := Diff(&a.Priorities, &p.Priorities); len(l) != 1 || !strings.HasSuffix(l[0].Path, "Ordre") {
		t.Errorf("ordre : %v", l)
	}
}

func kindNamed(n string) kind {
	return kinds[slices.IndexFunc(kinds, func(k kind) bool { return k.name == n })]
}

func TestArchiveNeedsReplacement(t *testing.T) {
	old := preset()
	used := map[string]Count{"p1": {Total: 3, Open: 2}, "p2": {Total: 1}}
	k := kindNamed("priority")

	gone := preset()
	gone.Priorities.Levels = gone.Priorities.Levels[2:]
	if errs, _ := CheckUsage(old, gone, k, used); len(errs) != 2 {
		t.Errorf("suppression d'éléments utilisés : %v", errs)
	}
	arch := preset()
	arch.Priorities.Levels[0].Archived, arch.Priorities.Levels[1].Archived = true, true
	if errs, _ := CheckUsage(old, arch, k, used); len(errs) != 1 {
		t.Errorf("seul p1 est porté par des tickets ouverts : %v", errs)
	}
	arch.Priorities.Levels[0].ReplacedBy = "p3"
	errs, repl := CheckUsage(old, arch, k, used)
	if len(errs) != 0 || len(repl) != 1 || repl[0] != (replacement{"priority", "p1", "p3"}) {
		t.Errorf("remplacement : %v %v", errs, repl)
	}
	free := preset()
	free.Categories.Categories = nil
	if errs, _ := CheckUsage(old, free, kindNamed("category"), nil); len(errs) != 0 {
		t.Errorf("un élément jamais utilisé se supprime : %v", errs)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	c := preset()
	p, err := Export(c, nil, "1.6.0", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	var back Package
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	items, err := back.Unpack()
	if err != nil || len(items) != len(Preset(DefaultLegacy())) {
		t.Fatalf("%d documents, %v", len(items), err)
	}
	for _, it := range items {
		if l := Diff(c.Get(it.Domain, it.Key), it.Doc); len(l) != 0 {
			t.Errorf("%s/%s : %v", it.Domain, it.Key, l)
		}
	}
	if p, err := Export(c, []string{"queues", "routing"}, "", time.Now()); err != nil || len(p.Docs) != 2 {
		t.Errorf("export partiel : %v", err)
	}
	if _, err := Export(c, []string{"zz"}, "", time.Now()); err == nil {
		t.Error("domaine inconnu exporté")
	}
}

func TestImportRejects(t *testing.T) {
	doc := func(domain, key, body string) Package {
		return Package{Format: PackageFormat, Version: 1, Docs: []PackageDoc{{domain, key, json.RawMessage(body)}}}
	}
	for name, p := range map[string]Package{
		"format inconnu":    {Format: "autre", Version: 1, Docs: doc("queues", "", "{}").Docs},
		"version future":    {Format: PackageFormat, Version: 2, Docs: doc("queues", "", "{}").Docs},
		"vide":              {Format: PackageFormat, Version: 1},
		"domaine inconnu":   doc("users", "", "{}"),
		"champ inconnu":     doc("queues", "", `{"queues":[],"default":"","sql":"DROP TABLE users"}`),
		"workflow sans clé": doc("workflow", "", "{}"),
		"clé malveillante":  doc("workflow", "../x", "{}"),
		"contenu en trop":   doc("queues", "", `{"queues":[]} {}`),
	} {
		if _, err := p.Unpack(); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	twice := doc("queues", "", "{}")
	twice.Docs = append(twice.Docs, twice.Docs[0])
	if _, err := twice.Unpack(); err == nil {
		t.Error("document en double accepté")
	}
}

func TestImportRefs(t *testing.T) {
	q := &QueuesDoc{Queues: []Queue{{Item: Item{Key: "a", Label: "A"}, Lead: "paul", Members: []Member{{"user", "paul"}, {"user", "marie"}, {"ldap_group", "cn=it"}}}}}
	r := &RulesDoc{Rules: []Rule{{Key: "r", Actions: []Action{{Kind: "run_script", Ref: "Nettoyage"}, {Kind: "assign", Value: "paul"}, {Kind: "assign", Value: "actor"}}}}}
	items := []PublishItem{{DomQueues, "", q}, {DomRules, "", r}}
	refs := &Refs{Users: map[string]bool{"marie": true, "jean": true}}
	miss := MissingRefs(items, refs)
	if len(miss) != 2 || miss[0] != (MissingRef{"user", "paul", 3}) || miss[1] != (MissingRef{"script", "Nettoyage", 1}) {
		t.Fatalf("%+v", miss)
	}
	MapRefs(items, map[string]map[string]string{"user": {"paul": "jean"}})
	if q.Queues[0].Lead != "jean" || q.Queues[0].Members[0].Value != "jean" || r.Rules[0].Actions[1].Value != "jean" || r.Rules[0].Actions[2].Value != "actor" {
		t.Error("correspondance non appliquée")
	}
	MapRefs(items, map[string]map[string]string{"user": {"jean": ""}})
	if q.Queues[0].Lead != "" || len(q.Queues[0].Members) != 2 {
		t.Errorf("référence retirée : %+v", q.Queues[0])
	}
}

func TestKeepUsed(t *testing.T) {
	old, next := preset(), preset()
	old.Queues.Queues = append(old.Queues.Queues, Queue{Item: Item{Key: "reseau", Label: "Réseau"}, Policy: "disparue"}, Queue{Item: Item{Key: "vide", Label: "Vide"}})
	old.Lists.Tags = []Tag{{Item: Item{Key: "vip", Label: "VIP"}}}
	used := map[string]map[string]Count{"queue": {"reseau": {Total: 2, Open: 1}}, "tag": {"vip": {Total: 1}}}
	KeepUsed(old, next, DomQueues, used)
	KeepUsed(old, next, DomLists, used)
	q := next.Queue("reseau")
	if q == nil || !q.Archived || q.ReplacedBy != "support" || next.Queue("vide") != nil || len(next.Lists.Tags) != 1 || !next.Lists.Tags[0].Archived {
		t.Errorf("%+v", next.Queues.Queues)
	}
	if l := Validate(next.Compile(), nil); HasErrors(l) {
		t.Errorf("%v", l)
	}
}

func TestSimulate(t *testing.T) {
	c := preset()
	c.Rules.Rules = []Rule{
		{Key: "vip", Label: "VIP", Enabled: true, Trigger: Trigger{Event: "created"}, When: &Cond{Field: "requester", Op: "contains", Value: "direction"},
			Actions: []Action{{Kind: "priority", Value: "up"}, {Kind: "run_script", Ref: "Diagnostic"}}},
		{Key: "boucle", Label: "Boucle", Enabled: true, Trigger: Trigger{Event: "field_changed", Field: "priority"}, Actions: []Action{{Kind: "priority", Value: "down"}, {Kind: "priority", Value: "up"}}}}
	at := at(t, "2026-12-14 09:00")
	res, err := Simulate(c, SimInput{Type: "incident", Title: "Panne", Requester: "direction@x.be", At: &at, Steps: []SimStep{
		{Do: "transition", Key: "take"}, {Do: "transition", Key: "resolve"}}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	f := res.Frames
	if res.Priority != "p3" || res.Policy != "Incidents" || res.Routing.Queue != "support" || len(f) != 3 {
		t.Fatalf("%+v", res)
	}
	if !f[0].Rules[0].Matched || !strings.Contains(f[0].Rules[0].Actions[1], "non exécuté") {
		t.Errorf("règle : %+v", f[0].Rules[0])
	}
	if last := f[0].Rules[len(f[0].Rules)-1]; last.Matched || !strings.Contains(last.Reason, "garde-fou") {
		t.Errorf("la boucle n'est pas coupée : %+v", last)
	}
	if f[1].Status != "in_progress" || clockOf(f[1].Clocks, "prise_en_charge").StoppedAt == nil {
		t.Errorf("prise en charge : %+v", f[1])
	}
	if !strings.Contains(f[2].Error, "Résolution") || f[2].Status != "in_progress" {
		t.Errorf("résolution sans texte : %+v", f[2].Error)
	}

	// Changement : soumission, approbation, démarrage.
	ok := Facts{"impl_plan": "a", "backout_plan": "b", "window": "x"}
	res, err = Simulate(c, SimInput{Type: "change", Title: "Bascule", CI: "CI-1", Facts: ok, Steps: []SimStep{{Do: "transition", Key: "submit"}, {Do: "approve"}, {Do: "transition", Key: "start"}}}, at)
	if err != nil || len(res.Frames) != 4 || res.Frames[1].Approval == nil || res.Frames[3].Status != "in_progress" || res.Policy != "" {
		t.Errorf("changement : %v %+v", err, res)
	}
	// Seuil SLA puis pause.
	res, _ = Simulate(preset(), SimInput{Type: "incident", Title: "x", Priority: "p1", At: &at, Steps: []SimStep{{Do: "wait", Hours: 5}}}, at)
	if l := strings.Join(res.Frames[1].Actions, "|"); !strings.Contains(l, "Résolution » : 100 %") || !strings.Contains(l, "E-mail") {
		t.Errorf("seuils : %s", l)
	}
	if _, err := Simulate(c, SimInput{Type: "zz"}, at); err == nil {
		t.Error("type inconnu accepté")
	}
}
