package ticketconfig

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func preset() *Config { return FromDocs(Preset(DefaultLegacy())) }

func TestPresetValid(t *testing.T) {
	for _, i := range Validate(preset(), nil) {
		t.Errorf("%s %s/%s %s : %s", i.Level, i.Domain, i.Key, i.Item, i.Message)
	}
	for _, d := range Preset(DefaultLegacy()) {
		raw, _ := json.Marshal(d.Doc)
		if _, err := DecodeDoc(d.Domain, raw); err != nil {
			t.Errorf("%s : %v", d.Domain, err)
		}
	}
}

func TestCond(t *testing.T) {
	f := Facts{"type": "incident", "priority": "p1", "title": "Panne ERP", "tags": []string{"vip", "urgent"}, "open_tasks": 0, "cf.montant": 120.5, "cf.date": "2026-12-20", "in_freeze": false}
	cases := []struct {
		c    Cond
		want bool
	}{
		{Cond{}, true},
		{Cond{Field: "type", Op: "eq", Value: "incident"}, true},
		{Cond{Field: "type", Op: "in", Value: []any{"request", "incident"}}, true},
		{Cond{Field: "type", Op: "nin", Value: []any{"request"}}, true},
		{Cond{Field: "tags", Op: "eq", Value: "vip"}, true},
		{Cond{Field: "tags", Op: "ne", Value: "vip"}, false},
		{Cond{Field: "title", Op: "contains", Value: "erp"}, true},
		{Cond{Field: "title", Op: "contains", Value: []any{"mail", "panne"}}, true},
		{Cond{Field: "open_tasks", Op: "unset"}, true},
		{Cond{Field: "cf.montant", Op: "gt", Value: 100.0}, true},
		{Cond{Field: "cf.montant", Op: "lte", Value: "120.5"}, true},
		{Cond{Field: "cf.absent", Op: "lt", Value: 3.0}, false},
		{Cond{Field: "cf.date", Op: "gte", Value: "2026-12-19"}, true},
		{Cond{Field: "in_freeze", Op: "eq", Value: false}, true},
		{Cond{All: []Cond{{Field: "type", Op: "eq", Value: "incident"}, {Field: "priority", Op: "eq", Value: "p2"}}}, false},
		{Cond{Any: []Cond{{Field: "type", Op: "eq", Value: "request"}, {Field: "priority", Op: "eq", Value: "p1"}}}, true},
		{Cond{Not: &Cond{Field: "priority", Op: "eq", Value: "p1"}}, false},
		{Cond{Field: "type", Op: "inconnu", Value: "incident"}, false},
	}
	for i, tc := range cases {
		if got := tc.c.Match(f); got != tc.want {
			t.Errorf("cas %d : %v, attendu %v (%+v)", i, got, tc.want, tc.c)
		}
	}
}

func TestCondCheck(t *testing.T) {
	c := preset()
	deep := Cond{Field: "type", Op: "eq", Value: "incident"}
	for i := 0; i < 8; i++ {
		deep = Cond{All: []Cond{deep}}
	}
	for name, bad := range map[string]Cond{"champ": {Field: "zz", Op: "eq"}, "opération": {Field: "type", Op: "like"}, "profondeur": deep} {
		if bad.Check(c, 1) == nil {
			t.Errorf("%s : condition invalide acceptée", name)
		}
	}
}

