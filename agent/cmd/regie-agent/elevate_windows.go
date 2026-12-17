//go:build windows

package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ensureAdmin relance le binaire avec élévation (invite UAC) s'il ne l'est pas.
func ensureAdmin(exe string) (relaunched bool, err error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		return false, nil
	}
	fmt.Println("Droits administrateur requis : acceptez la demande de Windows.")
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	err = windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return false, errors.New("élévation refusée : l'agent n'a pas été installé")
	}
	if err != nil {
		return false, fmt.Errorf("élévation des droits : %w", err)
	}
	return true, nil
}

var procGetConsoleProcessList = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")

// pauseIfOwnConsole garde la fenêtre ouverte quand le binaire a été lancé par
// double-clic (seul processus de sa console), pour que le résultat reste lisible.
func pauseIfOwnConsole() {
	if skipPause {
		return
	}
	var ids [4]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	if n != 1 {
		return
	}
	fmt.Print("\nAppuyez sur Entrée pour fermer cette fenêtre.")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

// replaceFile : un exécutable en cours d'utilisation ne peut pas être écrasé
// sous Windows, mais il peut être renommé.
func replaceFile(tmp, dst string) error {
	_ = os.Remove(dst + ".old")
	_ = os.Rename(dst, dst+".old")
	return os.Rename(tmp, dst)
}
