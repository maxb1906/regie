//go:build !windows

package software

import "github.com/maxb1906/regie/proto"

func detectRegistry(proto.DetectionRule) (bool, string) {
	return false, "registre non disponible sur ce système"
}
