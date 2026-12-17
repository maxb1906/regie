//go:build windows

package oemupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/modules/patch"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func handle(j *modules.Job, action string, _ json.RawMessage) (modules.Result, error) {
	st, err := detect(j)
	if err != nil {
		return modules.Result{}, err
	}
	if st.Vendor == "" {
		return modules.Result{Data: st, Output: fmt.Sprintf("Constructeur « %s » : aucun outil de mise à jour pris en charge (Dell, HP, Lenovo).", st.Manufacturer)}, nil
	}
	switch action {
	case proto.OEMStatus:
		return modules.Result{Data: st, Output: summary(st)}, nil
	case proto.OEMInstallTool:
		if st.ToolInstalled {
			return modules.Result{Data: st, Output: st.Tool + " est déjà installé."}, nil
		}
		out, err := installTool(j, st.Vendor)
		st, _ = detect(j)
		if err != nil {
			return modules.Result{Data: st, Output: out, Failed: true}, nil
		}
		return modules.Result{Data: st, Output: out + "\n" + summary(st), Failed: !st.ToolInstalled}, nil
	case proto.OEMScan, proto.OEMApply:
		if !st.ToolInstalled {
			return modules.Result{Data: st, Output: st.Tool + " n'est pas installé : utilisez « Installer l'outil ».", Failed: true}, nil
		}
		ctx, cancel := context.WithTimeout(j, 2*time.Hour)
		defer cancel()
		work, err := os.MkdirTemp(filepath.Join(os.Getenv("ProgramData"), "Regie"), "oem-*")
		if err != nil {
			return modules.Result{}, err
		}
		defer os.RemoveAll(work)
		out, failed, err := run(ctx, j, &st, action, work)
		if err != nil {
			return modules.Result{Data: st, Output: out + "\n" + err.Error(), Failed: true}, nil
		}
		return modules.Result{Data: st, Output: out + "\n" + summary(st), Failed: failed}, nil
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

func summary(st proto.OEMResult) string {
	s := fmt.Sprintf("%s %s — %s : ", st.Manufacturer, st.Model, st.Tool)
	if !st.ToolInstalled {
		return s + "non installé"
	}
	switch {
	case st.Available < 0:
		s += "installé"
	case st.Available == 0:
		s += "aucune mise à jour"
	default:
		s += fmt.Sprintf("%d mise(s) à jour disponible(s)", st.Available)
	}
	if st.RebootRequired {
		s += " ; redémarrage nécessaire pour terminer"
	}
	return s
}

func detect(ctx context.Context) (proto.OEMResult, error) {
	st := proto.OEMResult{Available: -1}
	r, err := platform.PowerShell(ctx, `$c = Get-CimInstance Win32_ComputerSystem; "$($c.Manufacturer)|$($c.Model)"`)
	if err != nil {
		return st, err
	}
	st.Manufacturer, st.Model, _ = strings.Cut(strings.TrimSpace(r.Output), "|")
	st.Vendor = VendorOf(st.Manufacturer)
	if st.Vendor != "" {
		st.Tool = Tools[st.Vendor].Name
		st.ToolInstalled = toolPath(st.Vendor) != ""
	}
	return st, nil
}

func toolPath(vendor string) string {
	var cands []string
	pf, pf86 := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")
	switch vendor {
	case "dell":
		cands = []string{filepath.Join(pf, `Dell\CommandUpdate\dcu-cli.exe`), filepath.Join(pf86, `Dell\CommandUpdate\dcu-cli.exe`)}
	case "hp":
		cands = []string{filepath.Join(pf, `HP\HPIA\HPImageAssistant.exe`), filepath.Join(pf86, `HP\HPIA\HPImageAssistant.exe`), `C:\SWSetup\HPIA\HPImageAssistant.exe`}
		if m, _ := filepath.Glob(filepath.Join(pf, `WindowsApps\HP.ImageAssistant*\HPImageAssistant.exe`)); len(m) > 0 {
			cands = append(cands, m...)
		}
	case "lenovo":
		cands = []string{filepath.Join(pf86, `Lenovo\System Update\Tvsu.exe`), filepath.Join(pf, `Lenovo\System Update\Tvsu.exe`)}
	}
	for _, c := range cands {
		if platform.FileExists(c) {
			return c
		}
	}
	return ""
}

func installTool(ctx context.Context, vendor string) (string, error) {
	exe := patch.WingetPath()
	if exe == "" {
		return "winget absent : installez l'outil manuellement.", errors.New("winget absent")
	}
	ictx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	r, err := platform.RunWith(ictx, platform.RunOptions{Dir: filepath.Dir(exe)}, exe, "install", "--id", Tools[vendor].WingetID, "--exact", "--silent",
		"--scope", "machine", "--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity")
	if err != nil {
		return "", err
	}
	if r.ExitCode != 0 {
		return r.Output, fmt.Errorf("winget a renvoyé le code %d", r.ExitCode)
	}
	return "Outil installé par winget (" + Tools[vendor].WingetID + ").", nil
}

func run(ctx context.Context, j *modules.Job, st *proto.OEMResult, action, work string) (string, bool, error) {
	exe := toolPath(st.Vendor)
	apply := action == proto.OEMApply
	var args []string
	switch st.Vendor {
	case "dell":
		if apply {
			args = []string{"/applyUpdates", "-reboot=disable", "-silent", "-outputLog=" + filepath.Join(work, "dcu.log")}
		} else {
			args = []string{"/scan", "-silent", "-report=" + work}
		}
	case "hp":
		args = []string{"/Operation:Analyze", "/Category:All", "/Selection:All", "/Silent", "/Noninteractive", "/ReportFolder:" + filepath.Join(work, "report")}
		if apply {
			args = append(args, "/Action:Install", "/SoftpaqDownloadFolder:"+filepath.Join(work, "softpaqs"))
		} else {
			args = append(args, "/Action:List")
		}
	case "lenovo":
		args = []string{"/CM", "-search", "A", "-noicon", "-nolicense", "-defaultupdate"}
		if apply {
			args = append(args, "-action", "INSTALL", "-includerebootpackages", "1,3,4", "-noreboot")
		} else {
			args = append(args, "-action", "LIST")
		}
	}
	j.Progressf("%s %s…", st.Tool, map[bool]string{true: "installe les mises à jour", false: "analyse le poste"}[apply])
	r, err := platform.Run(ctx, exe, args...)
	if err != nil {
		return r.Output, true, err
	}
	out := tail(r.Output, 40)
	code := r.ExitCode
	failed := false
	switch st.Vendor {
	case "dell":
		// 0 : succès, 1 et 5 : redémarrage nécessaire, 500 : rien à installer.
		switch code {
		case 0, 500:
		case 1, 5:
			st.RebootRequired = true
		default:
			failed = true
		}
		if !apply {
			st.Available = 0
			st.Updates = nil
			if data, err := os.ReadFile(filepath.Join(work, "DCUApplicableUpdates.xml")); err == nil {
				if ups, err := ParseDCUReport(data); err == nil {
					st.Updates, st.Available = ups, len(ups)
				}
			}
		} else {
			st.Available = -1
		}
	case "hp":
		// 0 : succès, 256 : aucune recommandation, 3010 : redémarrage nécessaire.
		switch code {
		case 0, 256, 257:
		case 3010:
			st.RebootRequired = true
		default:
			failed = true
		}
		st.Available, st.Updates = 0, nil
		matches, _ := filepath.Glob(filepath.Join(work, "report", "*.json"))
		for _, m := range matches {
			if data, err := os.ReadFile(m); err == nil {
				if ups, err := ParseHPIAReport(data); err == nil {
					st.Updates = append(st.Updates, ups...)
				}
			}
		}
		st.Available = len(st.Updates)
		if apply {
			st.Available = -1
		}
	case "lenovo":
		failed = code != 0
		st.Available = -1
	}
	if failed {
		out += fmt.Sprintf("\nCode retour %d", code)
	}
	return out, failed, nil
}

func tail(s string, n int) string {
	l := strings.Split(strings.TrimSpace(strings.ReplaceAll(s, "\r", "")), "\n")
	if len(l) > n {
		l = l[len(l)-n:]
	}
	return strings.Join(l, "\n")
}
