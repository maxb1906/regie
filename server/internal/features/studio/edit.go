package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/features/cmdb"
	"github.com/maxb1906/regie/server/internal/rbac"
)

const (
	defaultPowerIn = "alim1"
	maxPortKey     = 120
	maxValue       = 1_000_000 // mm, W, Wh : garde-fou de saisie, loin des limites de la base
)

type editor struct{ d *deps.Deps }

func init() {
	routes = append(routes, func(r chi.Router, d *deps.Deps) {
		e := &editor{d: d}
		edit := rbac.Require("topology.edit")
		// Un placement écrit dans la fiche CI : double droit.
		r.With(edit, rbac.Require("cmdb.write")).Put("/api/topology/studio/placement/{ci}", e.putPlacement)
		r.With(edit).Put("/api/topology/studio/items/{ci}", e.putItem)
		r.With(edit).Post("/api/topology/studio/power", e.createPower)
		r.With(edit).Delete("/api/topology/studio/power/{id}", e.deletePower)
	})
}

// loadDrawable lit un CI dans le périmètre du compte et vérifie que le studio le dessine.
func (e *editor) loadDrawable(ctx context.Context, id string) (cmdb.CI, error) {
	c, err := cmdb.LoadCI(ctx, e.d, rbac.From(ctx), id)
	if err != nil {
		return c, err
	}
	if !slices.Contains(sceneClasses, c.ClassID) {
		return c, core.ErrBadRequest("« " + c.Name + " » n'est pas un matériel du studio")
	}
	if c.Status == "retired" {
		return c, core.ErrBadRequest("« " + c.Name + " » est retiré du parc")
	}
	var hosted bool
	if err := e.d.DB.QueryRow(ctx, `SELECT `+hostedSQL+` FROM cis c WHERE c.id=$1`, c.ID).Scan(&hosted); err != nil {
		return c, err
	}
	if hosted {
		return c, core.ErrBadRequest("« " + c.Name + " » est hébergé par un autre CI : il n'a pas de boîtier")
	}
	return c, nil
}

// audit journalise une écriture sur un CI.
func (e *editor) audit(ctx context.Context, action string, c cmdb.CI, detail any) error {
	machine := ""
	if c.MachineID != nil {
		machine = *c.MachineID
	}
	return e.d.Audit.Record(ctx, action, c.Ref+" "+c.Name, machine, detail)
}

// ---------- Placement ----------

// decodePlacement lit {"placement": …}. null vaut « retirer » ; un corps sans
// placement est refusé, pour ne pas retirer un appareil par erreur.
func decodePlacement(r *http.Request) (*Placement, error) {
	var in struct {
		Placement json.RawMessage `json:"placement"`
	}
	if err := core.Decode(r, &in); err != nil {
		return nil, err
	}
	if len(in.Placement) == 0 {
		return nil, core.ErrBadRequest("Placement manquant (null pour retirer l'appareil)")
	}
	var p *Placement
	dec := json.NewDecoder(bytes.NewReader(in.Placement))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return nil, core.ErrBadRequest("Placement invalide : " + err.Error())
	}
	if p == nil {
		return nil, nil
	}
	switch p.Zone {
	case ZoneBench:
		if p.X < 0 || p.X > maxValue {
			return nil, core.ErrBadRequest("Position invalide sur le plan de travail")
		}
		return &Placement{Zone: ZoneBench, X: p.X}, nil
	case ZoneRack:
		if p.RackID == "" {
			return nil, core.ErrBadRequest("Baie manquante")
		}
		return &Placement{Zone: ZoneRack, RackID: p.RackID, U: p.U, Height: p.Height}, nil
	}
	return nil, core.ErrBadRequest("Zone inconnue : choisissez « rack » ou « bench »")
}

// checkRackFit refuse une position hors de la baie. Les bornes sont testées une
// à une : la somme U + hauteur ne peut pas déborder.
func checkRackFit(u, height, units int) error {
	if u < 1 || height < 1 {
		return core.ErrBadRequest("U et hauteur commencent à 1")
	}
	if u > units || height > units || u+height-1 > units {
		return core.ErrBadRequest(fmt.Sprintf("L'appareil dépasse de la baie (%d U)", units))
	}
	return nil
}

