// Package candidate freezes one catalogue proposal and evaluates observations
// made on the same watcher after that proposal. It has no host or network IO.
package candidate

import (
	"errors"
	"fmt"
	"math"
	"time"

	"snugbox.dev/snugbox/agent/internal/audit"
	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/model"
	"snugbox.dev/snugbox/agent/internal/plan"
)

// ModelVersion identifies the rules used to evaluate each retained minute.
const ModelVersion = "sizing-v1.minute-v1"

// MaxCriticalWindow bounds the evidence read for one proposal.
const MaxCriticalWindow = 24 * time.Hour

// Proposal records the plan and immutable baseline inputs at the cutoff.
type Proposal struct {
	Version     int                `json:"version"`
	Model       string             `json:"model"`
	HistoryID   string             `json:"history_id"`
	Cutoff      time.Time          `json:"cutoff"`
	Baseline    investigate.Window `json:"baseline"`
	Confidence  string             `json:"baseline_confidence"`
	Coverage    float64            `json:"baseline_coverage"`
	GuardsKnown bool               `json:"baseline_guards_known"`
	Reason      string             `json:"qualified_because"`
	Plan        plan.Assessment    `json:"plan"`
	Window      investigate.Window `json:"critical_window"`
	Zone        string             `json:"timezone"`
	Workload    string             `json:"workload,omitempty"`
}

// Freeze evaluates a catalogue entry and captures the future observation window.
func Freeze(r *audit.Result, p plan.Plan, historyID string, now time.Time, window investigate.Window, zone, workload string) (Proposal, error) {
	if r == nil || r.Advice.Catalogue == nil || historyID == "" || r.Summary.Samples == 0 {
		return Proposal{}, errors.New("the watcher needs an analysed baseline first")
	}
	a := r.Advice.Catalogue.Assess(p, r.Estimate.Snug, r.Advice.Box, r.Advice.Current, r.Estimate.Upward.Any())
	if len(a.Failed) > 0 {
		return Proposal{}, fmt.Errorf("candidate excluded by %v", a.Failed)
	}
	guards := r.GuardSignals()
	proposal := Proposal{Version: 1, Model: ModelVersion, HistoryID: historyID, Cutoff: now.UTC(), Baseline: investigate.Window{From: r.Summary.Start, To: r.Summary.End}, GuardsKnown: guards.Pressure && guards.OOM && guards.Swap,
		Confidence: r.Estimate.Confidence.String(), Coverage: r.Estimate.Coverage, Reason: "The bundled candidate satisfied the observed RAM, CPU, disk and transfer checks at the cutoff.",
		Plan: a, Window: window, Zone: zone, Workload: workload}
	if r.Direction() == "keep_watching" {
		proposal.Reason += " The original estimate is provisional."
	}
	return proposal, proposal.Validate()
}

// Validate checks the version, baseline and critical window of a saved proposal.
func (p Proposal) Validate() error {
	if p.Version != 1 || p.Model != ModelVersion || p.HistoryID == "" || p.Plan.ID == "" || p.Plan.Usable == 0 || p.Plan.Required.RAM == 0 || p.Cutoff.IsZero() || p.Baseline.To.After(p.Cutoff) {
		return errors.New("invalid or unsupported frozen proposal")
	}
	if err := p.Window.Validate(); err != nil {
		return err
	}
	if !p.Window.From.After(p.Cutoff) || p.Window.To.Sub(p.Window.From) > MaxCriticalWindow {
		return errors.New("choose a later critical window of up to 24 hours")
	}
	if _, err := time.LoadLocation(p.Zone); err != nil {
		return fmt.Errorf("timezone: %w", err)
	}
	return nil
}

// Minute records a model estimate from a single closed minute.
type Minute struct {
	investigate.Window
	Required uint64 `json:"required_bytes"`
	Complete bool   `json:"complete_model_inputs"`
}

