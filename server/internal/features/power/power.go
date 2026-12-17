// Package power (1.5) : Wake-on-LAN, redémarrage et arrêt d'une machine,
// d'une sélection ou d'un groupe (droit power.use, audité).
//
// Réveil : le serveur diffuse le paquet magique lui-même puis, pour chaque
// sous-réseau, demande à un agent en ligne du même sous-réseau de le relayer
// (les routeurs ne transmettent pas la diffusion).
package power

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/proto/wol"
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/deps"
	"github.com/maxb1906/regie/server/internal/jobs"
	"github.com/maxb1906/regie/server/internal/rbac"
)

func init() {
	deps.Add(deps.Feature{Name: "power", Order: 45, Register: register})
}

type feature struct{ d *deps.Deps }

func register(r chi.Router, d *deps.Deps) {
	f := &feature{d: d}
	r.With(rbac.Require("power.use")).Post("/api/power", f.act)
}

type input struct {
	Action       string       `json:"action"`
	Targets      core.Targets `json:"targets"`
	DelaySeconds int          `json:"delay_seconds"`
	Message      string       `json:"message"`
}

func (f *feature) act(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in input
	if err := core.Decode(r, &in); err != nil {
		core.Fail(w, r, err)
		return
	}
	if !slices.Contains([]string{proto.PowerWake, proto.PowerReboot, proto.PowerShutdown}, in.Action) {
		core.Fail(w, r, core.ErrBadRequest("Action inconnue"))
		return
	}
	if in.DelaySeconds < 0 || in.DelaySeconds > 3600 {
		core.Fail(w, r, core.ErrBadRequest("Délai entre 0 et 3600 secondes"))
		return
	}
	in.Message = strings.TrimSpace(in.Message)
	if len([]rune(in.Message)) > 200 {
		core.Fail(w, r, core.ErrBadRequest("Message de 200 caractères au plus"))
		return
	}
	if in.Targets.All {
		core.Fail(w, r, core.ErrBadRequest("Choisissez des machines ou des groupes"))
		return
	}
	if err := rbac.CheckTargets(ctx, f.d.DB, rbac.From(ctx), in.Targets); err != nil {
		core.Fail(w, r, err)
		return
	}
	ids, err := core.ResolveTargets(ctx, f.d.DB, in.Targets)
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	if len(ids) == 0 {
		core.Fail(w, r, core.ErrBadRequest("Aucune machine ciblée"))
		return
	}
	if len(ids) > 2000 {
		core.Fail(w, r, core.ErrBadRequest("2000 machines au plus par action"))
		return
	}
	if in.Action == proto.PowerWake {
		res, err := f.wake(ctx, ids)
		if err != nil {
			core.Fail(w, r, err)
			return
		}
		_ = f.d.Audit.Record(ctx, "power.wake", plural(len(ids)), "", map[string]any{"machines": len(ids), "sent": res.Sent,
			"relays": res.Relays, "without_mac": len(res.WithoutMAC)})
		core.OK(w, res)
		return
	}
	verb := map[string]string{proto.PowerReboot: "Redémarrage", proto.PowerShutdown: "Arrêt"}[in.Action]
	jobID, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{
		Module: proto.ModulePower, Action: in.Action, Description: verb + " (" + plural(len(ids)) + ")",
		Payload: proto.PowerRequest{DelaySeconds: in.DelaySeconds, Message: in.Message},
		Targets: core.Targets{MachineIDs: ids}, TimeoutSeconds: 60,
		// Une machine éteinte ne doit pas redémarrer des heures plus tard.
		ExpiresIn: 15 * time.Minute, Source: "power",
	})
	if err != nil {
		core.Fail(w, r, err)
		return
	}
	_ = f.d.Audit.Record(ctx, "power."+in.Action, plural(len(ids)), "", map[string]any{"machines": len(ids), "job_id": jobID,
		"delay_seconds": in.DelaySeconds, "message": in.Message})
	core.OK(w, map[string]any{"job_id": jobID, "machines": len(ids)})
}

func plural(n int) string {
	if n == 1 {
		return "1 machine"
	}
	return itoa(n) + " machines"
}

func itoa(n int) string { return strconv.Itoa(n) }

// ---------- Réveil ----------

// Iface : interface réseau d'une machine (inventaire).
type Iface struct {
	MAC      string   `json:"mac"`
	IPs      []string `json:"ips"`
	Prefixes []int    `json:"prefixes"`
}

