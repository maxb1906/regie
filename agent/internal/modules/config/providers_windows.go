//go:build windows

package config

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

// Sous Windows, chaque provider est un script PowerShell paramétré par
// variables d'environnement : REGIE_PARAMS (JSON) et REGIE_APPLY (0/1).
// Aucune valeur n'est concaténée dans le script (pas d'injection).
// Le script renvoie {"compliant":bool,"current":…} en JSON.

const psPrelude = `$ErrorActionPreference='Stop'
$p = $env:REGIE_PARAMS | ConvertFrom-Json
$apply = $env:REGIE_APPLY -eq '1'
$ensure = if ($p.PSObject.Properties['ensure'] -and $p.ensure) { $p.ensure.ToLower() } else { 'present' }
function Out-Result($ok, $cur) { @{compliant=[bool]$ok; current=$cur} | ConvertTo-Json -Compress -Depth 5 }
`

type psProvider struct{ script string }

func (p psProvider) run(ctx context.Context, raw json.RawMessage, apply bool) (bool, any, error) {
	flag := "0"
	if apply {
		flag = "1"
	}
	r, err := platform.PowerShellWith(ctx, platform.RunOptions{Env: []string{"REGIE_PARAMS=" + string(raw), "REGIE_APPLY=" + flag}}, psPrelude+p.script)
	if err != nil {
		return false, nil, err
	}
	out := strings.TrimSpace(r.Output)
	if r.ExitCode != 0 {
		return false, nil, errors.New(firstLine(out))
	}
	i := strings.LastIndex(out, "\n")
	last := strings.TrimSpace(out[i+1:])
	var res struct {
		Compliant bool `json:"compliant"`
		Current   any  `json:"current"`
	}
	if err := json.Unmarshal([]byte(last), &res); err != nil {
		return false, nil, errors.New("réponse inattendue : " + firstLine(out))
	}
	return res.Compliant, res.Current, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "At ") && !strings.HasPrefix(l, "+") {
			if len(l) > 300 {
				l = l[:300]
			}
			return l
		}
	}
	return "erreur PowerShell"
}

func (p psProvider) Check(ctx context.Context, raw json.RawMessage) (bool, any, error) {
	return p.run(ctx, raw, false)
}

func (p psProvider) Apply(ctx context.Context, raw json.RawMessage) error {
	_, _, err := p.run(ctx, raw, true)
	return err
}

func init() {
	register(proto.ProviderRegistry, psProvider{psRegistry})
	register(proto.ProviderService, psProvider{psService})
	register(proto.ProviderPrinter, psProvider{psPrinter})
	register(proto.ProviderLocalUser, psProvider{psLocalUser})
	register(proto.ProviderLocalGroup, psProvider{psLocalGroup})
	register(proto.ProviderAdminPassword, psProvider{psAdminPassword})
	register(proto.ProviderScheduledTask, psProvider{psScheduledTask})
	register(proto.ProviderFirewall, psProvider{psFirewall})
}

const psRegistry = `
$hive = @{ 'HKLM'='HKEY_LOCAL_MACHINE'; 'HKCU'='HKEY_CURRENT_USER'; 'HKU'='HKEY_USERS'; 'HKCR'='HKEY_CLASSES_ROOT' }
$parts = $p.path -split '\\', 2
$root = $parts[0].TrimEnd(':').ToUpper()
if ($hive.ContainsKey($root)) { $root = $hive[$root] }
$path = 'Registry::' + $root + '\' + $parts[1]
$type = if ($p.type) { $p.type } else { 'String' }
function Want { switch ($type) { 'DWord' { [int]$p.value } 'QWord' { [long]$p.value } 'MultiString' { [string[]]($p.value -split "` + "`" + `n") } default { [string]$p.value } } }
$cur = $null; $kind = $null
try { $cur = (Get-ItemProperty -LiteralPath $path -Name $p.name -ErrorAction Stop).($p.name); $kind = (Get-Item -LiteralPath $path).GetValueKind($p.name).ToString() } catch {}
if ($ensure -eq 'absent') { $ok = ($null -eq $cur) } else { $ok = ($null -ne $cur) -and ((@($cur) -join '|') -eq (@(Want) -join '|')) -and ($kind -eq $type) }
if (-not $ok -and $apply) {
  if ($ensure -eq 'absent') { Remove-ItemProperty -LiteralPath $path -Name $p.name -Force }
  else { if (-not (Test-Path -LiteralPath $path)) { New-Item -Path $path -Force | Out-Null }; New-ItemProperty -LiteralPath $path -Name $p.name -PropertyType $type -Value (Want) -Force | Out-Null }
}
Out-Result $ok @{ value = $cur; type = $kind }
`

