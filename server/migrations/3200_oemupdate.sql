-- 1.5 : pilotes et BIOS par l'outil du constructeur (dernier état connu par machine).
CREATE TABLE oem_status (
    machine_id      uuid PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
    vendor          text NOT NULL DEFAULT '',
    manufacturer    text NOT NULL DEFAULT '',
    model           text NOT NULL DEFAULT '',
    tool            text NOT NULL DEFAULT '',
    tool_installed  boolean NOT NULL DEFAULT false,
    available       int NOT NULL DEFAULT -1,
    updates         jsonb NOT NULL DEFAULT '[]',
    reboot_required boolean NOT NULL DEFAULT false,
    last_action     text NOT NULL DEFAULT '',
    last_status     text NOT NULL DEFAULT '',
    last_job_id     uuid,
    checked_at      timestamptz NOT NULL DEFAULT now()
);

-- Scripts modèles (bibliothèque), modifiables par l'administrateur.
INSERT INTO scripts(name, description, language, content, timeout_seconds, os_filter, created_by) VALUES
('Dell Command Update : analyser et installer',
 'Pilotes, BIOS et micrologiciels Dell par dcu-cli, sans redémarrage forcé (code 1 ou 5 : redémarrage nécessaire).',
 'powershell',
 $s$$exe = @("$env:ProgramFiles\Dell\CommandUpdate\dcu-cli.exe", "${env:ProgramFiles(x86)}\Dell\CommandUpdate\dcu-cli.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $exe) { Write-Output "Dell Command Update absent (winget install Dell.CommandUpdate)"; exit 2 }
& $exe /scan -silent
& $exe /applyUpdates -reboot=disable -silent
$code = $LASTEXITCODE
Write-Output "dcu-cli : code $code"
if ($code -in 0, 1, 5, 500) { exit 0 } else { exit $code }
$s$, 7200, '{windows}', 'Régie'),
('HP Image Assistant : analyser et installer',
 'Pilotes, BIOS et micrologiciels HP par HPImageAssistant, sans redémarrage forcé (code 3010 : redémarrage nécessaire).',
 'powershell',
 $s$$exe = @("$env:ProgramFiles\HP\HPIA\HPImageAssistant.exe", "C:\SWSetup\HPIA\HPImageAssistant.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $exe) { Write-Output "HP Image Assistant absent (winget install HP.ImageAssistant)"; exit 2 }
$dir = Join-Path $env:ProgramData 'Regie\HPIA'
& $exe /Operation:Analyze /Category:Drivers,BIOS,Firmware /Selection:All /Action:Install /Silent /Noninteractive /ReportFolder:"$dir\report" /SoftpaqDownloadFolder:"$dir\softpaqs"
$code = $LASTEXITCODE
Write-Output "HPImageAssistant : code $code"
if ($code -in 0, 256, 257, 3010) { exit 0 } else { exit $code }
$s$, 7200, '{windows}', 'Régie'),
('Lenovo System Update : analyser et installer',
 'Pilotes et BIOS Lenovo par System Update en mode commande, sans redémarrage forcé.',
 'powershell',
 $s$$exe = @("${env:ProgramFiles(x86)}\Lenovo\System Update\Tvsu.exe", "$env:ProgramFiles\Lenovo\System Update\Tvsu.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
if (-not $exe) { Write-Output "Lenovo System Update absent (winget install Lenovo.SystemUpdate)"; exit 2 }
$p = Start-Process -FilePath $exe -ArgumentList '/CM -search A -action INSTALL -includerebootpackages 1,3,4 -noreboot -noicon -nolicense -defaultupdate' -Wait -PassThru
Write-Output "System Update : code $($p.ExitCode)"
exit $p.ExitCode
$s$, 7200, '{windows}', 'Régie')
ON CONFLICT (name) DO NOTHING;
