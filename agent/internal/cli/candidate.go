package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"snugbox.dev/snugbox/agent/internal/candidate"
	"snugbox.dev/snugbox/agent/internal/investigate"
)

func newCandidate(e *env) *cobra.Command {
	parent := &cobra.Command{Use: "candidate", Short: "Check a frozen plan against a later workload cycle", RunE: groupRunE}
	var from, to, zone, workload string
	freeze := &cobra.Command{Use: "freeze provider/plan proposal.json", Short: "Save a private, read-only plan proposal", Args: cobra.ExactArgs(2)}
	freeze.RunE = func(cmd *cobra.Command, args []string) error {
		w, err := historyWindow(from, to)
		if err != nil {
			return usageError(cmd, err)
		}
		ctx := cmd.Context()
		st, err := e.watcher.Status(ctx)
		if err != nil {
			return err
		}
		r, err := e.watcher.Result(ctx)
		if err != nil {
			return err
		}
		p, err := r.Advice.Catalogue.Lookup(args[0])
		if err != nil {
			return usageError(cmd, err)
		}
		proposal, err := candidate.Freeze(r, p, st.HistoryID, time.Now(), w, zone, workload)
		if err != nil {
			return err
		}
		if err := saveProposal(args[1], proposal); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "Saved %s. Check after %s.\n", args[1], w.To.Format(time.RFC3339))
		return nil
	}
	freeze.Flags().StringVar(&from, "from", "", "start of the next critical window, RFC3339")
	freeze.Flags().StringVar(&to, "to", "", "exclusive end of the next critical window, RFC3339")
	freeze.Flags().StringVar(&zone, "timezone", "UTC", "operator's IANA timezone")
	freeze.Flags().StringVar(&workload, "workload", "", "exact watcher workload ID to verify")
	var asJSON bool
	var marker, previewFrom string
	check := &cobra.Command{Use: "check proposal.json", Short: "Evaluate later evidence and print a redacted local report", Args: cobra.ExactArgs(1)}
	check.RunE = func(cmd *cobra.Command, args []string) error {
		p, err := loadProposal(args[0])
		if err != nil {
			return err
		}
		var preview *investigate.Window
		if previewFrom != "" {
			t, err := time.Parse(time.RFC3339, previewFrom)
			if err != nil {
				return usageError(cmd, err)
			}
			w := investigate.Window{From: t, To: t.Add(p.Window.To.Sub(p.Window.From))}
			if w.To.After(p.Cutoff) {
				return usageError(cmd, errors.New("a historical preview must finish by the frozen cutoff"))
			}
			preview = &w
		}
		var ran *time.Time
		if marker != "" {
			t, err := time.Parse(time.RFC3339, marker)
			if err != nil {
				return usageError(cmd, err)
			}
			ran = &t
		}
		r, err := checkCandidate(cmd.Context(), e, p, preview, ran)
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(e.stdout).Encode(r)
		}
		return candidate.Markdown(e.stdout, r)
	}
	check.Flags().BoolVar(&asJSON, "json", false, "write the same redacted result as JSON")
	check.Flags().StringVar(&marker, "ran-at", "", "operator-confirmed workload run timestamp with offset")
	check.Flags().StringVar(&previewFrom, "preview-from", "", "inspect an earlier window as a historical preview")
	parent.AddCommand(freeze, check)
	return parent
}

func checkCandidate(ctx context.Context, e *env, p candidate.Proposal, preview *investigate.Window, marker *time.Time) (candidate.Result, error) {
	w, cut := p.Window, p.Cutoff
	if preview != nil {
		w, cut = *preview, time.Time{}
	}
	observation, err := e.watcher.CandidateEvidence(ctx, w, cut, p.Workload)
	if err != nil {
		return candidate.Result{}, err
	}
	return candidate.Evaluate(p, observation, time.Now(), marker, preview != nil)
}

// Publish a fully written proposal without replacing a previous baseline.
func saveProposal(path string, p candidate.Proposal) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".snugbox-proposal-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func loadProposal(path string) (candidate.Proposal, error) {
	var p candidate.Proposal
	f, err := os.Open(filepath.Clean(path)) // #nosec G304 -- the operator explicitly names the local proposal to read.
	if err != nil {
		return p, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil {
		return p, err
	}
	if len(raw) > 65536 {
		return p, errors.New("proposal exceeds 64 KiB")
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, err
	}
	return p, p.Validate()
}
