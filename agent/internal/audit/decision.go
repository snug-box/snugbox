package audit

import (
	"strings"

	"snugbox.dev/snugbox/agent/internal/model"
)

// GuardSignals records which downsize checks have a measurement. A positive
// guard still blocks a move when another signal could not be read.
type GuardSignals struct {
	Pressure, OOM, Swap bool
}

// GuardSignals reports which pressure, OOM and swap observations were readable.
func (r *Result) GuardSignals() GuardSignals {
	g := GuardSignals{Pressure: r.Estimate.Upward.PressureBasis > 0, OOM: r.Summary.Samples > 0, Swap: r.Estimate.Upward.Intervals > 0}
	for _, gap := range r.Gaps {
		switch {
		case gap.What == "/proc/vmstat":
			g.OOM, g.Swap = false, false
		case gap.What == "/proc/vmstat oom_kill":
			g.OOM = false
		case gap.What == "/proc/vmstat pswpin":
			g.Swap = false
		case strings.HasPrefix(gap.What, "/proc/pressure/memory"):
			g.Pressure = false
		}
	}
	return g
}

// Direction describes the next operator decision. Capacity and catalogue
// options remain available to inspect while a recommendation is provisional.
func (r *Result) Direction() string {
	a, g := r.Advice, r.GuardSignals()
	switch {
	case r.Estimate.Upward.Any():
		return "investigate_pressure"
	case !a.HasSizeClass || !r.Fits():
		return "needs_more_memory"
	case !g.Pressure || !g.OOM || !g.Swap || r.Estimate.Confidence == model.ConfidenceLow:
		return "keep_watching"
	case a.SizeClass >= a.OwnClass(r.Machine.MemTotal):
		return "keep_plan"
	default:
		return "smaller_size_fits"
	}
}
