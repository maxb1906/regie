//go:build windows

package patch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// API COM Windows Update Agent (WUA).
const wuSearch = `$ErrorActionPreference='Stop'
$session = New-Object -ComObject Microsoft.Update.Session
$session.ClientApplicationID = 'Regie'
$searcher = $session.CreateUpdateSearcher()
$result = $searcher.Search("IsInstalled=0 and IsHidden=0")
`

const wuScan = wuSearch + `
$list = @()
foreach ($u in $result.Updates) {
  $cats = @($u.Categories | ForEach-Object { $_.Name })
  $cat = 'other'
  if ($cats -contains 'Security Updates') { $cat = 'security' }
  elseif ($cats -contains 'Critical Updates') { $cat = 'critical' }
  elseif ($cats -contains 'Drivers') { $cat = 'driver' }
  elseif ($cats -contains 'Feature Packs' -or $cats -contains 'Upgrades' -or $cats -contains 'Updates' -or $cats -contains 'Update Rollups') { $cat = 'feature' }
  $kb = if ($u.KBArticleIDs.Count -gt 0) { 'KB' + $u.KBArticleIDs.Item(0) } else { '' }
  $list += @{ id = $u.Identity.UpdateID; title = $u.Title; kb = $kb; category = $cat; severity = [string]$u.MsrcSeverity; size_bytes = [int64]$u.MaxDownloadSize; reboot_required = ($u.InstallationBehavior.RebootBehavior -ne 0) }
}
$reboot = (New-Object -ComObject Microsoft.Update.SystemInfo).RebootRequired
@{ source = 'windowsupdate'; missing = $list; pending_reboot = [bool]$reboot } | ConvertTo-Json -Depth 4 -Compress
`

const wuInstall = wuSearch + `
$want = $env:REGIE_IDS -split ','
$coll = New-Object -ComObject Microsoft.Update.UpdateColl
foreach ($u in $result.Updates) {
  if ($want -contains $u.Identity.UpdateID) {
    if (-not $u.EulaAccepted) { $u.AcceptEula() }
    [void]$coll.Add($u)
  }
}
$installed = @(); $failed = @(); $reboot = $false
if ($coll.Count -gt 0) {
  Write-Output ("Téléchargement de " + $coll.Count + " mise(s) à jour…")
  $dl = $session.CreateUpdateDownloader(); $dl.Updates = $coll; [void]$dl.Download()
  Write-Output "Installation…"
  $inst = $session.CreateUpdateInstaller(); $inst.Updates = $coll
  $res = $inst.Install()
  $reboot = [bool]$res.RebootRequired
  for ($i = 0; $i -lt $coll.Count; $i++) {
    $r = $res.GetUpdateResult($i)
    $id = $coll.Item($i).Identity.UpdateID
    if ($r.ResultCode -eq 2 -or $r.ResultCode -eq 3) { $installed += $id; Write-Output ("OK  " + $coll.Item($i).Title) }
    else { $failed += $id; Write-Output ("ÉCHEC (" + $r.ResultCode + ")  " + $coll.Item($i).Title) }
  }
}
'@@RESULT@@' + (@{ installed = $installed; failed = $failed; reboot_required = $reboot } | ConvertTo-Json -Compress)
`

// Scan liste les mises à jour manquantes.
func Scan(ctx context.Context) (proto.PatchScanResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	r, err := platform.PowerShellWith(ctx, platform.RunOptions{MaxBytes: 16 << 20}, wuScan)
	if err != nil {
		return proto.PatchScanResult{}, err
	}
	out := strings.TrimSpace(r.Output)
	if r.ExitCode != 0 || !strings.HasPrefix(out, "{") {
		return proto.PatchScanResult{}, errors.New("Windows Update : " + firstLine(out))
	}
	var res proto.PatchScanResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		// ConvertTo-Json renvoie un objet (et non un tableau) s'il n'y a qu'une mise à jour.
		var one struct {
			Source        string          `json:"source"`
			Missing       proto.PatchInfo `json:"missing"`
			PendingReboot bool            `json:"pending_reboot"`
		}
		if err2 := json.Unmarshal([]byte(out), &one); err2 != nil {
			return res, err
		}
		res = proto.PatchScanResult{Source: one.Source, Missing: []proto.PatchInfo{one.Missing}, PendingReboot: one.PendingReboot}
	}
	if res.Missing == nil {
		res.Missing = []proto.PatchInfo{}
	}
	return res, nil
}

// Install installe les mises à jour demandées (identifiants WUA).
func Install(ctx context.Context, req proto.PatchInstallRequest, logf func(string, ...any)) (proto.PatchInstallResult, error) {
	for _, id := range req.IDs {
		if !safePkg.MatchString(id) {
			return proto.PatchInstallResult{}, errors.New("identifiant de mise à jour invalide")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Hour)
	defer cancel()
	r, err := platform.PowerShellWith(ctx, platform.RunOptions{Env: []string{"REGIE_IDS=" + strings.Join(req.IDs, ",")},
		OnOutput: func(s string) {
			if !strings.Contains(s, "@@RESULT@@") {
				logf("%s", strings.TrimSpace(s))
			}
		}}, wuInstall)
	if err != nil {
		return proto.PatchInstallResult{}, err
	}
	i := strings.LastIndex(r.Output, "@@RESULT@@")
	if i < 0 {
		return proto.PatchInstallResult{}, errors.New("Windows Update : " + firstLine(r.Output))
	}
	var res proto.PatchInstallResult
	err = json.Unmarshal([]byte(strings.TrimSpace(r.Output[i+len("@@RESULT@@"):])), &res)
	return res, err
}

func firstLine(s string) string {
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			if len(l) > 300 {
				l = l[:300]
			}
			return l
		}
	}
	return "erreur inconnue"
}
