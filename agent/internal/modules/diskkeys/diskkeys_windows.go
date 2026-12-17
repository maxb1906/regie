//go:build windows

package diskkeys

import (
	"context"
	"fmt"
	"strings"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

const collectScript = `$ErrorActionPreference = 'Stop'
$v = @(Get-BitLockerVolume | ForEach-Object {
  [pscustomobject]@{
    MountPoint = "$($_.MountPoint)"; VolumeType = "$($_.VolumeType)"; VolumeStatus = "$($_.VolumeStatus)"
    EncryptionMethod = "$($_.EncryptionMethod)"; ProtectionStatus = "$($_.ProtectionStatus)"
    EncryptionPercentage = [double]$_.EncryptionPercentage
    KeyProtector = @($_.KeyProtector | Where-Object { "$($_.KeyProtectorType)" -eq 'RecoveryPassword' } |
      ForEach-Object { [pscustomobject]@{ KeyProtectorId = "$($_.KeyProtectorId)"; RecoveryPassword = "$($_.RecoveryPassword)" } })
  }
})
ConvertTo-Json -InputObject $v -Depth 4 -Compress`

func collect(ctx context.Context) proto.DiskKeysReport {
	rep := proto.DiskKeysReport{OS: "windows", Supported: true, Volumes: []proto.DiskVolume{}}
	res, err := platform.PowerShell(ctx, collectScript)
	if err != nil || res.ExitCode != 0 {
		rep.Error = "Get-BitLockerVolume : " + firstLine(res.Output)
		if strings.Contains(res.Output, "CommandNotFoundException") || strings.Contains(res.Output, "n'est pas reconnu") {
			rep.Supported = false
			rep.Error = ""
		}
		return rep
	}
	vols, err := ParseBitLocker([]byte(strings.TrimSpace(res.Output)))
	if err != nil {
		rep.Error = err.Error()
		return rep
	}
	rep.Volumes = vols
	return rep
}

// Activation : TPM + mot de passe de récupération, XTS-AES 256, espace utilisé seulement.
const enableScript = `$ErrorActionPreference = 'Stop'
$tpm = Get-Tpm
if (-not $tpm.TpmPresent) { throw 'Aucune puce TPM sur ce poste.' }
if (-not $tpm.TpmReady) { throw 'La puce TPM n''est pas prête (à initialiser dans le BIOS ou tpm.msc).' }
$m = $env:SystemDrive
$v = Get-BitLockerVolume -MountPoint $m
if ("$($v.VolumeStatus)" -eq 'FullyDecrypted') {
  Enable-BitLocker -MountPoint $m -EncryptionMethod XtsAes256 -UsedSpaceOnly -TpmProtector -SkipHardwareTest | Out-Null
  'Chiffrement de ' + $m + ' lancé (XTS-AES 256, TPM).'
} else {
  'Le volume ' + $m + ' est déjà chiffré ou en cours (' + $v.VolumeStatus + ').'
}
$v = Get-BitLockerVolume -MountPoint $m
if (-not ($v.KeyProtector | Where-Object { "$($_.KeyProtectorType)" -eq 'RecoveryPassword' })) {
  Add-BitLockerKeyProtector -MountPoint $m -RecoveryPasswordProtector | Out-Null
  'Mot de passe de récupération créé et envoyé au serveur.'
}`

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return recoveryInText.ReplaceAllString(l, "••••••")
		}
	}
	return "erreur inconnue"
}

func enable(ctx context.Context, _ string) (string, error) {
	res, err := platform.PowerShell(ctx, enableScript)
	out := strings.TrimSpace(res.Output)
	// Ne jamais renvoyer un mot de passe de récupération dans la sortie du job.
	out = recoveryInText.ReplaceAllString(out, "••••••")
	if err != nil {
		return out, err
	}
	if res.ExitCode != 0 {
		return out, fmt.Errorf("activation de BitLocker impossible")
	}
	return out, nil
}

func pendingFileVault(string) bool { return false }