// Guard locates an observation that blocks downsizing.
type Guard struct {
	To     time.Time `json:"to,omitzero"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// Evidence contains aggregate observations for exactly Window. Selection
// holds a separate, synchronized observation inside the decisive minute.
type Evidence struct {
	investigate.Window
	HistoryID  string                 `json:"history_id"`
	Samples    int64                  `json:"samples"`
	Expected   int64                  `json:"expected_samples"`
	Coverage   float64                `json:"coverage"`
	Decisive   *Minute                `json:"worst_minute,omitempty"`
	Guard      *Guard                 `json:"blocking_guard,omitempty"`
	CPU        float64                `json:"max_minute_cpu_cores"`
	CPUAt      time.Time              `json:"cpu_at,omitzero"`
	GuardKnown bool                   `json:"guard_signals_available"`
	ModelKnown bool                   `json:"model_inputs_available"`
	Ran        bool                   `json:"workload_observed"`
	Provenance string                 `json:"workload_evidence"`
	Selection  *investigate.Selection `json:"selection,omitempty"`
}

// Result is the redacted decision shared by the CLI and browser.
type Result struct {
	Plan               string                    `json:"candidate"`
	Model              string                    `json:"model"`
	Catalogue          string                    `json:"catalogue_checked"`
	Capacity           uint64                    `json:"usable_bytes"`
	Estimated          bool                      `json:"usable_estimated"`
	Baseline           investigate.Window        `json:"baseline"`
	BaselineBytes      uint64                    `json:"baseline_required_bytes"`
	BaselineConfidence string                    `json:"baseline_confidence"`
	BaselineCoverage   float64                   `json:"baseline_coverage"`
	Cutoff             time.Time                 `json:"cutoff"`
	Window             investigate.Window        `json:"critical_window"`
	Zone               string                    `json:"timezone"`
	Mode               string                    `json:"mode"`
	Workload           string                    `json:"critical_workload"`
	Provenance         string                    `json:"workload_evidence"`
	Coverage           float64                   `json:"coverage"`
	Samples            int64                     `json:"samples"`
	Expected           int64                     `json:"expected_samples"`
	Decisive           *Minute                   `json:"decisive_minute,omitempty"`
	Margin             *int64                    `json:"worst_margin_bytes,omitempty"`
	DecisionWindow     *investigate.Window       `json:"decision_window,omitempty"`
	Contributors       []investigate.Contributor `json:"contributors,omitempty"`
	Attribution        string                    `json:"attribution"`
	ContributorTime    *time.Time                `json:"contributor_time,omitempty"`
	Verdict            string                    `json:"verdict"`
	Reason             string                    `json:"reason"`
	Next               string                    `json:"next_action"`
	Unknown            []string                  `json:"unknowns"`
	Currency           string                    `json:"currency"`
	Saving             *plan.Money               `json:"estimated_saving_cents,omitempty"`
}

// Evaluate compares the frozen capacity with independent observations on that watcher.
func Evaluate(p Proposal, e Evidence, asOf time.Time, marker *time.Time, preview bool) (Result, error) {
	if err := p.Validate(); err != nil {
		return Result{}, err
	}
	if e.HistoryID != p.HistoryID {
		return Result{}, errors.New("this proposal belongs to a different watcher history")
	}
	if !preview && (!e.From.Equal(p.Window.From) || !e.To.Equal(p.Window.To)) {
		return Result{}, errors.New("follow-up interval differs from the frozen proposal")
	}
	r := Result{Plan: p.Plan.Provider + "/" + p.Plan.ID, Model: p.Model, Catalogue: p.Plan.Catalogue, Capacity: p.Plan.Usable, Estimated: !p.Plan.Measured, Baseline: p.Baseline,
		BaselineBytes: p.Plan.Required.RAM, BaselineConfidence: p.Confidence, BaselineCoverage: p.Coverage, Cutoff: p.Cutoff, Window: e.Window, Zone: p.Zone, Mode: "independent follow-up",
		Workload: "operator-selected window", Provenance: e.Provenance, Coverage: e.Coverage, Samples: e.Samples, Expected: e.Expected, Decisive: e.Decisive,
		Currency: p.Plan.Currency, Saving: p.Plan.Saving, Unknown: []string{"Database performance with a smaller cache is unmeasured.", "Disk and transfer constraints use the frozen observations."},
		Verdict: "more_observation_needed", Next: "Check again after the critical window and the next watcher checkpoint.", Attribution: "Synchronized contributors unavailable."}
	if preview {
		r.Mode = "historical preview"
	}
	if p.Workload != "" {
		r.Workload = "selected workload (identifier redacted)"
	} else {
		e.Ran = true
		r.Provenance = "operator selected this observation window"
	}
	if marker != nil {
		if marker.Before(e.From) || !marker.Before(e.To) || marker.After(asOf) {
			return Result{}, errors.New("the operator marker must be inside the observed window and in the past")
		}
		e.Ran = true
		r.Provenance = "operator marker at " + marker.UTC().Format(time.RFC3339)
	}
	if m := e.Decisive; m != nil {
		if m.From.Before(e.From) || m.To.After(e.To) || !m.To.After(m.From) || (!preview && !m.From.After(p.Cutoff)) {
			return Result{}, errors.New("minute falls outside independent evidence")
		}
		if p.Plan.Usable > math.MaxInt64 || m.Required > math.MaxInt64 {
			return Result{}, errors.New("memory measurement exceeds the signed byte range")
		}
		margin := int64(p.Plan.Usable) - int64(m.Required)
		r.Margin = &margin
		r.DecisionWindow = &m.Window
	}
	if s := e.Selection; s != nil {
		r.Attribution = s.Attribution
		r.ContributorTime = &s.Time
		for i, c := range s.Contributors {
			c.ID = ""
			c.Name = fmt.Sprintf("Workload %d", i+1)
			r.Contributors = append(r.Contributors, c)
		}
	}
	switch {
	case e.Guard != nil:
		r.Verdict, r.Reason = "ruled_out", e.Guard.Reason
		w := investigate.Window{From: e.Guard.At, To: e.Guard.At.Add(time.Minute)}
		if !e.Guard.To.IsZero() {
			w.To = e.Guard.To
		}
		r.DecisionWindow = &w
	case r.Margin != nil && *r.Margin < 0:
		r.Verdict, r.Reason = "ruled_out", "The measured minute required more RAM than the candidate provides."
	case e.CPU > float64(p.Plan.VCPUs):
		r.Verdict, r.Reason = "ruled_out", "Observed CPU demand exceeds the candidate's vCPUs."
		w := investigate.Window{From: e.CPUAt, To: e.CPUAt.Add(time.Minute)}
		r.DecisionWindow = &w
	case e.Decisive == nil || e.Coverage < model.MinCoverage:
		r.Reason = "The critical window has less than 90% sample coverage."
	case asOf.Before(e.To):
		r.Reason = "The critical window is still open."
	case !e.Ran:
		r.Reason = "The requested workload has no verified run in this window."
	case p.Confidence == "low" || p.Coverage < model.MinCoverage:
		r.Reason = "The frozen baseline has low confidence. Freeze a new proposal after sufficient observation."
	case !p.GuardsKnown || !e.GuardKnown || !e.ModelKnown:
		r.Reason = "Some retained minutes lack necessary guard or kernel peak evidence."
	default:
		r.Verdict, r.Reason = "supported", "The candidate covered the observed workload under the frozen constraints."
		r.Next = "Attach the local report to the proposed change and review the remaining unknowns."
	}
	if r.Verdict == "ruled_out" {
		r.Next = "Keep the current capacity and review the deciding interval."
	}
	for _, u := range p.Plan.Unknown {
		r.Unknown = append(r.Unknown, "Baseline measurement unavailable: "+u+".")
	}
	return r, nil
}
