// Package monitor : métriques (CPU, RAM, disques, température), services
// surveillés et journaux d'événements filtrés.
//
//   - métriques : échantillon CPU toutes les 10 s, rapport agrégé toutes les MetricsSeconds ;
//   - services : vérifiés chaque minute, rapport si changement (ou toutes les 10 min) ;
//   - journaux : relevés toutes les 5 min (erreurs, ou avertissements selon la config).
//
// La configuration (services, niveau) est poussée par le serveur (action set_watch)
// et conservée dans watch.json pour survivre aux redémarrages.
package monitor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/maxb1906/regie/agent/internal/modules"
	"github.com/maxb1906/regie/agent/internal/modules/inventory"
	"github.com/maxb1906/regie/proto"
)

func init() {
	modules.Register(proto.ModuleMonitor, handle)
	modules.RegisterTask("monitor.metrics", metricsTask)
	modules.RegisterTask("monitor.services", servicesTask)
	modules.RegisterTask("monitor.events", eventsTask)
}

var (
	cfgMu   sync.Mutex
	cfg     proto.WatchConfig
	loaded  bool
	recheck = make(chan struct{}, 1)
)

func watchPath(env modules.Env) string { return filepath.Join(env.DataDir(), "watch.json") }

func getConfig(env modules.Env) proto.WatchConfig {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if !loaded {
		loaded = true
		if b, err := os.ReadFile(watchPath(env)); err == nil {
			_ = json.Unmarshal(b, &cfg)
		}
	}
	c := cfg
	c.Services = slices.Clone(cfg.Services)
	return c
}

func handle(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
	if action != proto.MonitorSetWatch {
		return modules.Result{Failed: true, Output: "action inconnue"}, nil
	}
	var c proto.WatchConfig
	if err := json.Unmarshal(payload, &c); err != nil {
		return modules.Result{}, err
	}
	if c.MaxEvents <= 0 || c.MaxEvents > 500 {
		c.MaxEvents = 200
	}
	cfgMu.Lock()
	cfg, loaded = c, true
	cfgMu.Unlock()
	b, _ := json.Marshal(c)
	_ = os.WriteFile(watchPath(j.Env), b, 0o600)
	select {
	case recheck <- struct{}{}:
	default:
	}
	return modules.Result{Output: "configuration de surveillance appliquée"}, nil
}

// ---------- Métriques ----------

func metricsTask(ctx context.Context, env modules.Env) {
	period := time.Duration(env.Ack().MetricsSeconds) * time.Second
	if period < 30*time.Second {
		period = 60 * time.Second
	}
	sample := time.NewTicker(10 * time.Second)
	defer sample.Stop()
	_, _ = cpu.PercentWithContext(ctx, 0, false) // amorçage
	var samples []float64
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sample.C:
		}
		if p, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(p) > 0 {
			samples = append(samples, p[0])
		}
		if time.Since(last) < period || len(samples) == 0 {
			continue
		}
		m := proto.Metrics{PeriodSec: int(time.Since(last).Seconds()), Disks: map[string]float64{}}
		last = time.Now()
		var sum float64
		for _, s := range samples {
			sum += s
			m.CPUMax = max(m.CPUMax, s)
		}
		m.CPUAvg = round1(sum / float64(len(samples)))
		m.CPUMax = round1(m.CPUMax)
		samples = samples[:0]
		if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
			m.MemPct = round1(vm.UsedPercent)
		}
		for _, d := range inventory.Disks(ctx) {
			m.Disks[d.Mount] = d.UsedPct
			m.DiskMaxPct = max(m.DiskMaxPct, d.UsedPct)
		}
		if temps, err := sensors.TemperaturesWithContext(ctx); err == nil {
			for _, t := range temps {
				if t.Temperature > 0 && t.Temperature < 150 {
					m.TempMaxC = max(m.TempMaxC, round1(t.Temperature))
				}
			}
		}
		if up, err := host.UptimeWithContext(ctx); err == nil {
			m.Uptime = int64(up)
		}
		_ = env.Report(proto.ReportMetrics, m)
	}
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// ---------- Services ----------

func servicesTask(ctx context.Context, env modules.Env) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	var lastSent []proto.ServiceStatus
	var lastAt time.Time
	check := func() {
		c := getConfig(env)
		list := make([]proto.ServiceStatus, 0, len(c.Services))
		for _, name := range c.Services {
			exists, running := serviceStatus(ctx, name)
			list = append(list, proto.ServiceStatus{Name: name, Exists: exists, Running: running})
		}
		if !slices.Equal(list, lastSent) || time.Since(lastAt) > 10*time.Minute {
			if env.Report(proto.ReportServices, proto.ServicesReport{Services: list}) == nil {
				lastSent, lastAt = list, time.Now()
			}
		}
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(20 * time.Second):
	}
	check()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-recheck:
		}
		check()
	}
}

// ---------- Journaux ----------

func eventsTask(ctx context.Context, env modules.Env) {
	since := time.Now().Add(-time.Hour)
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	collect := func() {
		c := getConfig(env)
		if c.EventLevel == "" {
			c.EventLevel = "error"
		}
		if c.MaxEvents <= 0 {
			c.MaxEvents = 200
		}
		now := time.Now()
		evs, err := readEvents(ctx, since, c)
		if err != nil {
			return
		}
		since = now
		if len(evs) > 0 {
			_ = env.Report(proto.ReportEvents, proto.EventsReport{Events: evs})
		}
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(45 * time.Second):
	}
	collect()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			collect()
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
