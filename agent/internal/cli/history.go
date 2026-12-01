package cli

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/spf13/cobra"

	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/report"
)

func newHistory(e *env) *cobra.Command {
	var from, to, selected string
	var compare, asJSON bool
	cmd := &cobra.Command{Use: "history", Short: "Inspect synchronized host and workload memory from the watcher", Args: cobra.NoArgs}
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		window, err := historyWindow(from, to)
		if err != nil {
			return usageError(cmd, err)
		}
		var at *time.Time
		if selected != "" {
			t, err := time.Parse(time.RFC3339, selected)
			if err != nil {
				return usageError(cmd, err)
			}
			at = &t
		}
		current, err := e.watcher.Timeline(cmd.Context(), window, at)
		if err != nil {
			return err
		}
		view := struct {
			Current        investigate.Timeline  `json:"current"`
			Previous       *investigate.Timeline `json:"previous,omitempty"`
			HostHardChange *int64                `json:"host_hard_change_bytes,omitempty"`
		}{Current: current}
		if compare {
			duration := window.To.Sub(window.From)
			prior := investigate.Window{From: window.From.Add(-duration), To: window.From}
			if at != nil {
				t := at.Add(-duration)
				at = &t
			}
			old, err := e.watcher.Timeline(cmd.Context(), prior, at)
			if err != nil {
				return err
			}
			view.Previous = &old
			if old.Selected != nil && current.Selected != nil {
				nowBytes, previousBytes := current.Selected.HostHard, old.Selected.HostHard
				if nowBytes > math.MaxInt64 || previousBytes > math.MaxInt64 {
					return fmt.Errorf("host memory exceeds the signed byte range")
				}
				d := int64(nowBytes) - int64(previousBytes)
				view.HostHardChange = &d
			}
		}
		if asJSON {
			return json.NewEncoder(e.stdout).Encode(view)
		}
		for _, period := range []*investigate.Timeline{&view.Current, view.Previous} {
			if period == nil {
				continue
			}
			fmt.Fprintf(e.stdout, "%s to %s · %d s resolution · %.1f%% coverage\n", period.From.Format(time.RFC3339), period.To.Format(time.RFC3339), period.Resolution, period.Coverage*100)
			if period.Selected == nil {
				fmt.Fprintln(e.stdout, "No retained observation for this selection.")
				continue
			}
			s := period.Selected
			fmt.Fprintf(e.stdout, "%s · %s host hard memory\n%s\n", s.Time.Format(time.RFC3339), report.GiB(s.HostHard), s.Attribution)
			for _, c := range s.Contributors {
				fmt.Fprintf(e.stdout, "  %s  %s  %s\n", report.MiB(c.Hard), c.Kind, c.ID)
			}
		}
		if view.HostHardChange != nil {
			fmt.Fprintf(e.stdout, "Change in selected host hard memory: %+d bytes\n", *view.HostHardChange)
		}
		return nil
	}
	cmd.Flags().StringVar(&from, "from", "", "start of the window with RFC3339 timezone offset")
	cmd.Flags().StringVar(&to, "to", "", "exclusive end of the window with RFC3339 timezone offset")
	cmd.Flags().StringVar(&selected, "at", "", "select an observation instead of the peak")
	cmd.Flags().BoolVar(&compare, "compare", false, "also inspect the preceding window of the same duration")
	cmd.Flags().BoolVar(&asJSON, "json", false, "write the timeline and selection as JSON")
	return cmd
}

func historyWindow(from, to string) (investigate.Window, error) {
	start, err := time.Parse(time.RFC3339, from)
	if err != nil {
		return investigate.Window{}, fmt.Errorf("invalid --from: %w", err)
	}
	end, err := time.Parse(time.RFC3339, to)
	if err != nil {
		return investigate.Window{}, fmt.Errorf("invalid --to: %w", err)
	}
	w := investigate.Window{From: start, To: end}
	return w, w.Validate()
}
