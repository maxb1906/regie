//go:build windows

package platform

import (
	"context"
	"os/exec"
	"syscall"
)

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// RunCmdLine exécute exe avec une ligne de commande brute (arguments transmis
// tels quels, comme le ferait l'invite de commandes : indispensable pour les
// installeurs qui analysent eux-mêmes leur ligne de commande).
func RunCmdLine(ctx context.Context, o RunOptions, exe, args string) (CmdResult, error) {
	cmd := exec.CommandContext(ctx, exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000, CmdLine: `"` + exe + `" ` + args}
	return runCmd(ctx, o, cmd)
}
