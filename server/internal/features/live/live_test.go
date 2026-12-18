package live

import "testing"

func TestTopic(t *testing.T) {
	cases := map[string]string{"ticket.created": "tickets", "ticket.commented": "tickets", "ci.deleted": "cmdb", "alert.note": "alerts"}
	for ev, want := range cases {
		got, _, ok := Topic(ev)
		if !ok || got != want {
			t.Errorf("%s : %q %v, attendu %q", ev, got, ok, want)
		}
	}
	if _, _, ok := Topic("diag.test"); ok {
		t.Error("diag.test ne doit pas être diffusé")
	}
}
