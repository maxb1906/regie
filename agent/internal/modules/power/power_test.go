package power

import (
	"slices"
	"testing"

	"github.com/maxb1906/regie/proto"
)

func TestCommand(t *testing.T) {
	name, args, err := Command("windows", proto.PowerReboot, proto.PowerRequest{DelaySeconds: 120, Message: "Mise à jour\r\n; del *"})
	if err != nil || name != "shutdown.exe" || !slices.Equal(args, []string{"/r", "/t", "120", "/d", "p:0:0", "/c", "Mise à jour  ; del *"}) {
		t.Fatalf("%s %q %v", name, args, err)
	}
	_, args, _ = Command("linux", proto.PowerShutdown, proto.PowerRequest{DelaySeconds: 61})
	if !slices.Equal(args, []string{"-h", "+2"}) {
		t.Fatalf("linux : %q", args)
	}
	_, args, _ = Command("darwin", proto.PowerReboot, proto.PowerRequest{Message: "x"})
	if !slices.Equal(args, []string{"-r", "now"}) {
		t.Fatalf("macOS : %q", args)
	}
	if _, _, err := Command("windows", proto.PowerReboot, proto.PowerRequest{DelaySeconds: 4000}); err == nil {
		t.Fatal("délai hors limites accepté")
	}
}
