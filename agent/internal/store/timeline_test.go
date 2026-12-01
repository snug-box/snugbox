package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/model"
)

func TestTimelineSynchronizedPeak(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	start := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	end := start.Add(time.Minute)
	w := investigate.Window{From: start, To: end}
	ws := map[string]model.Workload{
		"container:old":   {ID: "container:old", Name: "app", Kind: model.KindContainer},
		"container:new":   {ID: "container:new", Name: "app", Kind: model.KindContainer},
		"/backup.service": {ID: "/backup.service", Name: "backup.service", Kind: model.KindService},
	}
	record := func(rec *Recorder, at time.Time, id string, a, b uint64) {
		t.Helper()
		sample := model.Sample{Time: at, Workloads: map[string]model.Usage{id: {Anon: a * model.MiB}, "/backup.service": {Anon: b * model.MiB}}}
		p := model.NewDeriver(4096).Add(sample)
		if err := rec.Add(ctx, sample, p, ws); err != nil {
			t.Fatal(err)
		}
	}
	rec := s.NewRecorder(2, 4096)
	record(rec, start, "container:old", 600, 100)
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
	record(rec, start, "container:old", 600, 100)
	record(rec, start.Add(50*time.Second), "container:new", 100, 500)
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.Timeline(ctx, w, nil, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Points) != 2 || got.Samples != 2 || got.Expected != 6 || len(got.Gaps) != 1 || got.Selected == nil ||
		*got.Selected.WorkloadHard != 700*model.MiB || got.Selected.Contributors[0].ID != "container:old" || got.Selected.Contributors[0].Hard != 600*model.MiB {
		t.Fatalf("peak %+v, selection %+v", got, got.Selected)
	}
	at := start.Add(50 * time.Second)
	later, err := s.Timeline(ctx, w, &at, 10*time.Second)
	if err != nil || later.Selected.Contributors[0].Hard != 500*model.MiB || later.Selected.Contributors[1].ID != "container:new" {
		t.Fatalf("replacement: %+v, %v", later, err)
	}
	if dest := os.Getenv("SNUGBOX_FIXTURE_DIR"); dest != "" {
		if err := os.MkdirAll(dest, 0755); err != nil {
			t.Fatal(err)
		}
		b, err := json.MarshalIndent(struct {
			Timeline investigate.Timeline    `json:"timeline"`
			Details  []investigate.Selection `json:"details"`
		}{got, []investigate.Selection{*got.Selected, *later.Selected}}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dest, "peak.json"), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Prune(ctx, start.Add(7*time.Hour)); err != nil {
		t.Fatal(err)
	}
	expired, err := s.Timeline(ctx, w, nil, 10*time.Second)
	if err != nil || expired.Selected == nil || len(expired.Selected.Contributors) != 0 {
		t.Fatalf("expired attribution: %+v, %v", expired, err)
	}
	if err := s.Prune(ctx, start.Add(3*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	coarse, err := s.Timeline(ctx, w, nil, 10*time.Second)
	if err != nil || coarse.Resolution != 60 || coarse.Selected == nil || coarse.Selected.WorkloadHard != nil || coarse.Samples != 2 {
		t.Fatalf("coarse history: %+v, %v", coarse, err)
	}
}