// Subnet : sous-réseau IPv4 (diffusion) d'une interface, "" si inconnu.
func (i Iface) Subnet() string {
	for k, ip := range i.IPs {
		if k < len(i.Prefixes) {
			if b := wol.Broadcast(ip, i.Prefixes[k]); b != "" {
				return b
			}
		}
	}
	return ""
}

type machine struct {
	ID       string
	Hostname string
	Online   bool
	Ifaces   []Iface
}

// WakeResult : bilan du réveil.
type WakeResult struct {
	Machines   int      `json:"machines"`
	Sent       int      `json:"sent"`
	Relays     []string `json:"relays"`
	WithoutMAC []string `json:"without_mac"`
	Online     []string `json:"already_online"`
}

// Plan : cibles par sous-réseau et relais choisi (agent en ligne du même
// sous-réseau, hors cibles). Fonction pure, testée.
func Plan(targets, all []machine) (bySubnet map[string][]proto.WakeTarget, relays map[string]machine, noMAC []string) {
	bySubnet = map[string][]proto.WakeTarget{}
	relays = map[string]machine{}
	for _, m := range targets {
		found := false
		for _, i := range m.Ifaces {
			if _, err := wol.ParseMAC(i.MAC); err != nil {
				continue
			}
			found = true
			s := i.Subnet()
			bySubnet[s] = append(bySubnet[s], proto.WakeTarget{MAC: i.MAC, Broadcast: s})
		}
		if !found {
			noMAC = append(noMAC, m.Hostname)
		}
	}
	isTarget := map[string]bool{}
	for _, m := range targets {
		isTarget[m.ID] = true
	}
	for s := range bySubnet {
		if s == "" {
			continue
		}
		for _, m := range all {
			if !m.Online || isTarget[m.ID] {
				continue
			}
			if slices.ContainsFunc(m.Ifaces, func(i Iface) bool { return i.Subnet() == s }) {
				if cur, ok := relays[s]; !ok || m.Hostname < cur.Hostname {
					relays[s] = m
				}
			}
		}
	}
	return bySubnet, relays, noMAC
}

func (f *feature) load(ctx context.Context, where string, args ...any) ([]machine, error) {
	rows, err := f.d.DB.Query(ctx, `SELECT m.id::text, m.hostname, m.online, coalesce(i.data->'network','[]'::jsonb)
		FROM machines m LEFT JOIN inventory i ON i.machine_id = m.id WHERE NOT m.revoked AND `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []machine{}
	for rows.Next() {
		var m machine
		var raw []byte
		if err := rows.Scan(&m.ID, &m.Hostname, &m.Online, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &m.Ifaces)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (f *feature) wake(ctx context.Context, ids []string) (WakeResult, error) {
	res := WakeResult{Machines: len(ids), Relays: []string{}, WithoutMAC: []string{}, Online: []string{}}
	targets, err := f.load(ctx, `m.id::text = ANY($1)`, ids)
	if err != nil {
		return res, err
	}
	asleep := []machine{}
	for _, m := range targets {
		if m.Online {
			res.Online = append(res.Online, m.Hostname)
		} else {
			asleep = append(asleep, m)
		}
	}
	if len(asleep) == 0 {
		return res, nil
	}
	online, err := f.load(ctx, `m.online`)
	if err != nil {
		return res, err
	}
	bySubnet, relays, noMAC := Plan(asleep, online)
	res.WithoutMAC = append(res.WithoutMAC, noMAC...)
	for s, list := range bySubnet {
		for _, t := range list {
			if n, err := wol.Send(t.MAC, t.Broadcast); err == nil {
				res.Sent += n
			}
		}
		relay, ok := relays[s]
		if !ok || net.ParseIP(s) == nil {
			continue
		}
		if _, err := f.d.Jobs.Dispatch(ctx, jobs.Spec{
			Module: proto.ModulePower, Action: proto.PowerWake, Description: "Relais Wake-on-LAN (" + plural(len(list)) + ")",
			Payload: proto.PowerWakeRequest{Targets: list}, Targets: core.Targets{MachineIDs: []string{relay.ID}},
			TimeoutSeconds: 30, ExpiresIn: 5 * time.Minute, Source: "power",
		}); err == nil {
			res.Relays = append(res.Relays, relay.Hostname)
		}
	}
	sort.Strings(res.Relays)
	sort.Strings(res.WithoutMAC)
	return res, nil
}
