//go:build !windows && !darwin

package diskkeys

import (
	"context"
	"errors"

	"github.com/maxb1906/regie/proto"
)

func collect(context.Context) proto.DiskKeysReport {
	return proto.DiskKeysReport{OS: "linux", Supported: false, Volumes: []proto.DiskVolume{}}
}

func enable(context.Context, string) (string, error) {
	return "Le séquestre des clés couvre BitLocker (Windows) et FileVault (macOS) seulement.", errors.New("non pris en charge")
}

func pendingFileVault(string) bool { return false }
