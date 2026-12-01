package candidate

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Markdown renders the redacted result also emitted by the JSON exporter.
func Markdown(out io.Writer, r Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Candidate plan check\n\n**%s** · %s\n\n%s\n\n", strings.ReplaceAll(r.Verdict, "_", " "), r.Mode, r.Reason)
	fmt.Fprintf(&b, "| Evidence | Observation |\n| --- | --- |\n| Candidate | %s |\n| Usable RAM | %.2f MiB |\n| Frozen requirement | %.2f MiB |\n", r.Plan, float64(r.Capacity)/(1<<20), float64(r.BaselineBytes)/(1<<20))
	show := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	fmt.Fprintf(&b, "| Baseline | %s to %s, %s confidence at %.1f%% coverage |\n| Evidence cutoff | %s |\n| Critical window | %s to %s (%s) |\n| Workload | %s. %s |\n| Coverage | %d of %d expected samples (%.1f%%) |\n", show(r.Baseline.From), show(r.Baseline.To), r.BaselineConfidence, r.BaselineCoverage*100, show(r.Cutoff), show(r.Window.From), show(r.Window.To), r.Zone, r.Workload, r.Provenance, r.Samples, r.Expected, r.Coverage*100)
	if m := r.Decisive; m != nil && r.Margin != nil {
		fmt.Fprintf(&b, "| Worst supported minute | %s to %s |\n| Required RAM | %.2f MiB |\n| Margin | %+.2f MiB |\n", show(m.From), show(m.To), float64(m.Required)/(1<<20), float64(*r.Margin)/(1<<20))
	}
	if w := r.DecisionWindow; w != nil {
		fmt.Fprintf(&b, "| Deciding interval | %s to %s |\n", show(w.From), show(w.To))
	}
	fmt.Fprintf(&b, "| Model and catalogue | %s, bundled prices checked %s |\n", r.Model, r.Catalogue)
	if r.Saving != nil {
		fmt.Fprintf(&b, "| Estimated monthly difference | %.2f %s |\n", float64(*r.Saving)/100, r.Currency)
	}
	fmt.Fprintf(&b, "\n%s\n", r.Attribution)
	for _, c := range r.Contributors {
		fmt.Fprintf(&b, "\n- %s (%s) used %.2f MiB hard memory.", c.Name, c.Kind, float64(c.Hard)/(1<<20))
	}
	fmt.Fprintf(&b, "\n\n## Remaining unknowns\n\n")
	for _, u := range r.Unknown {
		fmt.Fprintf(&b, "- %s\n", u)
	}
	fmt.Fprintf(&b, "\n%s\n", r.Next)
	_, err := io.WriteString(out, b.String())
	return err
}
