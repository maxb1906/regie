//go:build !windows

package indicator

import (
	"context"

	"github.com/maxb1906/regie/agent/internal/modules"
)

func task(context.Context, modules.Env) {}
