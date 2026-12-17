//go:build windows

package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// Script PowerShell unique : matériel, OS, sécurité et administrateurs locaux,
// renvoyés en JSON. Chaque bloc est protégé (try/catch).
const winScript = `$ErrorActionPreference='SilentlyContinue'
$o=@{}
$cs=Get-CimInstance Win32_ComputerSystem
$bios=Get-CimInstance Win32_BIOS
$os=Get-CimInstance Win32_OperatingSystem
$o.manufacturer=$cs.Manufacturer; $o.model=$cs.Model
$o.domain= if ($cs.PartOfDomain) { $cs.Domain } else { '' }
$o.serial=$bios.SerialNumber; $o.bios=$bios.SMBIOSBIOSVersion
$o.caption=$os.Caption; $o.version=$os.Version; $o.build=$os.BuildNumber
$o.install= if ($os.InstallDate) { [int64](([DateTimeOffset]$os.InstallDate).ToUnixTimeSeconds()) } else { 0 }
$cv=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion'
$o.display=$cv.DisplayVersion; $o.ubr=$cv.UBR
$av=@()
try { Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct | ForEach-Object {
  $st=[int]$_.productState; $av+=@{name=$_.displayName; enabled=((($st -shr 12) -band 0xF) -eq 1); up_to_date=((($st -shr 4) -band 0xF) -eq 0)} } } catch {}
if ($av.Count -eq 0) { try { $m=Get-MpComputerStatus; if ($m) { $av+=@{name='Microsoft Defender'; enabled=[bool]$m.AntivirusEnabled; up_to_date=($m.AntivirusSignatureAge -le 3)} } } catch {} }
$o.av=$av
try { $fw=Get-NetFirewallProfile; $o.firewall=(@($fw | Where-Object { -not $_.Enabled }).Count -eq 0) } catch {}
try { $bl=Get-BitLockerVolume -MountPoint $env:SystemDrive; $o.bitlocker=[string]$bl.ProtectionStatus } catch { $o.bitlocker='' }
$au=Get-ItemProperty 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU'
$o.autoupdate= -not ($au -and $au.NoAutoUpdate -eq 1)
$o.reboot=(Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending') -or (Test-Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired')
$adm=@()
try { $adm=@(Get-LocalGroupMember -SID 'S-1-5-32-544' | ForEach-Object { $_.Name }) } catch {
  try { $g=[ADSI]('WinNT://./' + (New-Object Security.Principal.SecurityIdentifier('S-1-5-32-544')).Translate([Security.Principal.NTAccount]).Value.Split('\')[1]); $adm=@($g.Invoke('Members') | ForEach-Object { $_.GetType().InvokeMember('Name','GetProperty',$null,$_,$null) }) } catch {} }
$o.admins=$adm
$o | ConvertTo-Json -Depth 4 -Compress`

type winInfo struct {
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
	Domain       string `json:"domain"`
	Serial       string `json:"serial"`
	BIOS         string `json:"bios"`
	Caption      string `json:"caption"`
	Version      string `json:"version"`
	Build        string `json:"build"`
	Install      int64  `json:"install"`
	Display      string `json:"display"`
	UBR          any    `json:"ubr"`
	AV           []struct {
		Name     string `json:"name"`
		Enabled  bool   `json:"enabled"`
		UpToDate bool   `json:"up_to_date"`
	} `json:"av"`
	Firewall   *bool    `json:"firewall"`
	BitLocker  string   `json:"bitlocker"`
	AutoUpdate bool     `json:"autoupdate"`
	Reboot     bool     `json:"reboot"`
	Admins     []string `json:"admins"`
}

func collectOS(ctx context.Context, inv *proto.Inventory) {
	inv.Software = winSoftware()
	sctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	r, err := platform.PowerShell(sctx, winScript)
	if err != nil {
		return
	}
	var wi winInfo
	out := strings.TrimSpace(r.Output)
	if i := strings.Index(out, "{"); i > 0 {
		out = out[i:]
	}
	if json.Unmarshal([]byte(out), &wi) != nil {
		return
	}
	inv.Domain = wi.Domain
	inv.Hardware.Manufacturer, inv.Hardware.Model = strings.TrimSpace(wi.Manufacturer), strings.TrimSpace(wi.Model)
	inv.Hardware.Serial, inv.Hardware.BIOS = strings.TrimSpace(wi.Serial), wi.BIOS
	if wi.Caption != "" {
		inv.OS.Name = strings.TrimSpace(wi.Caption)
	}
	inv.OS.Version = wi.Display
	if inv.OS.Version == "" {
		inv.OS.Version = wi.Version
	}
	inv.OS.Build = wi.Build
	if ubr, ok := wi.UBR.(float64); ok && wi.Build != "" {
		inv.OS.Build = wi.Build + "." + jsonNum(ubr)
	}
	inv.OS.InstallDate = wi.Install
	for _, a := range wi.AV {
		inv.Security.Antivirus = append(inv.Security.Antivirus, proto.AVProduct{Name: a.Name, Enabled: a.Enabled, UpToDate: a.UpToDate})
	}
	inv.Security.FirewallEnabled = wi.Firewall
	switch wi.BitLocker {
	case "1", "On":
		inv.Security.DiskEncryption = "on"
	case "0", "Off":
		inv.Security.DiskEncryption = "off"
	default:
		inv.Security.DiskEncryption = "unknown"
	}
	inv.Security.AutoUpdate = boolPtr(wi.AutoUpdate)
	inv.Security.PendingReboot = wi.Reboot
	inv.LocalAdmins = wi.Admins
	if strings.Contains(strings.ToLower(wi.Model), "virtual") || strings.Contains(strings.ToLower(wi.Manufacturer), "vmware") ||
		strings.Contains(strings.ToLower(wi.Manufacturer), "qemu") || strings.Contains(strings.ToLower(wi.Model), "kvm") {
		inv.Hardware.IsVirtual = true
	}
}

func jsonNum(f float64) string {
	b, _ := json.Marshal(int64(f))
	return string(b)
}

// winSoftware lit les clés « Uninstall » (64 et 32 bits).
func winSoftware() []proto.Software {
	out := []proto.Software{}
	paths := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	for _, p := range paths {
		k, err := registry.OpenKey(p.root, p.path, registry.ENUMERATE_SUB_KEYS|registry.READ)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		for _, n := range names {
			sk, err := registry.OpenKey(k, n, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			name, _, _ := sk.GetStringValue("DisplayName")
			if name == "" {
				sk.Close()
				continue
			}
			if sys, _, err := sk.GetIntegerValue("SystemComponent"); err == nil && sys == 1 {
				sk.Close()
				continue
			}
			if parent, _, _ := sk.GetStringValue("ParentKeyName"); parent != "" {
				sk.Close()
				continue
			}
			ver, _, _ := sk.GetStringValue("DisplayVersion")
			pub, _, _ := sk.GetStringValue("Publisher")
			src := "registry"
			if _, _, err := sk.GetIntegerValue("WindowsInstaller"); err == nil {
				src = "msi"
			}
			out = append(out, proto.Software{Name: strings.TrimSpace(name), Version: strings.TrimSpace(ver), Publisher: strings.TrimSpace(pub), Source: src})
			sk.Close()
		}
		k.Close()
	}
	return out
}

// InstalledSoftware : logiciels déclarés dans les clés « Uninstall ».
func InstalledSoftware(_ context.Context) []proto.Software { return winSoftware() }
