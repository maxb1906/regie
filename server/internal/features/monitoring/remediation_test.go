package monitoring

import "testing"

func TestRemediationCap(t *testing.T) {
	cases := []struct {
		runs, max int
		ok        bool
	}{
		{0, 1, true}, {1, 1, false}, {2, 3, true}, {3, 3, false},
		{0, 0, true}, {1, 0, false}, // 0 → 1 par défaut
		{5, 9, false}, {4, 9, true}, // plafonné à 5
	}
	for _, c := range cases {
		if got := RemediationAllowed(c.runs, c.max); got != c.ok {
			t.Errorf("RemediationAllowed(%d, %d) = %v", c.runs, c.max, got)
		}
	}
}

func TestExcerpt(t *testing.T) {
	if Excerpt("  court  ", 10) != "court" {
		t.Fatal("texte court")
	}
	if got := Excerpt("abcdéfghij", 4); got != "…ghij" {
		t.Fatalf("extrait : %q", got)
	}
}
