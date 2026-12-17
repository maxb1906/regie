package reports

import (
	"testing"
	"time"
)

func TestNextRun(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Brussels")
	if err != nil {
		t.Skip("fuseau horaire absent : ", err)
	}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct {
		name  string
		s     Schedule
		after string
		want  string
	}{
		{"quotidien, plus tard dans la journée", Schedule{Frequency: "daily", Hour: 7}, "2026-12-17 06:00", "2026-12-17 07:00"},
		{"quotidien, heure passée", Schedule{Frequency: "daily", Hour: 7}, "2026-12-17 07:00", "2026-12-18 07:00"},
		{"hebdomadaire lundi depuis un jeudi", Schedule{Frequency: "weekly", Weekday: 1, Hour: 8}, "2026-12-17 10:00", "2026-12-21 08:00"},
		{"hebdomadaire dimanche", Schedule{Frequency: "weekly", Weekday: 0, Hour: 22}, "2026-12-20 21:00", "2026-12-20 22:00"},
		{"mensuel le 31 en février", Schedule{Frequency: "monthly", Monthday: 31, Hour: 6}, "2027-02-01 00:00", "2027-02-28 06:00"},
		{"mensuel le 31, mois suivant", Schedule{Frequency: "monthly", Monthday: 31, Hour: 6}, "2027-02-28 06:00", "2027-03-31 06:00"},
		{"mensuel le 1er, fin d'année", Schedule{Frequency: "monthly", Monthday: 1, Hour: 7}, "2026-12-17 08:00", "2027-01-01 07:00"},
		{"passage à l'heure d'été", Schedule{Frequency: "daily", Hour: 2}, "2027-03-27 03:00", "2027-03-28 03:00"},
	}
	for _, c := range cases {
		got := NextRun(c.s, at(c.after), loc)
		want := at(c.want)
		if !got.Equal(want) {
			t.Errorf("%s : %s, attendu %s", c.name, got.Format("2006-01-02 15:04 MST"), want.Format("2006-01-02 15:04 MST"))
		}
	}
}
