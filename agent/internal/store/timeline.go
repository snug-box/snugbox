package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"snugbox.dev/snugbox/agent/internal/investigate"
	"snugbox.dev/snugbox/agent/internal/model"
)

const timelineColumns = 240

// Timeline reads committed rows in a single snapshot. Each display bucket
// retains one observation and its timestamp. Independent bucket maxima cannot
// establish a simultaneous workload breakdown.
func (s *Store) Timeline(ctx context.Context, window investigate.Window, at *time.Time, cadence time.Duration) (investigate.Timeline, error) {
	out := investigate.Timeline{Window: window, Cadence: max(1, int64(cadence/time.Second)), Points: []investigate.Point{}, Gaps: []investigate.Window{}}
	if err := window.Validate(); err != nil {
		return out, err
	}
	if at != nil && (at.Before(window.From) || !at.Before(window.To) || at.Nanosecond() != 0) {
		return out, errors.New("the selection must lie within the window at whole-second precision")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	var first sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT MIN(t) FROM box_10s").Scan(&first); err != nil {
		return out, err
	}
	from, end := window.From.Unix(), window.To.Unix()
	// If history starts inside this window, prefer raw readings when no
	// older minute row survived. An empty leading edge is a coverage gap.
	var older bool
	if first.Valid && from < first.Int64 {
		err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM box_1m WHERE t >= ? AND t+60 <= ?)", from, min(first.Int64, end)).Scan(&older)
		if err != nil {
			return out, err
		}
	}
	raw := first.Valid && end > first.Int64 && !older
	out.Resolution = 60
	query := "SELECT t,hard_max,total_max,NULL,samples FROM box_1m WHERE t >= ? AND t <= ? ORDER BY t"
	last := end - 60
	if raw {
		out.Resolution = out.Cadence
		query = "SELECT t,hard,total,hard-kother,1 FROM box_10s WHERE t >= ? AND t <= ? ORDER BY t"
		last = end - 1
	}
	out.Bucket = max(out.Resolution, (end-from+timelineColumns-1)/timelineColumns)
	out.Expected = (end - from + out.Cadence - 1) / out.Cadence
	rows, err := tx.QueryContext(ctx, query, from, last)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var best *investigate.Point
	var lastBucket int64 = -1
	coveredUntil := from
	for rows.Next() {
		var point investigate.Point
		var t, n int64
		if err := rows.Scan(&t, &point.HostHard, &point.WorkingSet, &point.WorkloadHard, &n); err != nil {
			return out, err
		}
		point.Time = time.Unix(t, 0).UTC()
		if t > coveredUntil {
			out.Gaps = appendGap(out.Gaps, coveredUntil, t, out.Resolution)
		}
		coveredUntil = min(end, t+out.Resolution)
		out.Samples += min(n, (out.Resolution+out.Cadence-1)/out.Cadence)
		bucket := (t - from) / out.Bucket
		if bucket != lastBucket {
			out.Points = append(out.Points, point)
			lastBucket = bucket
		} else if pointDemand(point) > pointDemand(out.Points[len(out.Points)-1]) {
			out.Points[len(out.Points)-1] = point
		}
		if at == nil {
			if best == nil || pointDemand(point) > pointDemand(*best) {
				best = &point
			}
		} else if t == at.Unix() || (!raw && t < at.Unix() && at.Unix() < t+out.Resolution) {
			best = &point
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := rows.Close(); err != nil {
		return out, err
	}
	out.Gaps = appendGap(out.Gaps, coveredUntil, end, out.Resolution)
	out.Coverage = min(1, float64(out.Samples)/float64(out.Expected))
	if best != nil {
		out.Selected = &investigate.Selection{Point: *best, Contributors: []investigate.Contributor{}, Attribution: "Only minute maxima and independent hourly workload summaries remain. Simultaneous contributions are unavailable."}
		if raw {
			if err := contributorsAt(ctx, tx, out.Selected); err != nil {
				return out, err
			}
		}
	}
	return out, tx.Commit()
}

func pointDemand(p investigate.Point) uint64 {
	if p.WorkloadHard != nil {
		return *p.WorkloadHard
	}
	return p.HostHard
}

func appendGap(gaps []investigate.Window, from, to, resolution int64) []investigate.Window {
	if to-from >= resolution {
		return append(gaps, investigate.Window{From: time.Unix(from, 0).UTC(), To: time.Unix(to, 0).UTC()})
	}
	return gaps
}

func contributorsAt(ctx context.Context, tx *sql.Tx, sel *investigate.Selection) error {
	const limit = 100
	rows, err := tx.QueryContext(ctx, `SELECT w.key,w.kind,w.name,p.hard,p.ws,p.hot,p.cur
		FROM wl_10s p JOIN workload w ON w.id=p.wid WHERE p.t=? ORDER BY p.hard DESC,w.key LIMIT ?`, sel.Time.Unix(), limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c investigate.Contributor
		if err := rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Hard, &c.WorkingSet, &c.Hot, &c.Current); err != nil {
			return err
		}
		if len(sel.Contributors) == limit {
			sel.Truncated = true
			break
		}
		if c.Kind == string(model.KindGroup) {
			c.Hot = nil
		}
		sel.Contributors = append(sel.Contributors, c)
	}
	sel.Attribution = "Workloads observed at this timestamp. Services identify units and process groups identify programs."
	if len(sel.Contributors) == 0 {
		sel.Attribution = "No synchronized workload rows remain for this timestamp. Hourly maxima cannot identify contributors."
	}
	return rows.Err()
}
