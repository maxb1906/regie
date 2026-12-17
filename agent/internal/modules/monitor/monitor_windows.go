//go:build windows

package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func serviceStatus(_ context.Context, name string) (exists, running bool) {
	m, err := mgr.Connect()
	if err != nil {
		return false, false
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return false, false
	}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return true, false
	}
	return true, st.State == svc.Running
}

func readEvents(ctx context.Context, since time.Time, c proto.WatchConfig) ([]proto.EventEntry, error) {
	levels := "1,2"
	if c.EventLevel == "warning" {
		levels = "1,2,3"
	}
	logs := c.EventLogs
	if len(logs) == 0 {
		logs = []string{"System", "Application"}
	}
	quoted := make([]string, len(logs))
	for i, l := range logs {
		quoted[i] = platform.PSQuote(l)
	}
	script := fmt.Sprintf(`$ErrorActionPreference='SilentlyContinue'
$ev=Get-WinEvent -FilterHashtable @{LogName=@(%s); Level=@(%s); StartTime=[DateTimeOffset]::FromUnixTimeSeconds(%d).LocalDateTime} -MaxEvents %d
@($ev | ForEach-Object { @{t=([DateTimeOffset]$_.TimeCreated).ToUnixTimeSeconds(); s=$_.ProviderName; l=[int]$_.Level; id=$_.Id; log=$_.LogName; m=(($_.Message -split "`+"`n"+`")[0..4] -join ' ')} }) | ConvertTo-Json -Compress -Depth 3`,
		strings.Join(quoted, ","), levels, since.Unix(), c.MaxEvents)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	r, err := platform.PowerShell(ctx, script)
	if err != nil {
		return nil, err
	}
	out := strings.TrimSpace(r.Output)
	if out == "" {
		return nil, nil
	}
	var raw []struct {
		T   int64  `json:"t"`
		S   string `json:"s"`
		L   int    `json:"l"`
		ID  int    `json:"id"`
		Log string `json:"log"`
		M   string `json:"m"`
	}
	if strings.HasPrefix(out, "{") {
		out = "[" + out + "]"
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, err
	}
	evs := make([]proto.EventEntry, 0, len(raw))
	for _, e := range raw {
		lvl := "error"
		switch e.L {
		case 1:
			lvl = "critical"
		case 3:
			lvl = "warning"
		}
		evs = append(evs, proto.EventEntry{Time: e.T, Source: e.S, Level: lvl, EventID: e.ID, Log: e.Log, Message: truncate(strings.TrimSpace(e.M), 4000)})
	}
	return evs, nil
}
