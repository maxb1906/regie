package tickets

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------- Calendriers ouvrés ----------

type span struct{ from, to int } // minutes depuis minuit

// Calendar : heures ouvrées par jour de semaine, jours fériés belges et jours
// chômés supplémentaires. Sert au calcul des échéances SLA.
type Calendar struct {
	ID      string
	Name    string
	Loc     *time.Location
	Hours   map[time.Weekday][]span
	Belgian bool
	Extra   map[string]bool // AAAA-MM-JJ
}

// Easter : dimanche de Pâques (calendrier grégorien, algorithme de Meeus).
func Easter(y int) time.Time {
	a := y % 19
	b, c := y/100, y%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}

// BelgianHolidays : les dix jours fériés légaux belges de l'année.
func BelgianHolidays(y int) map[string]string {
	e := Easter(y)
	key := func(t time.Time) string { return t.Format("2006-01-02") }
	fixed := func(m time.Month, d int) string { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02") }
	return map[string]string{
		fixed(time.January, 1):   "Nouvel An",
		key(e.AddDate(0, 0, 1)):  "Lundi de Pâques",
		fixed(time.May, 1):       "Fête du Travail",
		key(e.AddDate(0, 0, 39)): "Ascension",
		key(e.AddDate(0, 0, 50)): "Lundi de Pentecôte",
		fixed(time.July, 21):     "Fête nationale",
		fixed(time.August, 15):   "Assomption",
		fixed(time.November, 1):  "Toussaint",
		fixed(time.November, 11): "Armistice",
		fixed(time.December, 25): "Noël",
	}
}

var holidayCache = map[int]map[string]string{}

func isBelgianHoliday(t time.Time) bool {
	y := t.Year()
	h, ok := holidayCache[y]
	if !ok {
		h = BelgianHolidays(y)
		holidayCache[y] = h
	}
	_, found := h[t.Format("2006-01-02")]
	return found
}

func parseHHMM(s string) (int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, fmt.Errorf("heure invalide %q", s)
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 24 || m < 0 || m > 59 || (h == 24 && m != 0) {
		return 0, fmt.Errorf("heure invalide %q", s)
	}
	return h*60 + m, nil
}

// ParseHours lit {"1":[["08:30","12:30"]],…} (0 = dimanche).
func ParseHours(raw []byte) (map[time.Weekday][]span, error) {
	var in map[string][][2]string
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	out := map[time.Weekday][]span{}
	for k, list := range in {
		d, err := strconv.Atoi(k)
		if err != nil || d < 0 || d > 6 {
			return nil, fmt.Errorf("jour invalide %q", k)
		}
		for _, p := range list {
			a, err := parseHHMM(p[0])
			if err != nil {
				return nil, err
			}
			b, err := parseHHMM(p[1])
			if err != nil {
				return nil, err
			}
			if b <= a {
				return nil, fmt.Errorf("plage vide ou inversée %s-%s", p[0], p[1])
			}
			out[time.Weekday(d)] = append(out[time.Weekday(d)], span{a, b})
		}
	}
	return out, nil
}

func (c *Calendar) closed(day time.Time) bool {
	k := day.Format("2006-01-02")
	if c.Extra[k] {
		return true
	}
	return c.Belgian && isBelgianHoliday(day)
}

// intervals : plages ouvrées d'un jour (début de journée dans le fuseau du calendrier).
func (c *Calendar) intervals(day time.Time) [][2]time.Time {
	if c.closed(day) {
		return nil
	}
	var out [][2]time.Time
	for _, sp := range c.Hours[day.Weekday()] {
		s := time.Date(day.Year(), day.Month(), day.Day(), sp.from/60, sp.from%60, 0, 0, c.Loc)
		e := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, c.Loc).AddDate(0, 0, 0)
		if sp.to == 1440 {
			e = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, c.Loc)
		} else {
			e = time.Date(day.Year(), day.Month(), day.Day(), sp.to/60, sp.to%60, 0, 0, c.Loc)
		}
		out = append(out, [2]time.Time{s, e})
	}
	return out
}

func (c *Calendar) hasHours() bool {
	for _, l := range c.Hours {
		if len(l) > 0 {
			return true
		}
	}
	return false
}

// Add ajoute une durée ouvrée à start.
func (c *Calendar) Add(start time.Time, d time.Duration) time.Time {
	if d <= 0 || !c.hasHours() {
		return start.Add(max(d, 0))
	}
	t := start.In(c.Loc)
	remaining := d
	for i := 0; i < 3700; i++ {
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, c.Loc)
		for _, iv := range c.intervals(day) {
			if !t.Before(iv[1]) {
				continue
			}
			if t.Before(iv[0]) {
				t = iv[0]
			}
			avail := iv[1].Sub(t)
			if remaining <= avail {
				return t.Add(remaining)
			}
			remaining -= avail
			t = iv[1]
		}
		t = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, c.Loc)
	}
	return t
}

