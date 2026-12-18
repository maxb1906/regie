package ticketconfig

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- Calendriers ouvrés ----------

type span struct{ from, to int } // minutes depuis minuit

// Calendar : heures ouvrées par jour de semaine, jours fériés belges et jours
// chômés supplémentaires. Sert au calcul des échéances SLA.
type Calendar struct {
	Key     string
	Loc     *time.Location
	Hours   map[time.Weekday][]span
	Belgian bool
	Extra   map[string]bool // AAAA-MM-JJ, fermés
	Worked  map[string]bool // AAAA-MM-JJ, fériés travaillés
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

var holidayCache sync.Map // année → map[string]string

func isBelgianHoliday(t time.Time) bool {
	h, ok := holidayCache.Load(t.Year())
	if !ok {
		h, _ = holidayCache.LoadOrStore(t.Year(), BelgianHolidays(t.Year()))
	}
	_, found := h.(map[string]string)[t.Format("2006-01-02")]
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
func ParseHours(in map[string][][2]string) (map[time.Weekday][]span, error) {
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
	for d := range out {
		slices.SortFunc(out[d], func(a, b span) int { return a.from - b.from })
		for i := 1; i < len(out[d]); i++ {
			if out[d][i].from < out[d][i-1].to {
				return nil, fmt.Errorf("plages qui se chevauchent le même jour")
			}
		}
	}
	return out, nil
}

// Build compile un calendrier.
func (d *CalendarDef) Build() (*Calendar, error) {
	tz := d.Timezone
	if tz == "" {
		tz = "Europe/Brussels"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("fuseau horaire inconnu : « %s »", tz)
	}
	hours, err := ParseHours(d.Hours)
	if err != nil {
		return nil, err
	}
	days := func(l []string) (map[string]bool, error) {
		m := map[string]bool{}
		for _, s := range l {
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return nil, fmt.Errorf("date invalide : « %s »", s)
			}
			m[s] = true
		}
		return m, nil
	}
	extra, err := days(d.Extra)
	if err != nil {
		return nil, err
	}
	worked, err := days(d.Worked)
	if err != nil {
		return nil, err
	}
	return &Calendar{Key: d.Key, Loc: loc, Hours: hours, Belgian: d.Belgian, Extra: extra, Worked: worked}, nil
}

func (c *Calendar) closed(day time.Time) bool {
	k := day.Format("2006-01-02")
	if c.Extra[k] {
		return true
	}
	return c.Belgian && !c.Worked[k] && isBelgianHoliday(day)
}

// intervals : plages ouvrées d'un jour (début de journée dans le fuseau du calendrier).
func (c *Calendar) intervals(day time.Time) [][2]time.Time {
	if c.closed(day) {
		return nil
	}
	var out [][2]time.Time
	for _, sp := range c.Hours[day.Weekday()] {
		s := time.Date(day.Year(), day.Month(), day.Day(), sp.from/60, sp.from%60, 0, 0, c.Loc)
		var e time.Time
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
