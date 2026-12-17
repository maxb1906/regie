//go:build darwin

package diskkeys

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// La clé personnelle FileVault n'est connue qu'à l'activation : fdesetup
// l'écrit dans un plist (activation différée à la prochaine ouverture de
// session). L'agent la lit, l'envoie, puis efface le fichier.

var dataDir string

func plistPath(dir string) string { return filepath.Join(dir, "filevault-deferred.plist") }

func pendingFileVault(dir string) bool {
	dataDir = dir
	_, err := os.Stat(filepath.Join(dir, "filevault-pending"))
	return err == nil
}

func collect(ctx context.Context) proto.DiskKeysReport {
	rep := proto.DiskKeysReport{OS: "darwin", Supported: true, Volumes: []proto.DiskVolume{}}
	res, err := platform.Run(ctx, "/usr/bin/fdesetup", "status")
	if err != nil {
		rep.Error = "fdesetup indisponible"
		return rep
	}
	status, prot := ParseFdesetupStatus(res.Output)
	v := proto.DiskVolume{Mount: "/", Kind: "OperatingSystem", Status: status, Method: "XTS-AES-128", Protection: prot}
	if dataDir != "" {
		if b, err := os.ReadFile(plistPath(dataDir)); err == nil {
			if k := ParseFileVaultPlist(b); k != "" {
				v.Keys = []proto.RecoveryKey{{ID: "personal", Password: k}}
				// Le serveur accuse réception en enregistrant le rapport ; le fichier
				// est effacé au rapport suivant, une fois la clé déjà transmise.
				if _, err := os.Stat(filepath.Join(dataDir, "filevault-sent")); err == nil {
					_ = os.Remove(plistPath(dataDir))
					_ = os.Remove(filepath.Join(dataDir, "filevault-pending"))
					_ = os.Remove(filepath.Join(dataDir, "filevault-sent"))
				} else {
					_ = os.WriteFile(filepath.Join(dataDir, "filevault-sent"), nil, 0o600)
				}
			}
		}
	}
	rep.Volumes = []proto.DiskVolume{v}
	return rep
}

func enable(ctx context.Context, dir string) (string, error) {
	dataDir = dir
	res, err := platform.Run(ctx, "/usr/bin/fdesetup", "status")
	if err == nil {
		if st, _ := ParseFdesetupStatus(res.Output); st == "On" || st == "EncryptionInProgress" {
			return "FileVault est déjà activé : sa clé personnelle n'est récupérable qu'en la régénérant (fdesetup changerecovery).", nil
		}
	}
	res, err = platform.Run(ctx, "/usr/bin/fdesetup", "enable", "-defer", plistPath(dir), "-forceatlogin", "0", "-dontaskatlogout")
	out := recoveryInText.ReplaceAllString(strings.TrimSpace(res.Output), "••••••")
	if err != nil || res.ExitCode != 0 {
		return out, fmt.Errorf("activation de FileVault impossible")
	}
	_ = os.WriteFile(filepath.Join(dir, "filevault-pending"), nil, 0o600)
	return "Activation de FileVault programmée : elle aura lieu à la prochaine ouverture de session, puis la clé sera envoyée au serveur.", nil
}
