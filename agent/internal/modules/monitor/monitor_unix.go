//go:build !windows

package monitor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/maxb1906/regie/agent/internal/platform"
	"github.com/maxb1906/regie/proto"
)

func serviceStatus(ctx context.Context, name string) (exists, running bool) {
	if runtime.GOOS == "darwin" {
		r, err := platform.Run(ctx, "launchctl", "list")
		if err != nil {
			return false, false
		}
		for _, l := range strings.Split(r.Output, "\n") {
			f := strings.Fields(l)
			if len(f) == 3 && f[2] == name {
				return true, f[0] != "-"
			}
		}
		return false, false
	}
	r, err := platform.Run(ctx, "systemctl", "show", "-p", "LoadState,ActiveState", "--", name)
	if err != nil {
		return false, false
	}
	exists = strings.Contains(r.Output, "LoadState=loaded")
	running = strings.Contains(r.Output, "ActiveState=active")
	return exists, running
}

func readEvents(ctx context.Context, since time.Time, c proto.WatchConfig) ([]proto.EventEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if runtime.GOOS == "darwin" {
		return darwinEvents(ctx, since, c)
	}
	if !platform.Has("journalctl") {
		return nil, nil
	}
	prio := "err"
	if c.EventLevel == "warning" {
		prio = "warning"
	}
	r, err := platform.RunWith(ctx, platform.RunOptions{MaxBytes: 8 << 20}, "journalctl", "--no-pager", "-o", "json", "-p", prio,
		"--since", "@"+strconv.FormatInt(since.Unix(), 10), "-n", strconv.Itoa(c.MaxEvents))
	if err != nil {
		return nil, err
	}
	evs := []proto.EventEntry{}
	sc := bufio.NewScanner(strings.NewReader(r.Output))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		ts, _ := strconv.ParseInt(fmt.Sprint(e["__REALTIME_TIMESTAMP"]), 10, 64)
		p, _ := strconv.Atoi(fmt.Sprint(e["PRIORITY"]))
		lvl := "error"
		switch {
		case p <= 2:
			lvl = "critical"
		case p == 4:
			lvl = "warning"
		}
		src := fmt.Sprint(e["SYSLOG_IDENTIFIER"])
		if src == "<nil>" {
			src = fmt.Sprint(e["_COMM"])
		}
		msg, ok := e["MESSAGE"].(string)
		if !ok {
			continue // message binaire
		}
		evs = append(evs, proto.EventEntry{Time: ts / 1_000_000, Source: src, Level: lvl, Log: "journal", Message: truncate(msg, 4000)})
	}
	return evs, nil
}

func darwinEvents(ctx context.Context, since time.Time, c proto.WatchConfig) ([]proto.EventEntry, error) {
	pred := `messageType == fault`
	if c.EventLevel == "warning" {
		pred = `messageType == fault OR messageType == error`
	}
	r, err := platform.RunWith(ctx, platform.RunOptions{MaxBytes: 8 << 20}, "log", "show", "--style", "json", "--predicate", pred,
		"--start", since.Format("2006-01-02 15:04:05"))
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Timestamp string `json:"timestamp"`
		Process   string `json:"processImagePath"`
		Type      string `json:"messageType"`
		Message   string `json:"eventMessage"`
	}
	if json.Unmarshal([]byte(r.Output), &raw) != nil {
		return nil, nil
	}
	evs := []proto.EventEntry{}
	for _, e := range raw {
		if len(evs) >= c.MaxEvents {
			break
		}
		t, _ := time.Parse("2006-01-02 15:04:05.000000-0700", e.Timestamp)
		lvl := "error"
		if e.Type == "Fault" {
			lvl = "critical"
		}
		src := e.Process
		if i := strings.LastIndex(src, "/"); i >= 0 {
			src = src[i+1:]
		}
		evs = append(evs, proto.EventEntry{Time: t.Unix(), Source: src, Level: lvl, Log: "unified", Message: truncate(e.Message, 4000)})
	}
	return evs, nil
}
