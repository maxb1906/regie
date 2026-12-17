package agentgw

import (
	"testing"
	"time"
)

// Un site entier derrière une même IP doit pouvoir s'enrôler : seuls les échecs comptent.
func TestRateLimiterCountsOnlyFailures(t *testing.T) {
	l := newRateLimiter(3, time.Minute)
	for i := 0; i < 1000; i++ {
		if l.blocked("10.0.0.1") {
			t.Fatalf("bloqué après %d enrôlements réussis", i)
		}
	}
	for i := 0; i < 3; i++ {
		l.fail("10.0.0.1")
	}
	if !l.blocked("10.0.0.1") {
		t.Fatal("pas bloqué après 3 échecs")
	}
	if l.blocked("10.0.0.2") {
		t.Fatal("une autre IP ne doit pas être bloquée")
	}
}

func TestRateLimiterWindowExpires(t *testing.T) {
	l := newRateLimiter(1, 20*time.Millisecond)
	l.fail("ip")
	if !l.blocked("ip") {
		t.Fatal("pas bloqué")
	}
	time.Sleep(30 * time.Millisecond)
	if l.blocked("ip") {
		t.Fatal("toujours bloqué après la fenêtre")
	}
	if len(l.hits) != 0 {
		t.Fatalf("entrées expirées non purgées : %d", len(l.hits))
	}
}
