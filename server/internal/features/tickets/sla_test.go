package tickets

import (
	"testing"
	"time"
)

func brussels(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		t.Skip("fuseau Europe/Brussels indisponible")
	}
	return loc
}

func officeCal(t *testing.T) *Calendar {
	h, err := ParseHours([]byte(`{"1":[["08:30","12:30"],["13:30","17:00"]],"2":[["08:30","12:30"],["13:30","17:00"]],"3":[["08:30","12:30"],["13:30","17:00"]],"4":[["08:30","12:30"],["13:30","17:00"]],"5":[["08:30","12:30"],["13:30","17:00"]]}`))
	if err != nil {
		t.Fatal(err)
	}
	return &Calendar{Loc: brussels(t), Hours: h, Belgian: true, Extra: map[string]bool{}}
}

func TestEaster(t *testing.T) {
	for y, want := range map[int]string{2024: "2024-03-31", 2026: "2026-04-05", 2027: "2027-03-28", 2038: "2038-04-25"} {
		if got := Easter(y).Format("2006-01-02"); got != want {
			t.Errorf("Pâques %d = %s, attendu %s", y, got, want)
		}
	}
	h := BelgianHolidays(2026)
	for _, d := range []string{"2026-04-06", "2026-05-14", "2026-05-25", "2026-07-21", "2026-11-11"} {
		if _, ok := h[d]; !ok {
			t.Errorf("%s devrait être férié", d)
		}
	}
	if len(h) != 10 {
		t.Errorf("%d jours fériés, attendu 10", len(h))
	}
}

func TestAddBusiness(t *testing.T) {
	c := officeCal(t)
	loc := c.Loc
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		start string
		min   int
		want  string
	}{
		{"2026-12-14 09:00", 60, "2026-12-14 10:00"},  // lundi
		{"2026-12-14 12:00", 60, "2026-12-14 14:00"},  // pause de midi
		{"2026-12-14 07:00", 30, "2026-12-14 09:00"},  // avant l'ouverture
		{"2026-12-18 16:30", 60, "2026-12-21 09:00"},  // vendredi → lundi
		{"2026-12-24 16:00", 120, "2026-12-28 09:30"}, // Noël (vendredi 25) chômé
		{"2026-12-14 09:00", 450, "2026-12-15 09:00"}, // une journée ouvrée = 7 h 30
	}
	for _, tc := range cases {
		got := c.Add(at(tc.start), time.Duration(tc.min)*time.Minute)
		if got.Format("2006-01-02 15:04") != tc.want {
			t.Errorf("Add(%s, %d min) = %s, attendu %s", tc.start, tc.min, got.Format("2006-01-02 15:04"), tc.want)
		}
	}
	if d := c.Between(at("2026-12-18 16:00"), at("2026-12-21 10:00")); d != 2*time.Hour+30*time.Minute {
		t.Errorf("Between = %s, attendu 2h30", d)
	}
}

func TestCalendar247(t *testing.T) {
	h, _ := ParseHours([]byte(`{"0":[["00:00","24:00"]],"1":[["00:00","24:00"]],"2":[["00:00","24:00"]],"3":[["00:00","24:00"]],"4":[["00:00","24:00"]],"5":[["00:00","24:00"]],"6":[["00:00","24:00"]]}`))
	c := &Calendar{Loc: brussels(t), Hours: h, Extra: map[string]bool{}}
	start := time.Date(2026, 12, 24, 23, 0, 0, 0, c.Loc)
	if got := c.Add(start, 4*time.Hour); !got.Equal(start.Add(4 * time.Hour)) {
		t.Errorf("24/7 : %s", got)
	}
}

func TestPriorityMatrix(t *testing.T) {
	m := defaultSettings().Matrix
	if p := priorityFrom(m, 1, 1); p != 1 {
		t.Errorf("impact élevé × urgence haute = P%d", p)
	}
	if p := priorityFrom(m, 3, 3); p != 4 {
		t.Errorf("impact faible × urgence basse = P%d", p)
	}
	if p := priorityFrom(m, 9, 0); p != 3 {
		t.Errorf("valeurs hors bornes = P%d", p)
	}
}
