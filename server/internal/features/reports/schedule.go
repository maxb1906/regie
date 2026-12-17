package reports

import "time"

// Schedule : planification d'un rapport.
type Schedule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	GroupID    *string    `json:"group_id"`
	GroupName  string     `json:"group_name"`
	Frequency  string     `json:"frequency"` // daily | weekly | monthly
	Weekday    int        `json:"weekday"`   // 0 = dimanche
	Monthday   int        `json:"monthday"`  // 1..31
	Hour       int        `json:"hour"`
	Recipients []string   `json:"recipients"`
	Enabled    bool       `json:"enabled"`
	NextRunAt  time.Time  `json:"next_run_at"`
	LastRunAt  *time.Time `json:"last_run_at"`
	LastError  string     `json:"last_error"`
	CreatedBy  string     `json:"created_by"`
}

func daysIn(y int, m time.Month, loc *time.Location) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, loc).Day()
}

// NextRun : prochaine exécution strictement après « after », à l'heure pleine
// demandée dans le fuseau loc. Un jour du mois absent (31 en février) est
// ramené au dernier jour du mois.
func NextRun(s Schedule, after time.Time, loc *time.Location) time.Time {
	a := after.In(loc)
	hour := min(max(s.Hour, 0), 23)
	switch s.Frequency {
	case "weekly":
		wd := ((s.Weekday % 7) + 7) % 7
		for i := 0; i <= 7; i++ {
			d := time.Date(a.Year(), a.Month(), a.Day()+i, hour, 0, 0, 0, loc)
			if int(d.Weekday()) == wd && d.After(after) {
				return d
			}
		}
	case "monthly":
		md := min(max(s.Monthday, 1), 31)
		for i := 0; i <= 2; i++ {
			y, m := a.Year(), a.Month()+time.Month(i)
			first := time.Date(y, m, 1, 0, 0, 0, 0, loc)
			day := min(md, daysIn(first.Year(), first.Month(), loc))
			d := time.Date(first.Year(), first.Month(), day, hour, 0, 0, 0, loc)
			if d.After(after) {
				return d
			}
		}
	default: // daily
		for i := 0; i <= 1; i++ {
			d := time.Date(a.Year(), a.Month(), a.Day()+i, hour, 0, 0, 0, loc)
			if d.After(after) {
				return d
			}
		}
	}
	return after.Add(24 * time.Hour)
}

// Period : période couverte par un rapport généré à « at » (SLA) : la veille,
// les 7 derniers jours ou le mois écoulé selon la fréquence ; 30 jours pour un
// rapport à la demande.
func Period(frequency string, at time.Time) (time.Time, time.Time) {
	switch frequency {
	case "daily":
		return at.AddDate(0, 0, -1), at
	case "weekly":
		return at.AddDate(0, 0, -7), at
	case "monthly":
		return at.AddDate(0, -1, 0), at
	}
	return at.AddDate(0, 0, -30), at
}