// TestPresetTransitions : passages permis en 1.5 (allowedStatus), par statut demandé.
func TestPresetTransitions(t *testing.T) {
	c := preset()
	admin := Who{Admin: true, Write: true}
	full := Facts{"resolution": "fait", "review": "ok", "review_result": "success", "impl_plan": "a", "backout_plan": "b", "window": "x", "ci": []string{"CI-1"}}
	ir := []string{"new", "in_progress", "waiting_requester", "waiting_third", "resolved", "closed", "rejected"}
	for _, wf := range []string{"incident", "demande"} {
		for _, a := range ir {
			for _, b := range ir {
				if a == b {
					continue
				}
				if _, err := c.Workflows[wf].PathTo(a, b, full, admin); err != nil {
					t.Errorf("%s : %s → %s refusé : %v", wf, a, b, err)
				}
			}
			if _, err := c.Workflows[wf].PathTo(a, "pending_approval", full, admin); err == nil {
				t.Errorf("%s : %s → pending_approval permis", wf, a)
			}
		}
	}
	for _, b := range ir {
		_, err := c.Workflows["demande"].PathTo("pending_approval", b, full, admin)
		if (err == nil) != (b == "rejected") {
			t.Errorf("demande : pending_approval → %s : %v", b, err)
		}
	}
	want := map[string][]string{ // départ → arrivées permises
		"draft":       {"assessment", "cancelled"},
		"assessment":  {"draft", "cancelled"},
		"approved":    {"in_progress", "rejected", "cancelled", "draft"},
		"in_progress": {"review", "cancelled", "draft"},
		"review":      {"in_progress", "closed", "cancelled", "draft"},
		"rejected":    {"assessment", "closed", "cancelled", "draft"},
		"closed":      {"cancelled", "draft"},
		"cancelled":   {"draft"},
	}
	for _, wf := range []string{"changement_normal", "changement_urgent"} {
		w := c.Workflows[wf]
		for from, list := range want {
			for _, s := range w.Statuses {
				if s.Key == from {
					continue
				}
				_, err := w.PathTo(from, s.Key, full, admin)
				if (err == nil) != slices.Contains(list, s.Key) {
					t.Errorf("%s : %s → %s : %v", wf, from, s.Key, err)
				}
			}
		}
	}
	// Gel : bloque la soumission normale sans dérogation, jamais l'urgence.
	fz := Facts{"in_freeze": true}
	if _, err := c.Workflows["changement_normal"].PathTo("draft", "assessment", fz, admin); err == nil {
		t.Error("soumission acceptée pendant un gel")
	}
	fz["freeze_override"] = true
	if _, err := c.Workflows["changement_normal"].PathTo("draft", "assessment", fz, admin); err != nil {
		t.Errorf("dérogation refusée : %v", err)
	}
	if _, err := c.Workflows["changement_urgent"].PathTo("draft", "assessment", Facts{"in_freeze": true}, admin); err != nil {
		t.Errorf("urgence refusée pendant un gel : %v", err)
	}
}

func TestPresetButtons(t *testing.T) {
	c := preset()
	who := Who{Write: true}
	buttons := func(wf, status string, who Who) string {
		var l []string
		for _, ch := range c.Choices(c.Workflows[wf], status, Facts{}, who) {
			if !ch.Menu {
				l = append(l, ch.Label)
			}
		}
		return strings.Join(l, "|")
	}
	for _, tc := range [][3]string{
		{"incident", "new", "Prendre en charge|Résoudre"},
		{"incident", "in_progress", "Résoudre|Attendre le demandeur|Attendre un tiers"},
		{"incident", "waiting_third", "Reprendre|Résoudre"},
		{"incident", "resolved", "Clore|Rouvrir"},
		{"incident", "closed", "Rouvrir"},
		{"demande", "pending_approval", ""},
		{"changement_normal", "draft", "Soumettre au CAB|Annuler"},
		{"changement_normal", "approved", "Démarrer la mise en œuvre|Annuler"},
		{"changement_normal", "in_progress", "Passer en revue"},
		{"changement_normal", "review", "Clore|Reprendre"},
		{"changement_standard", "in_progress", "Clore|Passer en revue"},
	} {
		if got := buttons(tc[0], tc[1], who); got != tc[2] {
			t.Errorf("%s/%s : %q, attendu %q", tc[0], tc[1], got, tc[2])
		}
	}
	if got := buttons("incident", "resolved", Who{Requester: true}); got != "Confirmer la résolution" {
		t.Errorf("demandeur : %q", got)
	}
	if got := buttons("incident", "new", Who{}); got != "" {
		t.Errorf("lecture seule : %q", got)
	}
}

