package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"snugbox.dev/snugbox/agent/internal/audit"
	"snugbox.dev/snugbox/agent/internal/candidate"
	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/model"
	"snugbox.dev/snugbox/agent/internal/plan"
	"snugbox.dev/snugbox/agent/internal/report"
)

func TestCandidateFollowUp(t *testing.T) {
	for _, tc := range []struct {
		name, want              string
		high, omit, oom, coarse bool
	}{
		{"backup_shortfall", "ruled_out", true, false, false, false},
		{"backup_unobserved", "more_observation_needed", false, true, false, false},
		{"covered", "supported", false, false, false, false},
		{"oom", "ruled_out", false, false, true, false},
		{"coarse_shortfall", "ruled_out", true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "watch.db")
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = s.Close() }()
			start := time.Date(2026, 11, 8, 2, 0, 0, 0, time.UTC)
			if stamp := os.Getenv("SNUGBOX_FIXTURE_START"); stamp != "" {
				start, err = time.Parse(time.RFC3339, stamp)
				if err != nil || !start.Equal(start.Truncate(time.Minute)) {
					t.Fatalf("fixture start must be a whole RFC3339 minute: %q", stamp)
				}
			}
			cut := start.Add(-time.Hour)
			w := investigate.Window{From: start, To: start.Add(2 * time.Minute)}
			hid, err := s.Meta(ctx, "history_id")
			if err != nil {
				t.Fatal(err)
			}
			baseline := &audit.Result{Started: cut.Add(-14 * 24 * time.Hour), Ended: cut, Watched: true, Offline: true}
			baseline.Machine.MemTotal = 8 * model.GiB
			baseline.Summary = model.Summary{Start: baseline.Started, End: cut, Samples: 120961, HardTotalMax: 2560 * mib, TotalQ999: 2560 * mib, HasPressure: true, Intervals: 120960}
			audit.Assemble(baseline, nil)
			if baseline.Estimate.Snug != 3072*mib {
				t.Fatal(baseline.Estimate)
			}
			// 93% usable, rounded down by the production catalogue rule.
			pp := plan.Plan{ProviderID: "example", ID: "backup-4", Label: "Backup 4", RAM: (3584*mib*100 + 92) / 93, VCPUs: 2, Disk: 80 * model.GiB, Transfer: 2 << 40, Monthly: 2400, Available: true}
			baseline.Advice.Catalogue = &plan.Catalogue{Checked: "2026-11-01", Currency: "USD", Providers: []plan.Provider{{ID: "example", Name: "Example", RegionNote: "Demonstration region", Plans: []plan.Plan{pp}}}}
			baseline.Advice.Box = plan.Box{CPUQ95: 0.7, DiskUsed: 16 * model.GiB, EgressMonthly: 1 << 30}
			const backup = "/system.slice/private-backup.service"
			proposal, err := candidate.Freeze(baseline, pp, hid, cut, w, "UTC", backup)
			if err != nil {
				t.Fatal(err)
			}
			if proposal.Plan.Usable != 3584*mib || proposal.Plan.Saving != nil {
				t.Fatal(proposal.Plan)
			}
			frozen, err := json.Marshal(proposal)
			if err != nil {
				t.Fatal(err)
			}
			rec := s.NewRecorder(2, 4096)
			der := model.NewDeriver(4096)
			const app = "proc:worker"
			ws := map[string]model.Workload{backup: {ID: backup, Kind: model.KindService, Name: "private-backup.service"}, app: {ID: app, Kind: model.KindGroup, Name: "worker"}}
			for i := -12; i < 0; i++ {
				before := model.Sample{Time: start.Add(time.Duration(i) * 10 * time.Second), Box: model.BoxUsage{HasPressure: true, MemTotal: 8 * model.GiB}, Workloads: map[string]model.Usage{app: {Anon: 2560 * mib, Current: 2560 * mib}}}
				if err := rec.Add(ctx, before, der.Add(before), ws); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 12; i++ {
				if i == 6 {
					if err := rec.Flush(ctx); err != nil {
						t.Fatal(err)
					}
					if err := s.Close(); err != nil {
						t.Fatal(err)
					}
					s, err = Open(ctx, path)
					if err != nil {
						t.Fatal(err)
					}
					rec = s.NewRecorder(2, 4096)
					der = model.NewDeriver(4096)
				}
				smp := model.Sample{Time: start.Add(time.Duration(i) * 10 * time.Second), Box: model.BoxUsage{HasPressure: true, MemTotal: 8 * model.GiB, CPUTotal: uint64(i+1) * 100, CPUBusy: uint64(i+1) * 15}, Workloads: map[string]model.Usage{app: {Anon: 2560 * mib, Current: 2560 * mib}}}
				if i >= 6 && !tc.omit {
					hard := uint64(10) * mib
					if tc.high {
						hard = 3584*mib*10/11 - 2560*mib
					}
					smp.Workloads[backup] = model.Usage{Anon: hard, Current: hard}
				}
				if tc.oom && i >= 9 {
					smp.Box.OOMKills = 1
				}
				point := der.Add(smp)
				if err := rec.Add(ctx, smp, point, ws); err != nil {
					t.Fatal(err)
				}
				if i == 8 {
					if err := rec.Add(ctx, smp, point, ws); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := rec.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.coarse {
				if err := s.Prune(ctx, w.To.Add(3*24*time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.RecordCandidateGuards(ctx, start, model.Upward{}, true); err != nil {
				t.Fatal(err)
			}
			e, err := s.CandidateEvidence(ctx, w, cut, w.To, backup, 10*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			result, err := candidate.Evaluate(proposal, e, w.To, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			if result.Verdict != tc.want || e.Samples != 12 || e.Coverage != 1 {
				t.Fatalf("%s: %+v; evidence %+v", tc.name, result, e)
			}
			if tc.name == "covered" {
				if err := s.RecordCandidateGuards(ctx, start.Add(time.Minute), model.Upward{UndatedKills: 1}, true); err != nil {
					t.Fatal(err)
				}
				later, err := s.CandidateEvidence(ctx, w, cut, w.To.Add(24*time.Hour), backup, 10*time.Second)
				if err != nil || later.Guard == nil || !strings.Contains(later.Guard.Reason, "undated") {
					t.Fatalf("missing historical host guard: %+v, %v", later.Guard, err)
				}
			}
			if tc.high && (result.Margin == nil || *result.Margin != -int64(256*mib) || result.Decisive.Required != 3840*mib || !result.Decisive.From.Equal(start.Add(time.Minute))) {
				t.Fatalf("shortfall %+v", result)
			}
			if tc.coarse && len(result.Contributors) != 0 {
				t.Fatal("invented synchronized contributors")
			}
			again, _ := json.Marshal(proposal)
			if !bytes.Equal(frozen, again) || result.BaselineBytes != 3072*mib {
				t.Fatal("frozen baseline changed")
			}
			var md bytes.Buffer
			if err = candidate.Markdown(&md, result); err != nil {
				t.Fatal(err)
			}
			body, _ := json.MarshalIndent(result, "", "  ")
			if strings.Contains(string(body)+md.String(), backup) || strings.Contains(string(body)+md.String(), "private-backup") {
				t.Fatal("identifier leaked")
			}
			if tc.high && !strings.Contains(md.String(), "-256.00 MiB") {
				t.Fatal(md.String())
			}
			if dest := os.Getenv("SNUGBOX_FIXTURE_DIR"); dest != "" {
				if err := os.MkdirAll(dest, 0755); err != nil {
					t.Fatal(err)
				}
				for name, data := range map[string][]byte{tc.name + ".json": body, tc.name + ".md": md.Bytes()} {
					if err := os.WriteFile(filepath.Join(dest, name), data, 0644); err != nil {
						t.Fatal(err)
					}
				}
				timelines := map[string]investigate.Window{}
				if result.DecisionWindow != nil {
					timelines[tc.name+"-minute"] = *result.DecisionWindow
				}
				if tc.name == "backup_shortfall" {
					timelines["current"] = w
					timelines["previous"] = investigate.Window{From: start.Add(-2 * time.Minute), To: start}
					timelines["backup"] = investigate.Window{From: start.Add(time.Minute), To: w.To}
					timelines["before-backup"] = investigate.Window{From: start, To: start.Add(time.Minute)}
				}
				for name, period := range timelines {
					timeline, err := s.Timeline(ctx, period, nil, 10*time.Second)
					if err != nil {
						t.Fatal(err)
					}
					var points []investigate.Selection
					for _, point := range timeline.Points {
						detail, err := s.Timeline(ctx, period, &point.Time, 10*time.Second)
						if err != nil {
							t.Fatal(err)
						}
						points = append(points, *detail.Selected)
					}
					v := struct {
						Timeline investigate.Timeline    `json:"timeline"`
						Details  []investigate.Selection `json:"details"`
					}{timeline, points}
					b, err := json.MarshalIndent(v, "", "  ")
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dest, name+".json"), b, 0644); err != nil {
						t.Fatal(err)
					}
				}
				if tc.name == "backup_shortfall" {
					save := func(name string, v any) {
						t.Helper()
						b, err := json.MarshalIndent(v, "", "  ")
						if err != nil {
							t.Fatal(err)
						}
						if err = os.WriteFile(filepath.Join(dest, name), b, 0644); err != nil {
							t.Fatal(err)
						}
					}
					save("plans.json", []plan.Assessment{proposal.Plan})
					baseline.Machine.Hostname = "sample-server"
					audit.Assemble(baseline, nil)
					var a bytes.Buffer
					if err := report.JSON(&a, baseline, "local demonstration"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dest, "audit.json"), a.Bytes(), 0644); err != nil {
						t.Fatal(err)
					}
					view, err := s.Timeline(ctx, w, nil, 10*time.Second)
					if err != nil {
						t.Fatal(err)
					}
					b, _ := json.MarshalIndent(view, "", "  ")
					if err := os.WriteFile(filepath.Join(dest, "timeline.json"), b, 0644); err != nil {
						t.Fatal(err)
					}

					baseline.History.Now = cut
					baseline.History.Kills = []time.Time{cut.Add(-time.Hour)}
					audit.Assemble(baseline, nil)
					a.Reset()
					if err := report.JSON(&a, baseline, "local demonstration"); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dest, "blocked-audit.json"), a.Bytes(), 0644); err != nil {
						t.Fatal(err)
					}
				}
			}
			if dest := os.Getenv("SNUGBOX_PRIVATE_FIXTURE_DIR"); dest != "" && tc.name == "backup_shortfall" {
				if err := os.MkdirAll(dest, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dest, "proposal.json"), frozen, 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", filepath.Join(dest, "fixture.db")); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
