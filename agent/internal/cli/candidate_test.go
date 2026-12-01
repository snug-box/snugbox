package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"snugbox.dev/snugbox/agent/internal/candidate"
	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/plan"
)

func TestCandidateFilesAndReport(t *testing.T) {
	h := newHarness(t)
	start := time.Date(2026, 11, 8, 2, 0, 0, 0, time.UTC)
	w := investigate.Window{From: start, To: start.Add(time.Minute)}
	p := candidate.Proposal{Version: 1, Model: candidate.ModelVersion, HistoryID: "fixture", Cutoff: start.Add(-time.Hour), Baseline: investigate.Window{From: start.Add(-15 * 24 * time.Hour), To: start.Add(-time.Hour)}, Confidence: "high", Coverage: 1, GuardsKnown: true, Plan: plan.Assessment{ID: "test", Usable: 3584 * mib, Required: plan.Requirements{RAM: 3072 * mib}}, Window: w, Zone: "UTC", Workload: "secret.service"}
	path := filepath.Join(t.TempDir(), "proposal.json")
	if err := saveProposal(path, p); err != nil {
		t.Fatal(err)
	}
	if err := saveProposal(path, p); err == nil {
		t.Fatal("overwrote frozen proposal")
	}
	e := &candidate.Evidence{Window: w, HistoryID: p.HistoryID, GuardKnown: true, ModelKnown: true, Coverage: 1, Expected: 6, Samples: 6, Ran: true, Decisive: &candidate.Minute{Window: w, Required: 3840 * mib, Complete: true}}
	watcher := h.startWatcher(t, &fakeWatcher{evidence: e})
	h.expect(t, ExitOK, []string{"candidate", "check", path, "--json"}, "ruled_out")
	var r candidate.Result
	if err := json.Unmarshal(h.stdout.Bytes(), &r); err != nil || r.Margin == nil || *r.Margin != -int64(256*mib) {
		t.Fatalf("margin %v, %v", r.Margin, err)
	}
	h.expect(t, ExitOK, []string{"candidate", "check", path}, "-256.00 MiB", "3072.00 MiB")
	if strings.Contains(h.stdout.String(), "secret.service") {
		t.Fatal("workload ID in report")
	}
	for _, req := range watcher.asked() {
		if !strings.HasPrefix(req, "/v1/candidate-evidence?") {
			t.Fatal(req)
		}
	}
	if _, err := os.Stat(h.e.pauseFile); !os.IsNotExist(err) {
		t.Fatal("read-only check touched pause state")
	}
	again, err := loadProposal(path)
	if err != nil || again.Plan.Required.RAM != 3072*mib {
		t.Fatal(again, err)
	}
}
