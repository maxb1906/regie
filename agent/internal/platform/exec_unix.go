//go:build !windows

package platform

import (
	"context"
	"os/exec"
)

func hideWindow(*exec.Cmd) {}

// RunCmdLine exécute exe suivi d'arguments bruts, interprétés par /bin/sh.
func RunCmdLine(ctx context.Context, o RunOptions, exe, args string) (CmdResult, error) {
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", ShQuote(exe)+" "+args)
	return runCmd(ctx, o, cmd)
}
