package announcements

import (
	"testing"
	"time"
)

func TestActiveWindow(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	h := func(n int) *time.Time { v := now.Add(time.Duration(n) * time.Hour); return &v }
	cases := []struct {
		name    string
		a       Announcement
		state   string
		visible bool
	}{
		{"en cours sans fin", Announcement{Kind: "outage", Published: true, StartsAt: *h(-1)}, "active", true},
		{"en cours avec fin", Announcement{Kind: "info", Published: true, StartsAt: *h(-1), EndsAt: h(1)}, "active", true},
		{"terminée", Announcement{Kind: "outage", Published: true, StartsAt: *h(-3), EndsAt: h(-1)}, "ended", false},
		{"fin à l'instant", Announcement{Kind: "outage", Published: true, StartsAt: *h(-3), EndsAt: h(0)}, "ended", false},
		{"maintenance à venir", Announcement{Kind: "maintenance", Published: true, StartsAt: *h(24), EndsAt: h(26)}, "upcoming", true},
		{"information à venir", Announcement{Kind: "info", Published: true, StartsAt: *h(24)}, "upcoming", false},
		{"brouillon", Announcement{Kind: "outage", Published: false, StartsAt: *h(-1)}, "draft", false},
	}
	for _, c := range cases {
		if s := State(now, c.a); s != c.state {
			t.Errorf("%s : état %q, attendu %q", c.name, s, c.state)
		}
		if v := Visible(now, c.a); v != c.visible {
			t.Errorf("%s : visible %v, attendu %v", c.name, v, c.visible)
		}
	}
}