const psService = `
$s = Get-Service -Name $p.name -ErrorAction SilentlyContinue
if (-not $s) { throw ('Service introuvable : ' + $p.name) }
$mode = (Get-CimInstance Win32_Service -Filter ("Name='" + ($s.Name -replace "'", "''") + "'")).StartMode.ToLower()
$state = if ($s.Status -eq 'Running') { 'running' } else { 'stopped' }
$ok = $true
if ($p.startup -and $mode -ne $p.startup) { $ok = $false }
if ($p.state -and $state -ne $p.state) { $ok = $false }
if (-not $ok -and $apply) {
  if ($p.startup) { Set-Service -Name $s.Name -StartupType (@{auto='Automatic'; manual='Manual'; disabled='Disabled'}[$p.startup]) }
  if ($p.state -eq 'running') { Start-Service -Name $s.Name } elseif ($p.state -eq 'stopped') { Stop-Service -Name $s.Name -Force }
}
Out-Result $ok @{ state = $state; startup = $mode }
`

const psPrinter = `
$pr = Get-Printer -Name $p.name -ErrorAction SilentlyContinue
$port = $null
if ($pr) { $port = Get-PrinterPort -Name $pr.PortName -ErrorAction SilentlyContinue }
$cur = if ($pr) { @{ name = $pr.Name; driver = $pr.DriverName; port = $pr.PortName; address = $port.PrinterHostAddress } } else { $null }
if ($ensure -eq 'absent') { $ok = -not $pr } else {
  $ok = [bool]$pr
  if ($ok -and $p.driver -and $pr.DriverName -ne $p.driver) { $ok = $false }
  if ($ok -and $p.address -and $port.PrinterHostAddress -ne $p.address) { $ok = $false }
}
if (-not $ok -and $apply) {
  if ($ensure -eq 'absent') { Remove-Printer -Name $p.name } else {
    if (-not $p.address -or -not $p.driver) { throw 'Adresse et pilote obligatoires' }
    $portName = 'IP_' + $p.address
    if (-not (Get-PrinterPort -Name $portName -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $portName -PrinterHostAddress $p.address }
    if (-not (Get-PrinterDriver -Name $p.driver -ErrorAction SilentlyContinue)) { Add-PrinterDriver -Name $p.driver }
    if ($pr) { Set-Printer -Name $p.name -DriverName $p.driver -PortName $portName } else { Add-Printer -Name $p.name -DriverName $p.driver -PortName $portName }
  }
}
Out-Result $ok $cur
`

const psLocalUser = `
$u = Get-LocalUser -Name $p.name -ErrorAction SilentlyContinue
$cur = if ($u) { @{ name = $u.Name; full_name = $u.FullName; disabled = (-not $u.Enabled) } } else { $null }
if ($ensure -eq 'absent') { $ok = -not $u } else {
  $ok = [bool]$u -and ($u.Enabled -eq (-not [bool]$p.disabled)) -and ((-not $p.full_name) -or $u.FullName -eq $p.full_name)
}
if (-not $ok -and $apply) {
  if ($ensure -eq 'absent') { Remove-LocalUser -Name $p.name } else {
    if (-not $u) {
      if (-not $p.password) { throw 'Mot de passe obligatoire pour créer le compte' }
      $prm = @{ Name = $p.name; Password = (ConvertTo-SecureString $p.password -AsPlainText -Force) }
      if ($p.full_name) { $prm.FullName = $p.full_name }
      New-LocalUser @prm | Out-Null
    } elseif ($p.full_name) { Set-LocalUser -Name $p.name -FullName $p.full_name }
    if ($p.disabled) { Disable-LocalUser -Name $p.name } else { Enable-LocalUser -Name $p.name }
  }
}
Out-Result $ok $cur
`

const psLocalGroup = `
$null = Get-LocalGroup -Name $p.group
$members = @()
try { $members = @(Get-LocalGroupMember -Group $p.group | ForEach-Object { $_.Name }) } catch {
  $g = [ADSI]('WinNT://./' + $p.group + ',group')
  $members = @($g.Invoke('Members') | ForEach-Object { $_.GetType().InvokeMember('Name', 'GetProperty', $null, $_, $null) })
}
function Match($have, $want) { ($have -ieq $want) -or (($have -split '\\')[-1] -ieq $want) }
$want = @($p.members)
$missing = @($want | Where-Object { $w = $_; -not ($members | Where-Object { Match $_ $w }) })
$extra = @()
if ($p.mode -eq 'exact') { $extra = @($members | Where-Object { $h = $_; -not ($want | Where-Object { Match $h $_ }) }) }
$ok = ($missing.Count -eq 0) -and ($extra.Count -eq 0)
if (-not $ok -and $apply) {
  if ($missing.Count) { Add-LocalGroupMember -Group $p.group -Member $missing }
  if ($extra.Count) { Remove-LocalGroupMember -Group $p.group -Member $extra }
}
Out-Result $ok @{ members = $members; missing = $missing; extra = $extra }
`