// slot : U occupés par un appareil d'une baie.
type slot struct {
	Name      string
	U, Height int
}

// occupant rend le premier appareil qui chevauche les U demandés.
func occupant(u, height int, slots []slot) (string, bool) {
	for _, s := range slots {
		if u < s.U+max(s.Height, 1) && s.U < u+height {
			return s.Name, true
		}
	}
	return "", false
}

// change : champ de la fiche CI modifié (historique, audit, événement).
type change struct {
	Field string `json:"field"`
	Old   string `json:"old"`
	New   string `json:"new"`
}

func (e *editor) putPlacement(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := decodePlacement(r)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "ci")
	var c cmdb.CI
	if p == nil {
		// Retirer reste possible pour un CI que le studio ne dessine plus.
		c, err = cmdb.LoadCI(ctx, e.d, rbac.From(ctx), id)
	} else {
		c, err = e.loadDrawable(ctx, id)
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	rackName := ""
	if p != nil && p.Zone == ZoneRack {
		rack, err := cmdb.LoadCI(ctx, e.d, rbac.From(ctx), p.RackID)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		if rack.ClassID != "rack" || rack.Status == "retired" {
			core.Fail(w, r, core.ErrBadRequest("« "+rack.Name+" » n'est pas une baie en service"))
			return
		}
		if err := checkRackFit(p.U, p.Height, rackUnits(rack.Attrs)); err != nil {
			core.Fail(w, r, err)
			return
		}
		rackName = rack.Name
	}

	var changes []change
	err = pgx.BeginFunc(ctx, e.d.DB, func(tx pgx.Tx) error {
		var err error
		changes, err = place(ctx, tx, c.ID, p)
		return err
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := e.audit(ctx, "studio.placement", c, map[string]any{"placement": p, "rack": rackName, "changes": core.NonNil(changes)}); err != nil {
		core.Fail(w, r, err)
		return
	}
	// Comme une modification de fiche : le flux en direct prévient les autres
	// consoles, y compris pour un simple déplacement sur le plan de travail.
	if c2, err := cmdb.LoadCI(ctx, e.d, systemPrincipal, c.ID); err == nil {
		e.d.Publish(ctx, "ci.updated", map[string]any{"ci": c2, "changes": core.NonNil(changes)})
	}
	core.OK(w, map[string]any{"ok": true})
}

// systemPrincipal : relecture sans restriction pour les événements internes.
var systemPrincipal = &rbac.Principal{Username: "system", Permissions: []string{"*"}}

// place écrit la position d'un CI dans la transaction : U et hauteur, une seule
// relation « situé dans » vers une baie, position sur le plan de travail. Les
// relations vers un local ne sont pas touchées.
func place(ctx context.Context, tx pgx.Tx, ci string, p *Placement) ([]change, error) {
	lock := []string{ci}
	var rack string
	var u, height, bench *int
	if p != nil {
		switch p.Zone {
		case ZoneRack:
			rack, u, height = p.RackID, &p.U, &p.Height
			lock = append(lock, rack)
		case ZoneBench:
			bench = &p.X
		}
	}
	// Le verrou sur la baie empêche deux poses simultanées sur les mêmes U.
	if _, err := tx.Exec(ctx, `SELECT 1 FROM cis WHERE id::text = ANY($1) ORDER BY id FOR NO KEY UPDATE`, lock); err != nil {
		return nil, err
	}
	if rack != "" {
		slots, err := rackSlots(ctx, tx, rack, ci)
		if err != nil {
			return nil, err
		}
		if name, taken := occupant(p.U, p.Height, slots); taken {
			return nil, core.ErrConflict("Ces U sont déjà occupés par « " + name + " »")
		}
	}

	var oldU, oldHeight *int
	if err := tx.QueryRow(ctx, `SELECT rack_u, rack_height FROM cis WHERE id=$1`, ci).Scan(&oldU, &oldHeight); err != nil {
		return nil, err
	}
	changes := []change{}
	for _, f := range []struct {
		name     string
		old, new *int
	}{{"rack_u", oldU, u}, {"rack_height", oldHeight, height}} {
		if o, n := intText(f.old), intText(f.new); o != n {
			changes = append(changes, change{f.name, o, n})
		}
	}
	if len(changes) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE cis SET rack_u=$2, rack_height=$3, updated_at=now() WHERE id=$1`, ci, u, height); err != nil {
			return nil, err
		}
		for _, ch := range changes {
			if _, err := tx.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, old_value, new_value, source) VALUES ($1,$2,'update',$3,$4,$5,'manuel')`,
				ci, core.ActorFrom(ctx).Username, ch.Field, ch.Old, ch.New); err != nil {
				return nil, err
			}
		}
	}
	moved, err := setRack(ctx, tx, ci, rack)
	if err != nil {
		return nil, err
	}
	changes = append(changes, moved...)

	if bench != nil {
		_, err = tx.Exec(ctx, `INSERT INTO studio_items(ci_id, bench_x, updated_by) VALUES ($1,$2,$3)
			ON CONFLICT (ci_id) DO UPDATE SET bench_x=EXCLUDED.bench_x, updated_by=EXCLUDED.updated_by, updated_at=now()`, ci, *bench, core.ActorFrom(ctx).Username)
	} else {
		_, err = tx.Exec(ctx, `UPDATE studio_items SET bench_x=NULL, updated_by=$2, updated_at=now() WHERE ci_id=$1 AND bench_x IS NOT NULL`,
			ci, core.ActorFrom(ctx).Username)
	}
	return changes, err
}

