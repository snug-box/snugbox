package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"snugbox.dev/snugbox/agent/internal/candidate"
	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/model"
)

// CandidateEvidence sizes closed minutes. At the watcher's cadence a minute
// contains at most 60 distinct seconds, so its nearest-rank p99 and p99.9
// are exactly its maxima. Every term belongs to that same model interval.
func (s *Store) CandidateEvidence(ctx context.Context, w investigate.Window, cutoff, now time.Time, workload string, cadence time.Duration) (candidate.Evidence, error) {
	e := candidate.Evidence{Window: w, GuardKnown: true, ModelKnown: true, Provenance: "No retained observation verifies the requested workload."}
	if err := w.Validate(); err != nil {
		return e, err
	}
	if w.To.Sub(w.From) > candidate.MaxCriticalWindow || !w.From.After(cutoff) || len(workload) > 1024 {
		return e, errors.New("invalid critical window or workload")
	}
	var err error
	e.HistoryID, err = s.Meta(ctx, "history_id")
	if err != nil {
		return e, err
	}
	seconds := max(int64(1), int64(cadence/time.Second))
	e.Expected = (w.To.Unix() - w.From.Unix() + seconds - 1) / seconds
	end := min(w.To.Unix(), now.Unix())
	rows, err := s.db.QueryContext(ctx, `SELECT t,samples,hard_max,total_max,hot_max,rise_max,psi_full_us,has_psi,swapin_intervals,intervals,oom_kills,
		peak_sum,peak_sampled,guard_mask,uncal_max,cpu_max FROM box_1m WHERE t>=? AND t<=? ORDER BY t`, w.From.Unix(), end-60)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	all := model.Summary{Start: w.From, End: w.To, HasPressure: true}
	for rows.Next() {
		var t, psi int64
		var peak, comp, guards, uncal sql.NullInt64
		var cpu sql.NullFloat64
		var m model.Summary
		if err := rows.Scan(&t, &m.Samples, &m.HardTotalMax, &m.TotalQ999, &m.HotFileQ99, &m.MaxRise, &psi, &m.HasPressure, &m.SwapInIntervals, &m.Intervals, &m.OOMKills, &peak, &comp, &guards, &uncal, &cpu); err != nil {
			return e, err
		}
		m.Start = time.Unix(t, 0).UTC()
		m.End = m.Start.Add(time.Minute)
		if uncal.Int64 < 0 || peak.Int64 < 0 || comp.Int64 < 0 {
			return e, errors.New("negative memory in retained candidate evidence")
		}
		m.UncalibratedHotQ99 = uint64(uncal.Int64)
		complete := peak.Valid && comp.Valid && guards.Valid && uncal.Valid
		// A trailing rise could have started before the proposal existed.
		// Leave that term out of the lower bound in this one boundary minute.
		if !cutoff.IsZero() && m.Start.Sub(cutoff) < model.RiseWindow {
			if m.MaxRise != 0 {
				complete = false
			}
			m.MaxRise = 0
		}
		measured := model.SizeWithPeaks(m, model.History{Now: m.End}, uint64(peak.Int64), uint64(comp.Int64))
		if e.Decisive == nil || measured.Snug > e.Decisive.Required {
			e.Decisive = &candidate.Minute{Window: investigate.Window{From: m.Start, To: m.End}, Required: measured.Snug, Complete: complete}
		}
		e.ModelKnown = e.ModelKnown && complete
		e.GuardKnown = e.GuardKnown && guards.Valid && guards.Int64 == 7 && m.Intervals > 0
		e.Samples += min(int64(m.Samples), (60+seconds-1)/seconds)
		all.HasPressure = all.HasPressure && m.HasPressure
		all.PressureFull += time.Duration(psi) * time.Microsecond
		all.Intervals += m.Intervals
		all.SwapInIntervals += m.SwapInIntervals
		if m.OOMKills > 0 && e.Guard == nil {
			e.Guard = &candidate.Guard{At: m.Start, Reason: "The original host recorded an out-of-memory kill in this minute."}
		}
		if cpu.Valid && m.Intervals <= 19 && cpu.Float64 > e.CPU {
			e.CPU = cpu.Float64
			e.CPUAt = m.Start
		}
	}
	if err := rows.Err(); err != nil {
		return e, err
	}
	if err := rows.Close(); err != nil {
		return e, err
	}
	e.Coverage = min(1, float64(e.Samples)/float64(e.Expected))
	if err := s.hostGuards(ctx, &e, cutoff, time.Unix(end, 0)); err != nil {
		return e, err
	}
	if e.Decisive == nil {
		e.ModelKnown = false
		e.GuardKnown = false
		return e, nil
	}
	u := model.Size(all, model.History{Now: w.To}).Upward
	if e.Guard == nil && u.Swapping() {
		e.Guard = &candidate.Guard{At: w.From, To: w.To, Reason: "Swap-in occurred in at least half of the observed intervals."}
	}
	if e.Guard == nil && u.Pressure() {
		e.Guard = &candidate.Guard{At: w.From, To: w.To, Reason: "Full memory pressure exceeded the model threshold during the observed window."}
	}
	if workload != "" {
		const raw = `SELECT EXISTS(SELECT 1 FROM wl_10s WHERE wid=(SELECT id FROM workload WHERE key=?) AND t>=? AND t<?)`
		const hour = `SELECT EXISTS(SELECT 1 FROM wl_1h WHERE wid=(SELECT id FROM workload WHERE key=?) AND t>=? AND t<=? AND samples>0)`
		if err = s.db.QueryRowContext(ctx, raw, workload, w.From.Unix(), end).Scan(&e.Ran); err != nil {
			return e, err
		}
		if e.Ran {
			e.Provenance = "Synchronized samples of the requested workload identity."
		} else {
			if err = s.db.QueryRowContext(ctx, hour, workload, w.From.Unix(), end-3600).Scan(&e.Ran); err != nil {
				return e, err
			}
			if e.Ran {
				e.Provenance = "A retained hourly workload sketch entirely inside the critical window."
			}
		}
	}
	view, err := s.Timeline(ctx, e.Decisive.Window, nil, cadence)
	e.Selection = view.Selected
	return e, err
}