func TestTransitionRoles(t *testing.T) {
	tr := Transition{Roles: &TransitionRoles{Roles: []string{"chef"}, Assignee: true, Approvers: true}}
	for i, tc := range []struct {
		who  Who
		want bool
	}{{Who{Write: true}, false}, {Who{Role: "chef"}, true}, {Who{Assignee: true}, true}, {Who{Approver: true}, true}, {Who{Admin: true}, true}, {Who{Requester: true}, false}, {Who{QueueMember: true}, false}} {
		if got := tr.Permits(tc.who); got != tc.want {
			t.Errorf("cas %d : %v", i, got)
		}
	}
}

func TestValidateWorkflow(t *testing.T) {
	mut := map[string]func(*Workflow){
		"deux statuts initiaux": func(w *Workflow) { w.Statuses[1].Initial = true },
		"aucun statut initial":  func(w *Workflow) { w.Statuses[0].Initial = false },
		"aucun statut final":    func(w *Workflow) { w.Statuses[5].Final, w.Statuses[6].Final = false, false },
		"statut orphelin": func(w *Workflow) {
			w.Statuses = append(w.Statuses, Status{Key: "perdu", Label: "Perdu", Category: CatOpen})
		},
		"catégorie absente":       func(w *Workflow) { w.Statuses[1].Category = "" },
		"arrivée inconnue":        func(w *Workflow) { w.Transitions[0].To = "zz" },
		"champ requis inconnu":    func(w *Workflow) { w.Transitions[0].Required = []string{"cf.zz"} },
		"action inconnue":         func(w *Workflow) { w.Transitions[0].Actions = []Action{{Kind: "rm_rf"}} },
		"auto sans événement":     func(w *Workflow) { w.Transitions[0].AutoOnly = true },
		"approbation sans étape":  func(w *Workflow) { w.Transitions[0].Approval = &Approval{} },
		"rôle inconnu":            func(w *Workflow) { w.Transitions[0].Roles = &TransitionRoles{Roles: []string{"zz"}} },
		"condition champ inconnu": func(w *Workflow) { w.Transitions[0].Conditions = &Cond{Field: "zz", Op: "set"} },
	}
	for name, fn := range mut {
		c := preset()
		w := workflowIR(false)
		fn(w)
		c.Workflows["incident"] = w
		if !HasErrors(Validate(c, &Refs{Roles: map[string]bool{"admin": true}})) {
			t.Errorf("%s : accepté", name)
		}
	}
	// Statut sans issue.
	c := preset()
	c.Workflows["incident"] = &Workflow{Label: "x", Statuses: []Status{{Key: "a", Label: "A", Category: CatNew, Initial: true}, {Key: "b", Label: "B", Category: CatOpen}, {Key: "c", Label: "C", Category: CatClosed, Final: true}},
		Transitions: []Transition{{Key: "t1", Label: "1", From: []string{"a"}, To: "b"}, {Key: "t2", Label: "2", From: []string{"a"}, To: "c"}}}
	if !HasErrors(Validate(c, nil)) {
		t.Error("statut sans issue accepté")
	}
}

