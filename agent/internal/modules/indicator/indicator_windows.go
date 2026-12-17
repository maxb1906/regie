//go:build windows

package indicator

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
)

const taskName = "RegieIndicateur"

func dir() string { return filepath.Join(os.Getenv("ProgramData"), "Regie", "Indicator") }

func task(ctx context.Context, _ modules.Env) {
	flag := filepath.Join(dir(), "active")
	hide := func() {
		_ = os.Remove(flag)
		time.Sleep(2 * time.Second) // l'indicateur se ferme seul en voyant le drapeau retiré
		hctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		platform.StopUserTaskWindows(hctx, taskName)
		cancel()
	}
	hide() // reste d'une exécution précédente
	shown := ""
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if shown != "" {
				hide()
			}
			return
		case <-tick.C:
		}
		active := cmRunning()
		switch {
		case active && shown == "":
			user := platform.LoggedUser(ctx)
			if user == "" {
				continue
			}
			if err := show(ctx, user, flag); err != nil {
				slog.Warn("indicateur de prise de main non affiché", "err", err)
				continue
			}
			shown = user
		case !active && shown != "":
			hide()
			shown = ""
		}
	}
}

func show(ctx context.Context, user, flag string) error {
	d := dir()
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	script := filepath.Join(d, "indicateur.ps1")
	if err := os.WriteFile(script, []byte("\xEF\xBB\xBF"+psScript), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(flag, []byte(time.Now().Format(time.RFC3339)), 0o644); err != nil {
		return err
	}
	sctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	args := `--headless powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -STA -File "` + script + `" -Flag "` + flag + `"`
	return platform.StartUserTaskWindows(sctx, user, taskName, platform.HeadlessHost(), args)
}

// cmRunning : un gestionnaire de connexions RustDesk tourne (connexion entrante active).
func cmRunning() bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if !strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), "rustdesk.exe") {
			continue
		}
		if IsCMCommandLine(commandLine(pe.ProcessID)) {
			return true
		}
	}
	return false
}

func commandLine(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	size := uint32(4096)
	for i := 0; i < 2; i++ {
		buf := make([]uint64, (size+7)/8) // aligné pour UNICODE_STRING
		var n uint32
		err = windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)*8), &n)
		if err == nil {
			return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String()
		}
		if n <= size || n > 1<<20 {
			return ""
		}
		size = n
	}
	return ""
}

// psScript : fenêtre WinForms sans bordure, toujours au-dessus, transparente
// aux clics, en bas à droite de l'écran principal ; se ferme quand le
// drapeau disparaît.
const psScript = `param([string]$Flag)
Add-Type -AssemblyName System.Windows.Forms, System.Drawing
Add-Type @"
using System;
using System.Runtime.InteropServices;
public static class RegieWin {
  [DllImport("user32.dll")] public static extern int GetWindowLong(IntPtr h, int i);
  [DllImport("user32.dll")] public static extern int SetWindowLong(IntPtr h, int i, int v);
}
"@
$form = New-Object System.Windows.Forms.Form
$form.FormBorderStyle = 'None'
$form.ShowInTaskbar = $false
$form.TopMost = $true
$form.StartPosition = 'Manual'
$form.Size = New-Object System.Drawing.Size(270, 64)
$form.BackColor = [System.Drawing.Color]::FromArgb(24, 24, 27)
$form.Opacity = 0.93
$area = [System.Windows.Forms.Screen]::PrimaryScreen.WorkingArea
$form.Location = New-Object System.Drawing.Point(($area.Right - 286), ($area.Bottom - 80))
$form.Add_Paint({
  param($s, $e)
  $g = $e.Graphics
  $g.SmoothingMode = 'AntiAlias'
  $g.TextRenderingHint = 'ClearTypeGridFit'
  $orange = New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(245, 158, 11))
  $path = New-Object System.Drawing.Drawing2D.GraphicsPath
  $r = 10; $x = 12; $y = 12; $w = 40; $h = 40
  $path.AddArc($x, $y, $r, $r, 180, 90); $path.AddArc($x + $w - $r, $y, $r, $r, 270, 90)
  $path.AddArc($x + $w - $r, $y + $h - $r, $r, $r, 0, 90); $path.AddArc($x, $y + $h - $r, $r, $r, 90, 90)
  $path.CloseFigure()
  $g.FillPath($orange, $path)
  $big = New-Object System.Drawing.Font('Segoe UI', 18, [System.Drawing.FontStyle]::Bold)
  $fmt = New-Object System.Drawing.StringFormat
  $fmt.Alignment = 'Center'; $fmt.LineAlignment = 'Center'
  $g.DrawString('R', $big, [System.Drawing.Brushes]::White, (New-Object System.Drawing.RectangleF($x, $y, $w, $h)), $fmt)
  $title = New-Object System.Drawing.Font('Segoe UI', 10.5, [System.Drawing.FontStyle]::Bold)
  $sub = New-Object System.Drawing.Font('Segoe UI', 8.5)
  $g.DrawString('Prise de main en cours', $title, [System.Drawing.Brushes]::White, 62, 13)
  $g.DrawString('Régie · service informatique', $sub, (New-Object System.Drawing.SolidBrush ([System.Drawing.Color]::FromArgb(180, 180, 190))), 63, 34)
})
$form.Add_Shown({
  # WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE : non cliquable, hors Alt+Tab.
  $ex = [RegieWin]::GetWindowLong($form.Handle, -20)
  [RegieWin]::SetWindowLong($form.Handle, -20, ($ex -bor 0x80000 -bor 0x20 -bor 0x80 -bor 0x08000000)) | Out-Null
})
$timer = New-Object System.Windows.Forms.Timer
$timer.Interval = 1000
$timer.Add_Tick({
  if (-not (Test-Path -LiteralPath $Flag)) { $timer.Stop(); $form.Close() }
  else { $form.TopMost = $true }
})
$timer.Start()
[System.Windows.Forms.Application]::Run($form)
`
