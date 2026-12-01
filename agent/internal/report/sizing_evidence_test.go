package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"snugbox.dev/snugbox/agent/internal/audit"
	"snugbox.dev/snugbox/agent/internal/collect"
	"snugbox.dev/snugbox/agent/internal/model"
)

func TestSizingEvidenceWorkedExample(t *testing.T) {
	r := shopResult(t)
	r.Summary = model.Summary{
		Start: r.Ended.Add(-14 * 24 * time.Hour), End: r.Ended, Samples: 120960,
		HardTotalMax: 2254857830, TotalQ999: 2791728742, MaxRise: 429496730, HotFileQ99: 644245094,
		HasPressure: true, Intervals: 120959,
	}
	r.Started = r.Summary.Start
	for _, extra := range []uint64{0, 600 * model.MiB} {
		if extra > 0 {
			r.Summary.PeakCurrentMax = model.GiB
			r.Summary.Workloads = map[string]model.WorkloadSummary{"fixture": {
				PeakAtEnd: true, HasPeak: true, CurrentMax: model.GiB, Peak: model.GiB + extra,
			}}
		}
		audit.Assemble(r, nil)
		var out bytes.Buffer
		if err := JSON(&out, r, "test"); err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Estimate struct {
				Need     uint64            `json:"need_bytes"`
				Headroom uint64            `json:"headroom_bytes"`
				Peak     uint64            `json:"peak_addition_bytes"`
				Cache    uint64            `json:"cache_bytes"`
				Snug     uint64            `json:"snug_bytes"`
				Rule     string            `json:"headroom_rule"`
				Inputs   map[string]uint64 `json:"inputs"`
			}
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		got := doc.Estimate
		if got.Need != 2791728742 || got.Cache != 322122547 || got.Headroom != 515396076+extra ||
			got.Peak != extra || got.Snug != got.Need+got.Headroom+got.Cache ||
			got.Inputs["base_headroom_bytes"] != 515396076 || got.Inputs["max_rise_bytes"] != 429496730 || got.Rule != "burst" {
			t.Fatalf("reported byte breakdown with peak addition %d: %+v", extra, got)
		}
		var term, md bytes.Buffer
		if err := Terminal(&term, r, "test", Painter{}, ""); err != nil {
			t.Fatal(err)
		}
		if err := Markdown(&md, r, "test"); err != nil {
			t.Fatal(err)
		}
		for name, view := range map[string]string{"terminal": term.String(), "markdown": md.String()} {
			if extra == 0 && (!strings.Contains(view, "3.38 GiB") || !strings.Contains(view, "2.6 need + 0.48 headroom + 0.3 cache")) {
				t.Errorf("%s lost the worked example", name)
			}
			if extra > 0 && !strings.Contains(view, "already included in headroom") {
				t.Errorf("%s lost the peak adjustment", name)
			}
		}
	}
}

func TestLongSparseWindowExplainsCoverage(t *testing.T) {
	e := model.Size(model.Summary{Start: time.Unix(0, 0), End: time.Unix(14*86400, 0), Gaps: 2 * 24 * time.Hour}, model.History{})
	if got := ConfidenceDetail(e); !strings.Contains(got, "90%") || !strings.Contains(got, "coverage") {
		t.Fatalf("sparse fortnight: %q", got)
	}
}

func TestGuardUnavailableIsNotAnAllClear(t *testing.T) {
	r := shopResult(t)
	r.Gaps = append(r.Gaps, collect.Gap{What: "/proc/vmstat", Why: "permission denied"})
	r.Estimate.Confidence = model.ConfidenceHigh
	if AllClear(r) != "" || r.Direction() != "keep_watching" || r.GuardSignals().OOM || r.GuardSignals().Swap {
		t.Fatal("unread counters presented as healthy")
	}
	r.Estimate.Upward.UndatedKills = 1
	if r.Direction() != "investigate_pressure" {
		t.Fatal("missing signals hid a verified kill")
	}
}
