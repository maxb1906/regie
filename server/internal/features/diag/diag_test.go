package diag

import (
	"strings"
	"testing"
)

func TestHost(t *testing.T) {
	for in, want := range map[string]string{"rd.example.be": "rd.example.be", "rd.example.be:21116": "rd.example.be", " 10.0.0.5 ": "10.0.0.5", "[2001:db8::1]:21116": "2001:db8::1", "": ""} {
		if got := Host(in); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}

func TestWindowsScriptReadOnly(t *testing.T) {
	low := strings.ToLower(WindowsScript)
	for _, verb := range []string{"install-", " install ", " upgrade", "uninstall", "remove-", "set-", "enable-", "disable-", "stop-", "restart-", "start-", "suspend-"} {
		if strings.Contains(low, verb) {
			t.Errorf("le script de diagnostic contient %q : il doit rester en lecture seule", verb)
		}
	}
}