// rackSlots : U occupés dans une baie, sans le CI déplacé. Toutes les classes
// comptent, même celles que le studio ne dessine pas : la place est prise.
func rackSlots(ctx context.Context, tx pgx.Tx, rack, except string) ([]slot, error) {
	rows, err := tx.Query(ctx, `SELECT c.name, c.rack_u, coalesce(c.rack_height, 1) FROM (`+rackOfSQL+`) p JOIN cis c ON c.id=p.ci
		WHERE p.rack::text=$1 AND c.id::text<>$2 AND c.status <> 'retired' AND c.rack_u >= 1 AND NOT `+hostedSQL+` ORDER BY c.rack_u, c.name`, rack, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []slot{}
	for rows.Next() {
		var s slot
		if err := rows.Scan(&s.Name, &s.U, &s.Height); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// setRack ne laisse qu'une relation « situé dans » vers une baie (aucune si rack
// est vide), avec la même trace d'historique que la CMDB.
func setRack(ctx context.Context, tx pgx.Tx, ci, rack string) ([]change, error) {
	rows, err := tx.Query(ctx, `SELECT rel.id::text, k.id::text, k.name FROM ci_relations rel JOIN cis k ON k.id=rel.target_id
		WHERE rel.type='located_in' AND rel.source_id=$1 AND k.class_id='rack' ORDER BY rel.created_at, rel.id`, ci)
	if err != nil {
		return nil, err
	}
	type relation struct{ id, rack, name string }
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (relation, error) {
		var x relation
		err := row.Scan(&x.id, &x.rack, &x.name)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	// history écrit la relation sur les deux fiches.
	user := core.ActorFrom(ctx).Username
	history := func(other, field, reverse, column string) error {
		for _, side := range [][3]string{{ci, other, field}, {other, ci, reverse}} {
			if _, err := tx.Exec(ctx, `INSERT INTO ci_history(ci_id, username, action, field, `+column+`) VALUES ($1,$2,'relation',$3,
				(SELECT 'CI-'||lpad(number::text,6,'0')||' '||name FROM cis WHERE id=$4))`, side[0], user, side[2], side[1]); err != nil {
				return err
			}
		}
		return nil
	}
	label := cmdb.RelationTypes["located_in"]

	changes := []change{}
	kept := false
	for _, x := range list {
		if x.rack == rack && !kept {
			kept = true
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM ci_relations WHERE id=$1`, x.id); err != nil {
			return nil, err
		}
		removed := "relation retirée : " + label[0]
		if err := history(x.rack, removed, removed, "old_value"); err != nil {
			return nil, err
		}
		changes = append(changes, change{"located_in", x.name, ""})
	}
	if rack == "" || kept {
		return changes, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ci_relations(type, source_id, target_id, created_by) VALUES ('located_in',$1,$2,$3)`, ci, rack, user); err != nil {
		return nil, err
	}
	if err := history(rack, label[0], label[1], "new_value"); err != nil {
		return nil, err
	}
	var name string
	if err := tx.QueryRow(ctx, `SELECT name FROM cis WHERE id=$1`, rack).Scan(&name); err != nil {
		return nil, err
	}
	return append(changes, change{"located_in", "", name}), nil
}

func intText(p *int) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(*p)
}

// ---------- Façade, consommation et capacité ----------

func (e *editor) putItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		Face      *FaceSpec `json:"face"`
		PowerW    *int      `json:"power_w"`
		CapacityW *int      `json:"capacity_w"`
		BatteryWh *int      `json:"battery_wh"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, v := range []struct {
		name  string
		value *int
	}{{"Consommation", in.PowerW}, {"Puissance maximale", in.CapacityW}, {"Énergie de la batterie", in.BatteryWh}} {
		if v.value != nil && (*v.value < 0 || *v.value > maxValue) {
			core.Fail(w, r, core.ErrBadRequest(v.name+" invalide"))
			return
		}
	}
	var face []byte // nil : façade déduite
	if in.Face != nil {
		f, err := cleanFace(*in.Face)
		if err == nil {
			face, err = json.Marshal(f)
		}
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		in.Face = &f
	}
	c, err := e.loadDrawable(ctx, chi.URLParam(r, "ci"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := e.d.DB.Exec(ctx, `INSERT INTO studio_items(ci_id, face, power_w, capacity_w, battery_wh, updated_by) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (ci_id) DO UPDATE SET face=EXCLUDED.face, power_w=EXCLUDED.power_w, capacity_w=EXCLUDED.capacity_w, battery_wh=EXCLUDED.battery_wh,
		updated_by=EXCLUDED.updated_by, updated_at=now()`, c.ID, face, in.PowerW, in.CapacityW, in.BatteryWh, core.ActorFrom(ctx).Username); err != nil {
		core.Fail(w, r, err)
		return
	}
	detail := map[string]any{"face": nil, "power_w": in.PowerW, "capacity_w": in.CapacityW, "battery_wh": in.BatteryWh}
	if in.Face != nil {
		detail["face"] = map[string]any{"form": in.Face.Form, "ports": len(in.Face.Ports), "bays": in.Face.Bays}
	}
	if err := e.audit(ctx, "studio.item", c, detail); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}

// ---------- Câbles d'alimentation ----------

// checkPower refuse un port déjà pris et une boucle d'alimentation (fonction pure).
func checkPower(links []powerLink, add powerLink) error {
	feeds := map[string][]string{}
	for _, l := range links {
		if l.Source == add.Source && l.SourcePort == add.SourcePort {
			return core.ErrConflict("La prise « " + add.SourcePort + " » est déjà utilisée")
		}
		if l.Target == add.Target && l.TargetPort == add.TargetPort {
			return core.ErrConflict("L'entrée « " + add.TargetPort + " » est déjà alimentée")
		}
		feeds[l.Source] = append(feeds[l.Source], l.Target)
	}
	// Boucle : l'appareil à alimenter alimente déjà la source, de près ou de loin.
	seen := map[string]bool{add.Target: true}
	for queue := []string{add.Target}; len(queue) > 0; queue = queue[1:] {
		if queue[0] == add.Source {
			return core.ErrConflict("Boucle d'alimentation : cet appareil alimente déjà la source")
		}
		for _, next := range feeds[queue[0]] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return nil
}

func (e *editor) createPower(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		SourceCI   string `json:"source_ci"`
		SourcePort string `json:"source_port"`
		TargetCI   string `json:"target_ci"`
		TargetPort string `json:"target_port"`
	}
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	add := powerLink{Source: in.SourceCI, SourcePort: strings.TrimSpace(in.SourcePort), Target: in.TargetCI, TargetPort: strings.TrimSpace(in.TargetPort)}
	if add.TargetPort == "" {
		add.TargetPort = defaultPowerIn
	}
	switch {
	case add.Source == "" || add.Target == "" || add.Source == add.Target:
		core.Fail(w, r, core.ErrBadRequest("Choisissez deux appareils différents"))
		return
	case add.SourcePort == "":
		core.Fail(w, r, core.ErrBadRequest("Choisissez la prise de la source"))
		return
	case len(add.SourcePort) > maxPortKey || len(add.TargetPort) > maxPortKey:
		core.Fail(w, r, core.ErrBadRequest("Nom de port trop long"))
		return
	}
	source, err := e.loadDrawable(ctx, add.Source)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	target, err := e.loadDrawable(ctx, add.Target)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	// Un port connu doit être du bon type. Un port inconnu est accepté : la
	// scène l'ajoute à la façade, comme pour un lien réseau.
	devices, _, err := loadDevices(ctx, e.d, []string{source.ID, target.ID})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	for _, d := range devices {
		key, media, msg := add.SourcePort, MediaPowerOut, "n'est pas une sortie d'alimentation"
		if d.ID == target.ID {
			key, media, msg = add.TargetPort, MediaPowerIn, "n'est pas une entrée d'alimentation"
		}
		if p := d.Face.port(key); p != nil && p.Media != media {
			core.Fail(w, r, core.ErrBadRequest("Le port « "+key+" » de « "+d.Label+" » "+msg))
			return
		}
	}
	err = pgx.BeginFunc(ctx, e.d.DB, func(tx pgx.Tx) error {
		// Deux câbles posés en même temps pourraient former une boucle à eux deux.
		if _, err := tx.Exec(ctx, `LOCK TABLE studio_power_links IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, powerSQL)
		if err != nil {
			return err
		}
		links, err := pgx.CollectRows(rows, scanPower)
		if err != nil {
			return err
		}
		if err := checkPower(links, add); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO studio_power_links(source_ci, source_port, target_ci, target_port, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id::text`,
			add.Source, add.SourcePort, add.Target, add.TargetPort, core.ActorFrom(ctx).Username).Scan(&add.ID)
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := e.auditPower(ctx, "studio.power_create", source, target, add); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"id": add.ID})
}

func (e *editor) auditPower(ctx context.Context, action string, source, target cmdb.CI, l powerLink) error {
	return e.d.Audit.Record(ctx, action, source.Ref+" "+source.Name+" → "+target.Ref+" "+target.Name, "",
		map[string]any{"id": l.ID, "source_port": l.SourcePort, "target_port": l.TargetPort})
}

func (e *editor) deletePower(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := e.d.DB.Query(ctx, powerSQL+` WHERE id::text=$1`, chi.URLParam(r, "id"))
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	l, err := pgx.CollectExactlyOneRow(rows, scanPower)
	if core.IsNoRows(err) {
		err = core.ErrNotFound("Câble introuvable")
	}
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	source, err := cmdb.LoadCI(ctx, e.d, rbac.From(ctx), l.Source)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	target, err := cmdb.LoadCI(ctx, e.d, rbac.From(ctx), l.Target)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if _, err := e.d.DB.Exec(ctx, `DELETE FROM studio_power_links WHERE id=$1`, l.ID); err != nil {
		core.Fail(w, r, err)
		return
	}
	if err := e.auditPower(ctx, "studio.power_delete", source, target, l); err != nil {
		core.Fail(w, r, err)
		return
	}
	core.OK(w, map[string]any{"ok": true})
}
