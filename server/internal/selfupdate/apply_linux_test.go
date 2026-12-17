//go:build linux

package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Parcours complet du service de mise à jour, avec un install.sh factice :
// succès, puis échec avec remise en place de l'ancien binaire.
func TestApplyInstallAndRollback(t *testing.T) {
	pkg := "regie-1.2.0-linux-" + runtime.GOARCH
	files := map[string]string{
		pkg + "/bin/regie-server": "#!/bin/sh\necho 1.2.0\n",
		pkg + "/install.sh": "#!/bin/bash\n[ \"$1\" = --upgrade ] || exit 9\necho \"installé depuis $(pwd)\" > \"$MARKER\"\n" +
			"if [ \"${FAIL:-0}\" = 1 ]; then echo nouveau > \"$BIN\"; echo 'le service ne répond pas' >&2; exit 1; fi\n",
	}
	run := func(fail bool) (error, *Status, string) {
		updates := t.TempDir()
		vdir := filepath.Join(updates, "1.2.0")
		_ = os.MkdirAll(vdir, 0o755)
		release(t, vdir, "1.2.0", files)
		bin := filepath.Join(t.TempDir(), "regie-server")
		_ = os.WriteFile(bin, []byte("ancien"), 0o755)
		marker := filepath.Join(t.TempDir(), "marker")
		t.Setenv("MARKER", marker)
		t.Setenv("BIN", bin)
		if fail {
			t.Setenv("FAIL", "1")
		} else {
			t.Setenv("FAIL", "0")
		}
		_ = WriteJSON(filepath.Join(updates, RequestFile), Request{Version: "1.2.0", Arch: runtime.GOARCH, RequestedAt: time.Now()}, 0o644)
		err := Apply(context.Background(), ApplyOptions{UpdatesDir: updates, Current: "1.1.0", BinPath: bin, WorkParent: t.TempDir()})
		if _, e := os.Stat(marker); e != nil {
			t.Fatalf("install.sh n'a pas été lancé : %v (err=%v)", e, err)
		}
		if _, e := os.Stat(filepath.Join(vdir, "install.log")); e != nil {
			t.Error("journal de l'installeur absent")
		}
		b, _ := os.ReadFile(bin)
		return err, ReadStatus(updates), string(b)
	}

	err, st, _ := run(false)
	if err != nil || st == nil || st.State != "done" || st.From != "1.1.0" || st.FinishedAt == nil {
		t.Fatalf("mise à jour réussie mal rapportée : err=%v statut=%+v", err, st)
	}

	err, st, binContent := run(true)
	if err == nil || st.State != "failed" {
		t.Fatalf("échec de l'installeur non rapporté : %+v", st)
	}
	if binContent != "ancien" {
		t.Fatalf("ancien binaire non remis en place : %q", binContent)
	}
	if !strings.Contains(st.Log, "le service ne répond pas") {
		t.Errorf("fin du journal absente du statut : %q", st.Log)
	}
}
