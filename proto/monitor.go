package proto

// Supervision.
const (
	ReportMetrics  = "metrics"
	ReportEvents   = "events"
	ReportServices = "services"
	ReportSecurity = "security"

	ModuleMonitor   = "monitor"
	MonitorSetWatch = "set_watch" // services surveillés + filtre de journaux
)

// Metrics : agrégées par l'agent sur la période (moyenne / max).
type Metrics struct {
	CPUAvg     float64            `json:"cpu_avg"`
	CPUMax     float64            `json:"cpu_max"`
	MemPct     float64            `json:"mem_pct"`
	DiskMaxPct float64            `json:"disk_max_pct"`
	Disks      map[string]float64 `json:"disks,omitempty"`
	TempMaxC   float64            `json:"temp_max_c,omitempty"`
	Uptime     int64              `json:"uptime"`
	PeriodSec  int                `json:"period_sec"`
}

// ServiceStatus : état des services surveillés.
type ServiceStatus struct {
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Exists  bool   `json:"exists"`
}

type ServicesReport struct {
	Services []ServiceStatus `json:"services"`
}

// EventEntry : entrée de journal (Windows Event Log / syslog-journald).
type EventEntry struct {
	Time    int64  `json:"time"`
	Source  string `json:"source"`
	Level   string `json:"level"` // critical, error, warning
	EventID int    `json:"event_id,omitempty"`
	Message string `json:"message"`
	Log     string `json:"log,omitempty"`
}

type EventsReport struct {
	Events []EventEntry `json:"events"`
}

// WatchConfig : configuration envoyée par le serveur.
type WatchConfig struct {
	Services   []string `json:"services"`
	EventLevel string   `json:"event_level"` // error | warning
	EventLogs  []string `json:"event_logs,omitempty"`
	MaxEvents  int      `json:"max_events"`
}
