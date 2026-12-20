package studio

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/maxb1906/regie/server/internal/core"
)

func status(err error) int {
	var ae *core.APIError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

func TestOccupant(t *testing.T) {
	slots := []slot{{"nas", 4, 2}, {"switch", 10, 1}}
	for _, c := range []struct {
		u, height int
		taken     bool
	}{
		{4, 1, true}, {5, 1, true}, {3, 2, true}, {3, 4, true}, {1, 12, true}, {10, 1, true},
		{3, 1, false}, {6, 1, false}, {6, 4, false}, {1, 3, false}, {11, 2, false}, // bord à bord
	} {
		if name, taken := occupant(c.u, c.height, slots); taken != c.taken {
			t.Errorf("U%d sur %d U : %v (%s)", c.u, c.height, taken, name)
		}
	}
}

func TestCheckRackFit(t *testing.T) {
	for _, c := range []struct {
		u, height int
		ok        bool
	}{{1, 12, true}, {12, 1, true}, {12, 2, false}, {0, 1, false}, {1, 0, false}, {-1, 3, false}, {13, 1, false}, {math.MaxInt, math.MaxInt, false}} {
		if err := checkRackFit(c.u, c.height, 12); (err == nil) != c.ok || (err != nil && status(err) != 400) {
			t.Errorf("U%d sur %d U : %v", c.u, c.height, err)
		}
	}
}

func TestDecodePlacement(t *testing.T) {
	for body, ok := range map[string]bool{
		`{"placement":null}`:                                           true,
		`{"placement":{"zone":"bench","x":0}}`:                         true,
		`{"placement":{"zone":"rack","rack_id":"r","u":1,"height":1}}`: true,
		`{}`:                                                            false, // ne retire pas par erreur
		`{"placement":{"zone":"plafond","x":0}}`:                        false,
		`{"placement":{"zone":"bench","x":-1}}`:                         false,
		`{"placement":{"zone":"bench","x":1.5}}`:                        false,
		`{"placement":{"zone":"bench","x":99999999999}}`:                false,
		`{"placement":{"zone":"rack","u":1,"height":1}}`:                false,
		`{"placement":{"zone":"rack","rack_id":"r","u":1,"hauteur":1}}`: false,
		`{"placement":"bench"}`:                                         false,
	} {
		p, err := decodePlacement(httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
		if (err == nil) != ok || (err != nil && status(err) != 400) {
			t.Errorf("%s : %+v, %v", body, p, err)
		}
	}
}

func TestCheckPower(t *testing.T) {
	links := []powerLink{{"1", "ups", "prise1", "pdu", "alim1"}, {"2", "pdu", "prise1", "nas", "alim1"}, {"3", "pdu", "prise2", "ups2", "alim1"}}
	for name, c := range map[string]struct {
		add  powerLink
		want string
	}{
		"libre":                    {powerLink{"", "ups", "prise2", "srv", "alim1"}, ""},
		"double alimentation":      {powerLink{"", "ups", "prise2", "nas", "alim2"}, ""},
		"en losange, sans boucle":  {powerLink{"", "ups", "prise2", "ups2", "alim2"}, ""},
		"prise occupée":            {powerLink{"", "pdu", "prise2", "srv", "alim1"}, "déjà utilisée"},
		"entrée déjà alimentée":    {powerLink{"", "ups", "prise2", "nas", "alim1"}, "déjà alimentée"},
		"boucle directe":           {powerLink{"", "pdu", "prise3", "ups", "alim1"}, "Boucle"},
		"boucle à trois appareils": {powerLink{"", "ups2", "prise1", "ups", "alim1"}, "Boucle"},
	} {
		err := checkPower(links, c.add)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s : refusé, %v", name, err)
		case c.want != "" && (err == nil || status(err) != 409 || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s : %v", name, err)
		}
	}
	// Une boucle déjà en base ne bloque pas le calcul.
	loop := []powerLink{{"1", "a", "1", "b", "1"}, {"2", "b", "1", "a", "1"}}
	if err := checkPower(loop, powerLink{"", "c", "1", "a", "2"}); err != nil {
		t.Errorf("boucle existante : %v", err)
	}
}
