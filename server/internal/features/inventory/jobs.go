package inventory

import (
	"github.com/maxb1906/regie/server/internal/core"
	"github.com/maxb1906/regie/server/internal/jobs"
)

// Module agent de l'inventaire.
const (
	Module        = "inventory"
	ActionCollect = "collect"
)

func jobsSpec(machineID string) jobs.Spec {
	return jobs.Spec{
		Module: Module, Action: ActionCollect, Description: "Actualisation de l'inventaire",
		Targets: core.Targets{MachineIDs: []string{machineID}}, TimeoutSeconds: 300,
		ExpiresIn: 0, Source: "inventory",
	}
}
