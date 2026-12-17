//go:build !windows

package main

import (
	"errors"
	"os"
)

func ensureAdmin(exe string) (bool, error) {
	if os.Geteuid() != 0 {
		return false, errors.New("à lancer en root : sudo " + exe)
	}
	return false, nil
}

func pauseIfOwnConsole() {}

func replaceFile(tmp, dst string) error { return os.Rename(tmp, dst) }
