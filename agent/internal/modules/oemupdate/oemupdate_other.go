//go:build !windows

package oemupdate

import (
	"encoding/json"
	"errors"

	"github.com/maxb1906/regie/agent/internal/modules"
)

func handle(*modules.Job, string, json.RawMessage) (modules.Result, error) {
	return modules.Result{}, errors.New("outils constructeurs : Windows uniquement")
}