func TestOutcome(t *testing.T) {
	for i, tc := range []struct {
		s                ApprovalStep
		yes, no, pending int
		want             string
	}{
		{ApprovalStep{Rule: "one", Veto: true}, 1, 0, 2, "approved"},
		{ApprovalStep{Rule: "one", Veto: true}, 0, 1, 2, "rejected"},
		{ApprovalStep{Rule: "one"}, 0, 1, 2, ""},
		{ApprovalStep{Rule: "all"}, 2, 0, 1, ""},
		{ApprovalStep{Rule: "all"}, 3, 0, 0, "approved"},
		{ApprovalStep{Rule: "all"}, 2, 1, 0, "rejected"},
		{ApprovalStep{Rule: "quorum", Quorum: 2}, 1, 0, 2, ""},
		{ApprovalStep{Rule: "quorum", Quorum: 2}, 2, 0, 1, "approved"},
		{ApprovalStep{Rule: "quorum", Quorum: 2}, 1, 2, 0, "rejected"},
		{ApprovalStep{Rule: "quorum", Quorum: 5}, 1, 0, 0, "approved"}, // quorum ramené au nombre de votants
		{ApprovalStep{Rule: "quorum", Quorum: 2}, 0, 2, 1, "rejected"},
	} {
		if got := tc.s.Outcome(tc.yes, tc.no, tc.pending); got != tc.want {
			t.Errorf("cas %d : %q, attendu %q", i, got, tc.want)
		}
	}
}

func TestPriorityFor(t *testing.T) {
	c := preset()
	for _, tc := range []struct {
		i, u int
		want string
	}{{1, 1, "p1"}, {3, 3, "p4"}, {2, 1, "p2"}, {9, 0, "p3"}} {
		if got := c.PriorityFor("incident", tc.i, tc.u); got != tc.want {
			t.Errorf("%d×%d = %s", tc.i, tc.u, got)
		}
	}
	c.Priorities.ByType = map[string]Matrix{"change": {Cell(1, 1): "p4"}}
	if c.PriorityFor("change", 1, 1) != "p4" || c.PriorityFor("change", 1, 2) != "p2" || c.PriorityFor("incident", 1, 1) != "p1" {
		t.Error("matrice par type ignorée")
	}
	c.Priorities.Levels[0].Archived, c.Priorities.Levels[0].ReplacedBy = true, "p2"
	if c.PriorityFor("incident", 1, 1) != "p2" || c.Rank("p2") != 1 || c.Rank("p1") != 1 || c.LevelAt(1).Key != "p2" {
		t.Error("niveau archivé : remplaçant non suivi")
	}
}

func TestPolicySelection(t *testing.T) {
	c := preset()
	c.Queues.Queues = append(c.Queues.Queues, Queue{Item: Item{Key: "reseau", Label: "Réseau"}}, Queue{Item: Item{Key: "vip", Label: "VIP"}, Policy: "vip"})
	c.SLA.Policies = append(c.SLA.Policies,
		Policy{Item: Item{Key: "reseau_incident", Label: "x"}, Types: []string{"incident"}, Queues: []string{"reseau"}},
		Policy{Item: Item{Key: "reseau", Label: "x"}, Queues: []string{"reseau"}},
		Policy{Item: Item{Key: "vip", Label: "x"}},
		Policy{Item: Item{Key: "defaut", Label: "x"}, Default: true})
	for _, tc := range [][3]string{{"incident", "reseau", "reseau_incident"}, {"request", "reseau", "demandes"}, {"change", "reseau", "reseau"},
		{"incident", "support", "incidents"}, {"change", "support", "defaut"}, {"incident", "vip", "vip"}} {
		p, why := c.PolicyFor(tc[0], tc[1])
		if p == nil || p.Key != tc[2] || why == "" {
			t.Errorf("%s/%s → %v (%s), attendu %s", tc[0], tc[1], p, why, tc[2])
		}
	}
	if p, _ := preset().PolicyFor("change", "support"); p != nil {
		t.Error("les changements n'ont pas de SLA en 1.5")
	}
	inc := preset()
	p, _ := inc.PolicyFor("incident", "support")
	if m, cal := inc.Target(p, "resolution", "incident", "support", "p1"); m != 240 || cal != "continu" {
		t.Errorf("P1 : %d min, calendrier %s", m, cal)
	}
	if m, cal := inc.Target(p, "resolution", "incident", "support", "p2"); m != 480 || cal != "heures_ouvrees" {
		t.Errorf("P2 : %d min, calendrier %s", m, cal)
	}
}

