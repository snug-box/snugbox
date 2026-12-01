// Package investigate describes read-only investigations of retained samples.
package investigate

import (
	"errors"
	"time"
)

// MaxWindow bounds one timeline query.
const MaxWindow = 30 * 24 * time.Hour

// Window includes From and excludes To.
type Window struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

// Validate checks the duration and precision supported by retained history.
func (w Window) Validate() error {
	if w.From.IsZero() || !w.To.After(w.From) || w.To.Sub(w.From) > MaxWindow {
		return errors.New("choose a window longer than zero and at most 30 days")
	}
	if w.From.Nanosecond() != 0 || w.To.Nanosecond() != 0 {
		return errors.New("history timestamps have one-second precision")
	}
	return nil
}

// Point contains host and workload memory observed at one time.
type Point struct {
	Time         time.Time `json:"time"`
	HostHard     uint64    `json:"host_hard_bytes"`
	WorkingSet   uint64    `json:"working_set_bytes"`
	WorkloadHard *uint64   `json:"workload_hard_bytes,omitempty"`
}

// Contributor describes a workload recorded alongside a timeline point.
type Contributor struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`
	Hard       uint64  `json:"hard_bytes"`
	WorkingSet uint64  `json:"working_set_bytes"`
	Hot        *uint64 `json:"hot_file_bytes,omitempty"`
	Current    uint64  `json:"current_bytes"`
}

// Selection associates a point with the contributions retained at its resolution.
type Selection struct {
	Point
	Contributors []Contributor `json:"contributors"`
	Attribution  string        `json:"attribution"`
	Truncated    bool          `json:"truncated,omitempty"`
}

// Timeline combines bounded chart data, coverage and one detailed selection.
type Timeline struct {
	Window
	Cadence    int64      `json:"cadence_seconds"`
	Resolution int64      `json:"resolution_seconds"`
	Bucket     int64      `json:"display_bucket_seconds"`
	Samples    int64      `json:"samples"`
	Expected   int64      `json:"expected_samples"`
	Coverage   float64    `json:"coverage"`
	Gaps       []Window   `json:"gaps"`
	Points     []Point    `json:"points"`
	Selected   *Selection `json:"selected"`
}
