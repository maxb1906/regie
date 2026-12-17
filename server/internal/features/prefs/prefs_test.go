package prefs

import "testing"

func TestValidKey(t *testing.T) {
	for k, want := range map[string]bool{
		"machines.columns": true, "a": true, "x-1_y.z": true,
		"": false, "Machines": false, "../etc": false, ".hidden": false, "a b": false,
	} {
		if got := ValidKey(k); got != want {
			t.Errorf("ValidKey(%q) = %v, attendu %v", k, got, want)
		}
	}
}
