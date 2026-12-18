package ticketconfig

import (
	"slices"
	"strings"
	"time"
)

// Clock : état d'un compteur SLA sur un ticket. Les durées sont ouvrées, selon
// le calendrier retenu ; l'échéance recule du temps passé en pause.
type Clock struct {
	Counter       string     `json:"counter"`
	Label         string     `json:"label,omitempty"`
	Minutes       int        `json:"minutes"` // 0 = mesuré sans objectif
	Calendar      string     `json:"calendar"`
	StartedAt     *time.Time `json:"started_at"`
	PausedAt      *time.Time `json:"paused_at"`
	PausedMinutes int        `json:"paused_minutes"`
	StoppedAt     *time.Time `json:"stopped_at"`
	Due           *time.Time `json:"due"`
	Breached      bool       `json:"breached"`
	Fired         []int      `json:"fired,omitempty"` // seuils déjà traités (%)
}

// ClockEvent : événement qui fait avancer les compteurs.
type ClockEvent struct {
	Kind   string  // created | status | first_reply | assigned | action
	From   *Status // status
	Status *Status // statut courant (created, status)
	Agent  bool    // déclenché par un technicien
}

func (ev ClockEvent) hits(tokens []string) bool {
	for _, t := range tokens {
		if t == ev.Kind {
			return true
		}
		if ev.Status == nil || (ev.Kind != "created" && ev.Kind != "status") {
			continue
		}
		if inStatus(t, ev.Status, ev.Agent) {
			return true
		}
	}
	return false
}

func inStatus(token string, s *Status, agent bool) bool {
	kind, v, ok := strings.Cut(token, ":")
	if !ok || s == nil {
		return false
	}
	switch kind {
	case "status":
		return s.Key == v
	case "category":
		return s.Category == v
	case "agent_category":
		return agent && s.Category == v
	}
	return false
}

// Pauses : le statut suspend-il ce compteur ?
func (s *Status) Pauses(counter string) bool {
	return s != nil && (slices.Contains(s.Pause, "*") || slices.Contains(s.Pause, counter))
}

func (c *Config) cal(key string) *Calendar {
	if cal := c.calendars[key]; cal != nil {
		return cal
	}
	return &Calendar{Loc: time.Local} // sans plage : temps réel
}

func (c *Config) due(k *Clock) {
	if k.StartedAt == nil || k.Minutes <= 0 {
		k.Due = nil
		return
	}
	d := c.cal(k.Calendar).Add(*k.StartedAt, time.Duration(k.Minutes+k.PausedMinutes)*time.Minute)
	k.Due = &d
}

// Retarget aligne les compteurs sur la politique, la priorité et la file : un
// compteur manquant est ajouté, une échéance en cours recalculée. Un compteur
// arrêté garde son échéance.
func (c *Config) Retarget(clocks []Clock, p *Policy, typ, queue, priority string, now time.Time) []Clock {
	if p == nil {
		return clocks
	}
	out := slices.Clone(clocks)
	for _, cn := range c.SLA.Counters {
		i := slices.IndexFunc(out, func(k Clock) bool { return k.Counter == cn.Key })
		minutes, cal := c.Target(p, cn.Key, typ, queue, priority)
		if i < 0 {
			if cn.Archived {
				continue
			}
			out = append(out, Clock{Counter: cn.Key})
			i = len(out) - 1
		}
		k := &out[i]
		if k.StoppedAt != nil || (k.Minutes == minutes && k.Calendar == cal) {
			continue
		}
		k.Minutes, k.Calendar = minutes, cal
		c.due(k)
		// Un seuil repassé dans le futur comptera de nouveau.
		k.Fired = slices.DeleteFunc(slices.Clone(k.Fired), func(pct int) bool {
			t := k.ThresholdAt(pct)
			return t != nil && t.After(now)
		})
	}
	return out
}