// RecordCandidateGuards preserves the model's host-wide assessment, including
// since-boot pressure and undated OOMs that a later minute cannot reconstruct.
func (s *Store) RecordCandidateGuards(ctx context.Context, at time.Time, u model.Upward, known bool) error {
	var reason string
	switch {
	case u.Kills():
		reason = "The host audit recorded recent or undated out-of-memory kills."
	case u.Pressure():
		reason = "The host audit recorded sustained memory pressure."
	case u.Swapping():
		reason = "The host audit recorded repeated swap-in."
	}
	_, err := s.db.ExecContext(ctx, "INSERT OR IGNORE INTO candidate_guard(t,reason,known) VALUES(?,?,?)", at.Unix(), reason, known)
	return err
}

func (s *Store) hostGuards(ctx context.Context, e *candidate.Evidence, cutoff, end time.Time) error {
	// Allow an analysis on the watcher's five-minute schedule to span the
	// start of a short critical window. Exclude all pre-proposal analyses.
	const freshness = 6 * time.Minute
	since := max(e.From.Add(-freshness).Unix(), cutoff.Unix()+1)
	const query = `SELECT t,reason,known FROM candidate_guard WHERE t>=
		COALESCE((SELECT MAX(t) FROM candidate_guard WHERE t>=? AND t<=?),?) AND t<? ORDER BY t`
	rows, err := s.db.QueryContext(ctx, query, since, e.From.Unix(), e.From.Unix(), end.Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	last := e.From
	seen := false
	for rows.Next() {
		var t int64
		var reason string
		var known bool
		if err := rows.Scan(&t, &reason, &known); err != nil {
			return err
		}
		at := time.Unix(t, 0).UTC()
		e.GuardKnown = e.GuardKnown && known && at.Sub(last) <= freshness
		if reason != "" && e.Guard == nil {
			start := max(t, e.From.Unix()) / 60 * 60
			e.Guard = &candidate.Guard{At: time.Unix(max(start, e.From.Unix()), 0).UTC(), To: time.Unix(min(start+60, e.To.Unix()), 0).UTC(), Reason: reason + " Recorded at " + at.Format(time.RFC3339) + "."}
		}
		last = at
		seen = true
	}
	e.GuardKnown = e.GuardKnown && seen && end.Sub(last) <= freshness
	return rows.Err()
}
