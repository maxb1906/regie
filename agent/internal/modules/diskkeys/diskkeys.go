// Package diskkeys (1.5) : séquestre des clés de récupération BitLocker
// (Windows) et FileVault (macOS), et activation du chiffrement à distance.
// Les clés partent au serveur dans un rapport quotidien (et après chaque
// activation) ; elles ne sont jamais écrites dans les journaux ni dans la
// sortie des jobs.
package diskkeys

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleDiskKeys, handle)
	modules.RegisterTask(proto.ModuleDiskKeys, task)
}

func handle(j *modules.Job, action string, _ json.RawMessage) (modules.Result, error) {
	switch action {
	case proto.DiskKeysCollect:
		rep := collect(j)
		if err := j.Env.Report(proto.ReportDiskKeys, rep); err != nil {
			return modules.Result{}, err
		}
		return modules.Result{Output: summary(rep)}, nil
	case proto.DiskKeysEnable:
		msg, err := enable(j, j.Env.DataDir())
		if err != nil {
			return modules.Result{Output: msg, Failed: true}, nil
		}
		rep := collect(j)
		_ = j.Env.Report(proto.ReportDiskKeys, rep)
		return modules.Result{Output: msg + "\n" + summary(rep)}, nil
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

// recoveryInText : mot de passe de récupération BitLocker dans un texte (masqué).
var recoveryInText = regexp.MustCompile(`\d{6}(-\d{6}){7}`)

// summary : résumé sans aucune clé.
func summary(r proto.DiskKeysReport) string {
	if r.Error != "" {
		return "Erreur : " + r.Error
	}
	if !r.Supported {
		return "Chiffrement de disque non pris en charge sur ce système."
	}
	return summaryOf(r.Volumes)
}

func summaryOf(vols []proto.DiskVolume) string {
	var b strings.Builder
	for _, v := range vols {
		fmt.Fprintf(&b, "%s : %s (%s), protection %s, %d clé(s) de récupération\n", v.Mount, v.Status, v.Method, v.Protection, len(v.Keys))
	}
	return strings.TrimSpace(b.String())
}

func task(ctx context.Context, env modules.Env) {
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		rep := collect(ctx)
		every := 24 * time.Hour
		if pendingFileVault(env.DataDir()) {
			every = 15 * time.Minute // clé FileVault attendue après la prochaine ouverture de session
		}
		if env.Report(proto.ReportDiskKeys, rep) != nil {
			every = 30 * time.Minute
		}
		timer.Reset(every)
	}
}

// ---------- Analyse des sorties (testée sur toutes les plateformes) ----------

type psVolume struct {
	MountPoint           string          `json:"MountPoint"`
	VolumeType           string          `json:"VolumeType"`
	VolumeStatus         string          `json:"VolumeStatus"`
	EncryptionMethod     string          `json:"EncryptionMethod"`
	ProtectionStatus     string          `json:"ProtectionStatus"`
	EncryptionPercentage float64         `json:"EncryptionPercentage"`
	KeyProtector         json.RawMessage `json:"KeyProtector"`
}

type psProtector struct {
	KeyProtectorId   string `json:"KeyProtectorId"`
	RecoveryPassword string `json:"RecoveryPassword"`
}

// oneOrMany : ConvertTo-Json écrit un objet seul au lieu d'un tableau d'un élément.
func oneOrMany[T any](raw json.RawMessage) ([]T, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, nil
	}
	if strings.HasPrefix(s, "[") {
		var out []T
		err := json.Unmarshal(raw, &out)
		return out, err
	}
	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []T{one}, nil
}

var recoveryPassword = regexp.MustCompile(`^\d{6}(-\d{6}){7}$`)

// ParseBitLocker lit la sortie JSON du script de collecte (Get-BitLockerVolume).
func ParseBitLocker(out []byte) ([]proto.DiskVolume, error) {
	vols, err := oneOrMany[psVolume](out)
	if err != nil {
		return nil, fmt.Errorf("sortie BitLocker illisible : %w", err)
	}
	res := []proto.DiskVolume{}
	for _, v := range vols {
		dv := proto.DiskVolume{Mount: v.MountPoint, Kind: v.VolumeType, Status: v.VolumeStatus, Method: v.EncryptionMethod,
			Protection: v.ProtectionStatus, Percent: v.EncryptionPercentage}
		kps, err := oneOrMany[psProtector](v.KeyProtector)
		if err != nil {
			return nil, fmt.Errorf("protecteurs de %s illisibles : %w", v.MountPoint, err)
		}
		for _, k := range kps {
			if recoveryPassword.MatchString(k.RecoveryPassword) {
				dv.Keys = append(dv.Keys, proto.RecoveryKey{ID: strings.Trim(k.KeyProtectorId, "{}"), Password: k.RecoveryPassword})
			}
		}
		res = append(res, dv)
	}
	return res, nil
}

var plistRecovery = regexp.MustCompile(`<key>RecoveryKey</key>\s*<string>([A-Z0-9\-]+)</string>`)

// ParseFileVaultPlist extrait la clé personnelle du fichier écrit par fdesetup.
func ParseFileVaultPlist(b []byte) string {
	if m := plistRecovery.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// ParseFdesetupStatus : « FileVault is On. » / « FileVault is Off. » / déchiffrement, chiffrement en cours…
func ParseFdesetupStatus(out string) (status, protection string) {
	first := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	switch {
	case strings.HasPrefix(first, "FileVault is On"):
		status, protection = "On", "On"
	case strings.Contains(out, "Deferred enablement appears to be active"):
		status, protection = "Deferred", "Off"
	case strings.HasPrefix(first, "FileVault is Off"):
		status, protection = "Off", "Off"
	default:
		status, protection = first, "Off"
	}
	if strings.Contains(out, "Encryption in progress") {
		status = "EncryptionInProgress"
	}
	return
}
