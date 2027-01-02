package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Replay each distinct input shape once on the Go host for a diagnostic
// only. Never mix the resulting time samples into the A/B comparison.
func auditSchedule() []trial {
	var out []trial
	for _, r := range schedule(false) {
		if r.Pair <= 2 && r.Version == "go" {
			r.Order = 1
			r.Version = "audit"
			out = append(out, r)
		}
	}
	return out
}

func auditResults(board, markers io.Reader, w io.Writer) error {
	pairs, err := pairsFrom(board)
	if err != nil {
		return err
	}
	d := json.NewDecoder(markers)
	d.DisallowUnknownFields()
	for _, t := range auditSchedule() {
		var row result
		if err = d.Decode(&row); err != nil {
			return err
		}
		if row.Trial != t {
			return errors.New("unexpected audit replay")
		}
		if err = row.check(); err != nil {
			return err
		}
		matched := 0
		for _, p := range pairs {
			if p.goHost.Trial.Mode != t.Mode || p.goHost.Trial.Task != t.Task {
				continue
			}
			for k, s := range row.Turns {
				if err = compare(s, p.goHost.Turns[k]); err != nil {
					return fmt.Errorf("marker comparison: %w", err)
				}
			}
			matched++
		}
		if matched != 4 {
			return errors.New("missing A/B matches for audit")
		}
		for k, s := range row.Turns {
			m := s.Marker
			if m == nil || (m.Kind != "fence" && m.Kind != "plain" && m.Kind != "other" && m.Kind != "tool-like") || m.Position < 1 || m.Position >= s.Outputs || m.Lag < 0 || m.Lag > s.LastText-s.First {
				return errors.New("invalid marker in replay")
			}
			fmt.Fprintf(w, "%s %s turn %d: %s position %d, %.3fs after first prediction, matches %d pairs\n", t.Mode, t.Task, k+1, m.Kind, m.Position, m.Lag, matched)
		}
	}
	if d.Decode(new(result)) != io.EOF {
		return errors.New("unexpected extra marker data")
	}
	return nil
}
