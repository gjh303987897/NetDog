package domain

type TerminalMetric uint16

const (
	TerminalMetricLatency TerminalMetric = 1 << iota
	TerminalMetricCPU
	TerminalMetricMemory
	TerminalMetricMemoryRead
	TerminalMetricMemoryWrite
	TerminalMetricDisk
	TerminalMetricDiskRead
	TerminalMetricUpload
	TerminalMetricDownload

	terminalMetricMask = (TerminalMetricDownload << 1) - 1
)

var TerminalTelemetryIntervals = [...]int{1, 2, 3, 5, 10, 15, 30, 60}

// A nil selection keeps the defaults for older vaults. An explicit zero
// means the user cleared every metric.
type TerminalTelemetry struct {
	Disabled bool            `json:"disabled,omitempty"`
	Metrics  *TerminalMetric `json:"metrics,omitempty"`
	Seconds  int             `json:"seconds,omitempty"`
}

func (s TerminalTelemetry) Selection() TerminalMetric {
	if s.Metrics == nil {
		return TerminalMetricLatency | TerminalMetricCPU | TerminalMetricMemory
	}
	return *s.Metrics & terminalMetricMask
}

func (s TerminalTelemetry) Shows(metric TerminalMetric) bool {
	return !s.Disabled && s.Selection()&metric != 0
}

func (s *TerminalTelemetry) SetMetric(metric TerminalMetric, enabled bool) {
	selection := s.Selection()
	if enabled {
		selection |= metric & terminalMetricMask
	} else {
		selection &^= metric
	}
	s.Metrics = &selection
}

func (s TerminalTelemetry) RefreshSeconds() int {
	for _, seconds := range TerminalTelemetryIntervals {
		if s.Seconds == seconds {
			return seconds
		}
	}
	return 3
}

func (s TerminalTelemetry) Normalized() TerminalTelemetry {
	if s.Seconds != s.RefreshSeconds() {
		s.Seconds = 0
	}
	if s.Metrics != nil {
		selection := s.Selection()
		s.Metrics = &selection
	}
	return s
}
