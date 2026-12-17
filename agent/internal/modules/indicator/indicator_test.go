package indicator

import "testing"

func TestIsCMCommandLine(t *testing.T) {
	for cmd, want := range map[string]bool{
		`"C:\Program Files\RustDesk\rustdesk.exe" --cm`:       true,
		`"C:\Program Files\RustDesk\rustdesk.exe" --cm-no-ui`: true,
		`"C:\Program Files\RustDesk\rustdesk.exe" --service`:  false,
		`"C:\Program Files\RustDesk\rustdesk.exe" --tray`:     false,
		`"C:\Program Files\RustDesk\rustdesk.exe" --server`:   false,
		`"C:\Users\x\--cm\rustdesk.exe"`:                      false,
	} {
		if got := IsCMCommandLine(cmd); got != want {
			t.Errorf("%s → %v", cmd, got)
		}
	}
}