func at(t *testing.T, s string) time.Time {
	v, err := time.ParseInLocation("2006-01-02 15:04", s, brussels(t))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func clockOf(l []Clock, key string) Clock {
	for _, k := range l {
		if k.Counter == key {
			return k
		}
	}
	return Clock{}
}

func TestClockLifecycle(t *testing.T) {
	c := preset()
	w := c.Workflows["incident"]
	p, _ := c.PolicyFor("incident", "support")
	st := func(k string) *Status { return w.Status(k) }
	t0 := at(t, "2026-12-14 09:00") // lundi
	l := c.Retarget(nil, p, "incident", "support", "p3", t0)
	l = c.Tick(l, ClockEvent{Kind: "created", Status: st("new")}, t0)
	r := clockOf(l, "resolution")
	if r.Due == nil || !r.Due.Equal(at(t, "2026-12-17 10:30")) { // 24 h ouvrées à 7 h 30 par jour
		t.Fatalf("échéance initiale : %v", r.Due)
	}
	// Prise en charge par un technicien : arrête « prise en charge », pas « première réponse ».
	t1 := t0.Add(time.Hour)
	l = c.Tick(l, ClockEvent{Kind: "status", From: st("new"), Status: st("in_progress"), Agent: true}, t1)
	if k := clockOf(l, "prise_en_charge"); k.StoppedAt == nil || k.Breached {
		t.Errorf("prise en charge : %+v", k)
	}
	if clockOf(l, "premiere_reponse").StoppedAt != nil {
		t.Error("première réponse arrêtée sans réponse")
	}
	// Pause de 2 h ouvrées : l'échéance recule d'autant.
	l = c.Tick(l, ClockEvent{Kind: "status", From: st("in_progress"), Status: st("waiting_requester"), Agent: true}, t1)
	if k := clockOf(l, "resolution"); k.PausedAt == nil || k.NextAt(p) != nil {
		t.Errorf("pause : %+v", k)
	}
	l = c.Tick(l, ClockEvent{Kind: "first_reply", Agent: true}, t1.Add(time.Hour))
	if k := clockOf(l, "resolution"); k.PausedAt == nil {
		t.Error("une réponse ne lève pas la pause")
	}
	l = c.Tick(l, ClockEvent{Kind: "status", From: st("waiting_requester"), Status: st("in_progress")}, t1.Add(2*time.Hour))
	if k := clockOf(l, "resolution"); k.PausedMinutes != 120 || !k.Due.Equal(at(t, "2026-12-17 12:30")) {
		t.Errorf("reprise : %d min, %v", k.PausedMinutes, k.Due)
	}
	// Résolution puis réouverture : le compteur reprend où il s'était arrêté.
	t2 := at(t, "2026-12-15 09:00")
	l = c.Tick(l, ClockEvent{Kind: "status", From: st("in_progress"), Status: st("resolved"), Agent: true}, t2)
	if clockOf(l, "resolution").StoppedAt == nil {
		t.Fatal("résolution : compteur non arrêté")
	}
	l2 := c.Tick(l, ClockEvent{Kind: "status", From: st("resolved"), Status: st("in_progress")}, t2.Add(2*time.Hour))
	if k := clockOf(l2, "resolution"); k.StoppedAt != nil || k.PausedMinutes != 240 {
		t.Errorf("réouverture (reprise) : %+v", k)
	}
	if clockOf(l2, "prise_en_charge").StoppedAt == nil {
		t.Error("réouverture : la prise en charge reste acquise")
	}
	// Résolu → clos : toujours arrêté.
	if k := clockOf(c.Tick(l, ClockEvent{Kind: "status", From: st("resolved"), Status: st("closed")}, t2.Add(time.Hour)), "resolution"); k.StoppedAt == nil {
		t.Error("clôture : compteur relancé")
	}
	c.SLA.Counters[2].Reopen = "reset"
	l3 := c.Tick(l, ClockEvent{Kind: "status", From: st("resolved"), Status: st("in_progress")}, t2.Add(2*time.Hour))
	if k := clockOf(l3, "resolution"); !k.StartedAt.Equal(t2.Add(2*time.Hour)) || k.PausedMinutes != 0 {
		t.Errorf("réouverture (remise à zéro) : %+v", k)
	}
}

func TestClockThresholds(t *testing.T) {
	c := preset()
	p, _ := c.PolicyFor("incident", "support")
	t0 := at(t, "2026-12-14 09:00")
	l := c.Tick(c.Retarget(nil, p, "incident", "support", "p1", t0), ClockEvent{Kind: "created", Status: c.Workflows["incident"].Status("new")}, t0)
	k := clockOf(l, "resolution") // 4 h, 24/7
	if n := k.NextAt(p); n == nil || !n.Equal(t0.Add(192*time.Minute)) {
		t.Fatalf("seuil de 80 %% : %v", n)
	}
	if k.Fire(p, t0.Add(3*time.Hour)) != 0 {
		t.Error("seuil déclenché trop tôt")
	}
	if got := k.Fire(p, t0.Add(200*time.Minute)); got != 80 || k.Breached {
		t.Errorf("80 %% : %d %v", got, k.Breached)
	}
	if k.Fire(p, t0.Add(201*time.Minute)) != 0 {
		t.Error("seuil déclenché deux fois")
	}
	if got := k.Fire(p, t0.Add(5*time.Hour)); got != 100 || !k.Breached || k.NextAt(p) != nil {
		t.Errorf("dépassement : %d %v", got, k.Breached)
	}
	// Après un long arrêt du serveur, seul le seuil le plus haut part.
	k2 := clockOf(l, "resolution")
	if got := k2.Fire(p, t0.Add(9*time.Hour)); got != 100 || len(k2.Fired) != 2 {
		t.Errorf("rattrapage : %d %v", got, k2.Fired)
	}
	// Changement de priorité : nouvelle échéance, même départ.
	l = c.Retarget(l, p, "incident", "support", "p3", t0.Add(time.Hour))
	if k := clockOf(l, "resolution"); !k.Due.Equal(at(t, "2026-12-17 10:30")) || !k.StartedAt.Equal(t0) {
		t.Errorf("priorité modifiée : %v", k.Due)
	}
	if len(p.ActionsAt("resolution", 80)) != 1 || len(p.ActionsAt("prise_en_charge", 80)) != 0 {
		t.Error("actions de seuil")
	}
}

func TestRoute(t *testing.T) {
	c := preset()
	c.Queues.Queues = append(c.Queues.Queues, Queue{Item: Item{Key: "reseau", Label: "Réseau"}, Types: []string{"incident"}}, Queue{Item: Item{Key: "achats", Label: "Achats"}})
	c.Categories.Categories = append(c.Categories.Categories, Category{Item: Item{Key: "wifi", Label: "Wi-Fi"}, Parent: "reseau"})
	for i := range c.Categories.Categories {
		if c.Categories.Categories[i].Key == "reseau" {
			c.Categories.Categories[i].Queue = "reseau"
		}
	}
	c.Routing.Rules = []RoutingRule{
		{Key: "r0", Label: "inactive", Queue: "achats"},
		{Key: "r1", Label: "achat", Enabled: true, When: &Cond{Field: "text", Op: "contains", Value: []any{"commande", "devis"}}, Queue: "achats", Priority: "p4", Tags: []string{"achat"}},
		{Key: "r2", Label: "jamais pour une demande", Enabled: true, When: &Cond{Field: "source", Op: "eq", Value: "portal"}, Queue: "reseau"}}
	for _, tc := range []struct {
		f    Facts
		want string
	}{
		{Facts{"type": "request", "text": "Devis écran"}, "achats"},
		{Facts{"type": "incident", "text": "x", "source": "portal"}, "reseau"},
		{Facts{"type": "request", "text": "x", "source": "portal"}, "support"}, // file refusant le type
		{Facts{"type": "incident", "category": c.CategoryPath("wifi")}, "reseau"},
		{Facts{"type": "request", "category": c.CategoryPath("wifi")}, "support"},
		{Facts{"type": "incident"}, "support"},
	} {
		if got := c.Route(tc.f); got.Queue != tc.want || got.Reason == "" {
			t.Errorf("%v → %+v, attendu %s", tc.f, got, tc.want)
		}
	}
	if r := c.Route(Facts{"type": "request", "text": "devis"}); r.Priority != "p4" || len(r.Tags) != 1 {
		t.Errorf("priorité et étiquettes : %+v", r)
	}
}

func TestRefFormat(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	typ := TicketType{Item: Item{Key: "incident", Label: "Incident"}, Prefix: "INC", Format: "{PREFIXE}-{NNNNNN}"}
	if got := FormatRef(&typ, 42, now); got != "INC-000042" {
		t.Error(got)
	}
	typ.Format, typ.YearlyReset = "{PREFIXE}-{AAAA}{MM}-{NNN}", true
	if got := FormatRef(&typ, 1234, now); got != "INC-202612-1234" || CheckFormat(&typ) != nil || CounterScope(&typ, now) != "incident:2026" {
		t.Error(got)
	}
	for _, bad := range []string{"INC", "{PREFIXE}-{X}-{NN}", "{NN}{NN}", "{PREFIXE} {NN}", "a/{NN}", "{PREFIXE}-{NNNN}"} {
		typ.Format = bad
		if CheckFormat(&typ) == nil { // le dernier : remise à zéro annuelle sans année
			t.Errorf("format accepté : %s", bad)
		}
	}
}

func fieldsConfig() *Config {
	c := preset()
	c.Fields.Fields = []Field{
		{Item: Item{Key: "montant", Label: "Montant"}, Type: "number", Types: []string{"request"}, Portal: "edit"},
		{Item: Item{Key: "site", Label: "Site"}, Type: "select", Options: []string{"Liège", "Namur"}, Required: true, Portal: "edit"},
		{Item: Item{Key: "secret", Label: "Note interne"}, Type: "text"},
		{Item: Item{Key: "lu", Label: "Suivi"}, Type: "text", Portal: "read"},
		{Item: Item{Key: "puces", Label: "Choix"}, Type: "multiselect", Options: []string{"a", "b"}},
		{Item: Item{Key: "detail", Label: "Détail"}, Type: "text", Required: true, ShowIf: &Cond{Field: "cf.montant", Op: "gt", Value: 100.0}, Types: []string{"request"}}}
	return c
}

func TestCleanFields(t *testing.T) {
	c := fieldsConfig()
	got, changed, err := c.CleanFields("request", "", nil, map[string]any{"montant": "12,5", "site": "Liège", "puces": []any{"a", "a", "b"}}, false, true, Facts{})
	if err != nil || got["montant"] != 12.5 || len(got["puces"].([]string)) != 2 || len(changed) != 3 {
		t.Fatalf("%v %v %v", got, changed, err)
	}
	for name, in := range map[string]map[string]any{
		"obligatoire absent":            {},
		"hors liste":                    {"site": "Paris"},
		"nombre":                        {"site": "Liège", "montant": "beaucoup"},
		"champ inconnu":                 {"site": "Liège", "zz": 1},
		"obligatoire affiché (montant)": {"site": "Liège", "montant": 500.0},
	} {
		if _, _, err := c.CleanFields("request", "", nil, in, false, true, Facts{}); err == nil {
			t.Errorf("%s : accepté", name)
		}
	}
	if _, _, err := c.CleanFields("incident", "", nil, map[string]any{"site": "Namur", "montant": 3.0}, false, true, Facts{}); err == nil {
		t.Error("champ d'un autre type accepté")
	}
	got, _, err = c.CleanFields("request", "", map[string]any{"site": "Namur", "secret": "x"}, map[string]any{"secret": nil}, false, false, Facts{})
	if _, still := got["secret"]; err != nil || still || got["site"] != "Namur" {
		t.Errorf("effacement : %v %v", got, err)
	}
}

func TestFieldsPortal(t *testing.T) {
	c := fieldsConfig()
	for _, k := range []string{"secret", "lu"} {
		if _, _, err := c.CleanFields("request", "", nil, map[string]any{"site": "Namur", k: "forcé"}, true, true, Facts{}); err == nil {
			t.Errorf("« %s » modifié depuis le portail", k)
		}
	}
}

func TestRuleMatch(t *testing.T) {
	r := Rule{Key: "r", Label: "R", Enabled: true, Types: []string{"incident"}, Trigger: Trigger{Event: "field_changed", Field: "priority"}, When: &Cond{Field: "priority", Op: "eq", Value: "p1"}}
	f := Facts{"type": "incident", "priority": "p1"}
	ev := Event{Name: "updated", Fields: []string{"priority"}}
	if ok, why := r.Matches(ev, f); !ok {
		t.Error(why)
	}
	for name, tc := range map[string]struct {
		ev Event
		f  Facts
	}{"autre champ": {Event{Name: "updated", Fields: []string{"title"}}, f}, "autre type": {ev, Facts{"type": "request", "priority": "p1"}}, "condition": {ev, Facts{"type": "incident", "priority": "p2"}}} {
		if ok, why := r.Matches(tc.ev, tc.f); ok || why == "" {
			t.Errorf("%s : règle déclenchée", name)
		}
	}
	com := Trigger{Event: "commented", Kind: "public", By: "requester"}
	if !com.Hits(Event{Name: "commented", Kind: "public", By: "requester"}) || com.Hits(Event{Name: "commented", Kind: "public", By: "agent"}) {
		t.Error("commentaire")
	}
	if tr := (Trigger{Event: "sla", Pct: 80}); !tr.Hits(Event{Name: "sla", Counter: "resolution", Pct: 80}) || tr.Hits(Event{Name: "sla", Pct: 100}) {
		t.Error("seuil SLA")
	}
}

func TestRuleLoopWarning(t *testing.T) {
	c := preset()
	c.Rules.Rules = []Rule{{Key: "boucle", Label: "Boucle", Enabled: true, Trigger: Trigger{Event: "field_changed", Field: "title"}, Actions: []Action{{Kind: "set_field", Field: "title", Value: "x"}}}}
	l := Validate(c, nil)
	if HasErrors(l) || len(l) != 1 || l[0].Level != "warning" {
		t.Errorf("%+v", l)
	}
}

func TestRender(t *testing.T) {
	got := Render("[{{ticket.ref}}] {{ ticket.title }} {{inconnu}}", map[string]string{"ticket.ref": "INC-1", "ticket.title": "{{ticket.ref}}"})
	if got != "[INC-1] {{ticket.ref}}" { // une valeur n'est jamais réinterprétée
		t.Errorf("%q", got)
	}
	if preset().CheckTemplate("{{ticket.zz}}") == nil {
		t.Error("variable inconnue acceptée")
	}
}

func TestSlug(t *testing.T) {
	used := map[string]bool{}
	for _, tc := range [][2]string{{"Accès et comptes", "acces_et_comptes"}, {"Accès & comptes", "acces_comptes"}, {"Accès et comptes", "acces_et_comptes_2"}, {"2e étage", "c_2e_etage"}, {"???", "c"}} {
		if got := Slug(tc[0], used); got != tc[1] {
			t.Errorf("%s → %s, attendu %s", tc[0], got, tc[1])
		}
	}
}