// Between : durée ouvrée entre a et b.
func (c *Calendar) Between(a, b time.Time) time.Duration {
	if !b.After(a) {
		return 0
	}
	if !c.hasHours() {
		return b.Sub(a)
	}
	a, b = a.In(c.Loc), b.In(c.Loc)
	var total time.Duration
	day := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, c.Loc)
	for i := 0; i < 3700 && day.Before(b); i++ {
		for _, iv := range c.intervals(day) {
			s, e := iv[0], iv[1]
			if s.Before(a) {
				s = a
			}
			if e.After(b) {
				e = b
			}
			if e.After(s) {
				total += e.Sub(s)
			}
		}
		day = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, c.Loc)
	}
	return total
}

// ---------- Chargement ----------

type slaTarget struct {
	Respond, Resolve int // minutes ouvrées
	Cal              *Calendar
}

func (f *feature) loadCalendar(ctx context.Context, id string) (*Calendar, error) {
	var c Calendar
	var tz string
	var hours []byte
	var extra []time.Time
	if err := f.d.DB.QueryRow(ctx, `SELECT id::text, name, timezone, hours, belgian_holidays, extra_holidays FROM sla_calendars WHERE id::text=$1`, id).
		Scan(&c.ID, &c.Name, &tz, &hours, &c.Belgian, &extra); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.Local
	}
	c.Loc = loc
	c.Hours, err = ParseHours(hours)
	if err != nil {
		return nil, err
	}
	c.Extra = map[string]bool{}
	for _, d := range extra {
		c.Extra[d.Format("2006-01-02")] = true
	}
	return &c, nil
}

func (f *feature) target(ctx context.Context, typ string, priority int) (*slaTarget, error) {
	if typ != "incident" && typ != "request" {
		return nil, nil
	}
	var t slaTarget
	var calID *string
	err := f.d.DB.QueryRow(ctx, `SELECT respond_minutes, resolve_minutes, calendar_id::text FROM sla_targets WHERE type=$1 AND priority=$2`, typ, priority).
		Scan(&t.Respond, &t.Resolve, &calID)
	if err != nil {
		return nil, err
	}
	if calID != nil {
		t.Cal, err = f.loadCalendar(ctx, *calID)
		if err != nil {
			return nil, err
		}
	} else {
		t.Cal = &Calendar{Loc: time.Local}
	}
	return &t, nil
}

// computeDues : échéances depuis la création, augmentées du temps passé en attente.
func (f *feature) computeDues(ctx context.Context, typ string, priority int, created time.Time, pausedMinutes int) (respond, resolve *time.Time, err error) {
	t, err := f.target(ctx, typ, priority)
	if err != nil || t == nil {
		return nil, nil, err
	}
	p := time.Duration(pausedMinutes) * time.Minute
	r1 := t.Cal.Add(created, time.Duration(t.Respond)*time.Minute+p)
	r2 := t.Cal.Add(created, time.Duration(t.Resolve)*time.Minute+p)
	return &r1, &r2, nil
}

// pausedBusinessMinutes : temps ouvré écoulé depuis la mise en attente.
func (f *feature) pausedBusinessMinutes(ctx context.Context, typ string, priority int, since time.Time) int {
	t, err := f.target(ctx, typ, priority)
	if err != nil || t == nil {
		return 0
	}
	return int(t.Cal.Between(since, time.Now()).Minutes())
}

// slaState : état SLA affiché.
func slaState(tk *Ticket, warnPct int) string {
	if tk.ResolveDue == nil {
		return "none"
	}
	if tk.ResolveBreached || tk.RespondBreached {
		return "breached"
	}
	switch tk.Status {
	case "resolved", "closed", "rejected", "cancelled":
		return "met"
	}
	if tk.PausedAt != nil {
		return "paused"
	}
	now := time.Now()
	if now.After(*tk.ResolveDue) || (tk.RespondedAt == nil && tk.RespondDue != nil && now.After(*tk.RespondDue)) {
		return "breached"
	}
	total := tk.ResolveDue.Sub(tk.CreatedAt)
	if total > 0 && now.Sub(tk.CreatedAt) >= total*time.Duration(warnPct)/100 {
		return "warning"
	}
	return "ok"
}
