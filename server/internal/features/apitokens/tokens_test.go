package apitokens

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

func TestTokenFormat(t *testing.T) {
	tok, hash := NewToken()
	if !strings.HasPrefix(tok, "rg_") || len(tok) != 43 || !ValidFormat(tok) {
		t.Fatalf("jeton mal formé : %q", tok)
	}
	if len(hash) != 64 || strings.Contains(hash, tok) {
		t.Fatalf("hachage : %q", hash)
	}
	tok2, _ := NewToken()
	if tok == tok2 {
		t.Fatal("deux jetons identiques")
	}
	for _, bad := range []string{"", "rg_", "rg_court", "xx_" + tok[3:], tok + "a", "rg_" + strings.Repeat("é", 40)} {
		if ValidFormat(bad) {
			t.Errorf("accepté à tort : %q", bad)
		}
	}
}

func TestScopesIntersect(t *testing.T) {
	owner := []string{"machines.read", "tickets.read", "tickets.write"}
	got := Intersect(owner, []string{"tickets.read", "settings.admin", "tickets.read"})
	if !slices.Equal(got, []string{"tickets.read"}) {
		t.Fatalf("intersection : %v", got)
	}
	if got := Intersect([]string{"*"}, []string{"machines.read"}); !slices.Equal(got, []string{"machines.read"}) {
		t.Fatalf("administrateur limité aux portées : %v", got)
	}
	if got := Intersect(owner, []string{"*"}); !slices.Equal(got, owner) {
		t.Fatalf("« * » = droits du propriétaire : %v", got)
	}
	if got := Intersect([]string{"machines.read"}, []string{"tickets.read"}); len(got) != 0 {
		t.Fatalf("droit retiré au propriétaire : %v", got)
	}
}

func TestSign(t *testing.T) {
	secret, body := []byte("whsec_test"), []byte(`{"event":"ticket.created"}`)
	m := hmac.New(sha256.New, secret)
	m.Write(body)
	want := "sha256=" + hex.EncodeToString(m.Sum(nil))
	if got := Sign(secret, body); got != want {
		t.Fatalf("Sign = %s, attendu %s", got, want)
	}
	if Sign([]byte("autre"), body) == want {
		t.Fatal("la signature doit dépendre du secret")
	}
}