// Tick applique un événement aux compteurs.
func (c *Config) Tick(clocks []Clock, ev ClockEvent, now time.Time) []Clock {
	out := slices.Clone(clocks)
	for i := range out {
		k := &out[i]
		cn := c.Counter(k.Counter)
		if cn == nil {
			continue
		}
		if k.StartedAt == nil && ev.hits(cn.Start) {
			k.StartedAt = &now
			c.due(k)
		}
		if k.StartedAt == nil {
			continue
		}
		// Réouverture : le statut quitté arrêtait le compteur, le nouveau non.
		if k.StoppedAt != nil && ev.Kind == "status" && cn.Reopen != "keep" && cn.Reopen != "" {
			was := slices.ContainsFunc(cn.Stop, func(t string) bool { return inStatus(t, ev.From, true) })
			if is := ev.hits(cn.Stop); was && !is {
				if cn.Reopen == "reset" {
					k.StartedAt, k.PausedMinutes, k.Breached, k.Fired = &now, 0, false, nil
				} else {
					k.PausedMinutes += int(c.cal(k.Calendar).Between(*k.StoppedAt, now).Minutes())
				}
				k.StoppedAt = nil
				c.due(k)
			}
		}
		if k.StoppedAt != nil {
			continue
		}
		stop := ev.hits(cn.Stop)
		pause := !stop && ev.Status.Pauses(k.Counter)
		if ev.Status == nil {
			pause = k.PausedAt != nil && !stop
		}
		switch {
		case k.PausedAt != nil && !pause:
			k.PausedMinutes += int(c.cal(k.Calendar).Between(*k.PausedAt, now).Minutes())
			k.PausedAt = nil
			c.due(k)
		case k.PausedAt == nil && pause:
			k.PausedAt = &now
		}
		if stop {
			k.StoppedAt = &now
			if k.Due != nil && now.After(*k.Due) {
				k.Breached = true
			}
		}
	}
	return out
}

// ThresholdAt : instant où le compteur atteint pct % de son délai.
func (k *Clock) ThresholdAt(pct int) *time.Time {
	if k.StartedAt == nil || k.Due == nil || k.StoppedAt != nil || k.PausedAt != nil {
		return nil
	}
	t := *k.Due
	if pct != 100 {
		t = k.StartedAt.Add(time.Duration(float64(k.Due.Sub(*k.StartedAt)) * float64(pct) / 100))
	}
	return &t
}

// ThresholdsOf : seuils surveillés d'un compteur, 100 % compris, croissants.
func (p *Policy) ThresholdsOf(counter string) []int {
	out := []int{100}
	if p != nil {
		for _, t := range p.Thresholds {
			if (len(t.Counters) == 0 || slices.Contains(t.Counters, counter)) && !slices.Contains(out, t.Pct) {
				out = append(out, t.Pct)
			}
		}
	}
	slices.Sort(out)
	return out
}

// NextAt : prochain seuil à surveiller.
func (k *Clock) NextAt(p *Policy) *time.Time {
	for _, pct := range p.ThresholdsOf(k.Counter) {
		if slices.Contains(k.Fired, pct) {
			continue
		}
		if t := k.ThresholdAt(pct); t != nil {
			return t
		}
	}
	return nil
}

// Fire marque les seuils atteints et rend le plus haut (0 = aucun). Un retard
// de plusieurs seuils ne déclenche que le dernier.
func (k *Clock) Fire(p *Policy, now time.Time) int {
	hit := 0
	for _, pct := range p.ThresholdsOf(k.Counter) {
		if slices.Contains(k.Fired, pct) {
			continue
		}
		if t := k.ThresholdAt(pct); t != nil && !now.Before(*t) {
			k.Fired = append(k.Fired, pct)
			hit = pct
		}
	}
	if hit >= 100 {
		k.Breached = true
	}
	return hit
}

// ActionsAt : actions de la politique à ce seuil.
func (p *Policy) ActionsAt(counter string, pct int) []Action {
	var out []Action
	if p == nil {
		return nil
	}
	for _, t := range p.Thresholds {
		if t.Pct == pct && (len(t.Counters) == 0 || slices.Contains(t.Counters, counter)) {
			out = append(out, t.Actions...)
		}
	}
	return out
}
