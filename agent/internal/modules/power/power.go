// Package power (1.5) : relais Wake-on-LAN, redémarrage et arrêt.
package power

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
	"github.com/maxb1906/regie/proto/wol"
)

func init() {
	modules.Register(proto.ModulePower, handle)
}

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	switch action {
	case proto.PowerWake:
		var req proto.PowerWakeRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return modules.Result{}, err
		}
		var out strings.Builder
		ok := 0
		for _, t := range req.Targets {
			n, err := wol.Send(t.MAC, t.Broadcast)
			if err != nil {
				fmt.Fprintf(&out, "%s : échec (%v)\n", t.MAC, err)
				continue
			}
			ok++
			fmt.Fprintf(&out, "%s : %d paquet(s) envoyé(s)\n", t.MAC, n)
		}
		return modules.Result{Output: out.String(), Failed: ok == 0 && len(req.Targets) > 0}, nil
	case proto.PowerReboot, proto.PowerShutdown:
		var req proto.PowerRequest
		if len(payload) > 0 {
			if err := json.Unmarshal(payload, &req); err != nil {
				return modules.Result{}, err
			}
		}
		name, args, err := Command(runtime.GOOS, action, req)
		if err != nil {
			return modules.Result{}, err
		}
		ctx, cancel := context.WithTimeout(j, 30*time.Second)
		defer cancel()
		r, err := platform.Run(ctx, name, args...)
		if err != nil {
			return modules.Result{}, err
		}
		verb := "Redémarrage"
		if action == proto.PowerShutdown {
			verb = "Arrêt"
		}
		out := fmt.Sprintf("%s programmé dans %d s. %s", verb, req.DelaySeconds, strings.TrimSpace(r.Output))
		return modules.Result{Output: out, Failed: r.ExitCode != 0}, nil
	}
	return modules.Result{}, fmt.Errorf("action inconnue %q", action)
}

// Command : commande système d'arrêt ou de redémarrage (sans shell : le message
// est passé en argument, jamais interprété).
func Command(goos, action string, req proto.PowerRequest) (string, []string, error) {
	if req.DelaySeconds < 0 || req.DelaySeconds > 3600 {
		return "", nil, errors.New("délai hors limites (0 à 3600 s)")
	}
	msg := strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, req.Message)
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200])
	}
	reboot := action == proto.PowerReboot
	switch goos {
	case "windows":
		flag := "/s"
		if reboot {
			flag = "/r"
		}
		args := []string{flag, "/t", strconv.Itoa(req.DelaySeconds), "/d", "p:0:0"}
		if msg != "" {
			args = append(args, "/c", msg)
		}
		return "shutdown.exe", args, nil
	case "linux", "darwin":
		flag := "-h"
		if reboot {
			flag = "-r"
		}
		when := "now"
		if req.DelaySeconds > 0 {
			when = "+" + strconv.Itoa((req.DelaySeconds+59)/60)
		}
		args := []string{flag, when}
		if msg != "" && goos == "linux" {
			args = append(args, msg)
		}
		return "shutdown", args, nil
	}
	return "", nil, fmt.Errorf("système %s non pris en charge", goos)
}