const psAdminPassword = `
$u = Get-LocalUser -Name $p.account -ErrorAction SilentlyContinue
if ($apply) {
  if (-not $p.password) { throw 'Mot de passe manquant' }
  $sec = ConvertTo-SecureString $p.password -AsPlainText -Force
  if (-not $u) {
    New-LocalUser -Name $p.account -Password $sec -PasswordNeverExpires -Description 'Compte administrateur géré par Régie' | Out-Null
    Add-LocalGroupMember -SID 'S-1-5-32-544' -Member $p.account
  } else { Set-LocalUser -Name $p.account -Password $sec; Enable-LocalUser -Name $p.account }
}
Out-Result $false @{ exists = [bool]$u }
`

const psScheduledTask = `
$path = '\Regie\'
$t = Get-ScheduledTask -TaskName $p.name -TaskPath $path -ErrorAction SilentlyContinue
$desc = 'regie:' + $p.schedule + ':' + $p.user
$cur = if ($t) { @{ command = ($t.Actions[0].Arguments -replace '^/c ', ''); schedule = $t.Description } } else { $null }
if ($ensure -eq 'absent') { $ok = -not $t } else { $ok = [bool]$t -and $t.Actions[0].Arguments -eq ('/c ' + $p.command) -and $t.Description -eq $desc }
if (-not $ok -and $apply) {
  if ($ensure -eq 'absent') { Unregister-ScheduledTask -TaskName $p.name -TaskPath $path -Confirm:$false } else {
    $action = New-ScheduledTaskAction -Execute 'cmd.exe' -Argument ('/c ' + $p.command)
    $s = [string]$p.schedule
    if ($s -match '^daily (\d{1,2}):(\d{2})$') { $trigger = New-ScheduledTaskTrigger -Daily -At ([datetime]::Today.AddHours([int]$Matches[1]).AddMinutes([int]$Matches[2])) }
    elseif ($s -eq 'hourly') { $trigger = New-ScheduledTaskTrigger -Once -At (Get-Date).Date -RepetitionInterval (New-TimeSpan -Hours 1) }
    elseif ($s -eq 'onstart') { $trigger = New-ScheduledTaskTrigger -AtStartup }
    elseif ($s -eq 'onlogon') { $trigger = New-ScheduledTaskTrigger -AtLogOn }
    else { throw ('Planification non prise en charge sous Windows : ' + $s) }
    if ($p.user) { $principal = New-ScheduledTaskPrincipal -UserId $p.user -LogonType Interactive }
    else { $principal = New-ScheduledTaskPrincipal -UserId 'SYSTEM' -LogonType ServiceAccount -RunLevel Highest }
    Register-ScheduledTask -TaskName $p.name -TaskPath $path -Action $action -Trigger $trigger -Principal $principal -Description $desc -Force | Out-Null
  }
}
Out-Result $ok $cur
`

const psFirewall = `
$rules = @(Get-NetFirewallRule -DisplayName $p.name -ErrorAction SilentlyContinue)
$cur = $null; $ok = $false
if ($rules.Count -eq 1) {
  $r = $rules[0]; $pf = $r | Get-NetFirewallPortFilter
  $cur = @{ port = (@($pf.LocalPort) -join ','); protocol = [string]$pf.Protocol; action = [string]$r.Action; enabled = [string]$r.Enabled; direction = [string]$r.Direction }
}
$act = if ($p.action -eq 'block') { 'Block' } else { 'Allow' }
$proto = if ($p.protocol) { $p.protocol.ToUpper() } else { 'TCP' }
if ($ensure -eq 'absent') { $ok = $rules.Count -eq 0 } elseif ($cur) {
  $ok = $cur.port -eq $p.port -and $cur.protocol -eq $proto -and $cur.action -eq $act -and $cur.enabled -eq 'True' -and $cur.direction -eq 'Inbound'
}
if (-not $ok -and $apply) {
  $rules | Remove-NetFirewallRule
  if ($ensure -ne 'absent') { New-NetFirewallRule -DisplayName $p.name -Direction Inbound -LocalPort $p.port -Protocol $proto -Action $act -Profile Any -Group 'Regie' | Out-Null }
}
Out-Result $ok $cur
`
