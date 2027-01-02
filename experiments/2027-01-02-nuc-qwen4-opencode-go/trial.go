package main

import (
	"errors"
	"fmt"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type trial struct {
	Pair    int    `json:"pair"`
	Mode    string `json:"mode"`
	Task    string `json:"task"`
	Version string `json:"version"`
	Order   int    `json:"order"`
}

type result struct {
	Trial trial   `json:"trial"`
	Ready float64 `json:"ready_s"`
	Turns []stats `json:"turns"`
}

type marker struct {
	Kind     string  `json:"kind"`
	Position int     `json:"position"`
	Lag      float64 `json:"lag_s"`
}

type stats struct {
	Warmup       []float64 `json:"warmup,omitempty"`
	Marker       *marker   `json:"marker,omitempty"`
	Inputs       int       `json:"inputs"`
	Outputs      int       `json:"outputs"`
	Previous     int       `json:"previous"`
	LCP          int       `json:"lcp"`
	Skipped      int       `json:"skipped"`
	Slots        int       `json:"slots"`
	Reason       string    `json:"reason"`
	Proposed     *int      `json:"draft_proposed"`
	Accepted     *int      `json:"draft_accepted"`
	EOG          bool      `json:"eog"`
	InputSHA     string    `json:"input_sha"`
	Top2SHA      string    `json:"top2_sha"`
	ReceivedUnix float64   `json:"received_unix_s,omitempty"`
	ToHTTP       float64   `json:"to_http_s"`
	Encode       float64   `json:"encode_s"`
	Wait         float64   `json:"wait_s"`
	Setup        float64   `json:"setup_s"`
	First        float64   `json:"first_s"`
	FirstHTTP    float64   `json:"first_http_s"`
	Display      float64   `json:"display_s"`
	LastText     float64   `json:"last_text_s"`
	Last         float64   `json:"last_s"`
	Done         float64   `json:"done_s"`
	HTTP         float64   `json:"http_s"`
}

func (s stats) speed() float64     { return float64(s.Outputs-2) / (s.Last - s.First) }
func (s stats) speedText() float64 { return float64(s.Outputs-2) / (s.LastText - s.First) }
func (s stats) check(turn int) error {
	if s.Inputs <= 0 || s.Outputs <= 2 || !s.EOG || s.Slots != 2 || s.Reason == "" || s.Skipped < 0 || s.Skipped >= s.Inputs || (s.Previous == 0) != (turn == 0) {
		return errors.New("unexpected input, output, cache or stop")
	}
	if s.Proposed == nil || s.Accepted == nil || *s.Accepted < 0 || *s.Proposed < *s.Accepted {
		return errors.New("missing or invalid draft counters")
	}
	if !(s.First > 0 && s.First < s.LastText && s.LastText <= s.Last && s.Last <= s.Done && s.FirstHTTP >= s.First && s.HTTP >= s.FirstHTTP && s.ToHTTP >= 0 && s.Display >= s.ToHTTP+s.FirstHTTP-0.010) {
		return errors.New("inconsistent timestamps")
	}
	for _, d := range []string{s.InputSHA, s.Top2SHA} {
		if !q4.ValidDigest(d) || d == q4.Digest(nil) {
			return errors.New("missing digest")
		}
	}
	return nil
}

func compare(a, b stats) error {
	if a.Inputs != b.Inputs || a.InputSHA != b.InputSHA {
		return errors.New("different prompt tokens")
	}
	if a.Outputs != b.Outputs || a.Top2SHA != b.Top2SHA || a.EOG != b.EOG {
		return errors.New("different prediction tokens or scores")
	}
	if a.Skipped != b.Skipped || a.Reason != b.Reason || a.Slots != b.Slots || a.Previous != b.Previous || a.LCP != b.LCP {
		return errors.New("different cache conditions")
	}
	return nil
}

var prompts = map[string][2]string{
	"pilot": {
		"Without tools, write count_below_zero(values) in Python to count negative integers in a loop. Only plain code, no markdown, examples, tests or explanation.",
		"Rewrite it in Go as countBelowZero(values []int) int. Only plain Go code, no package, markdown, tools or explanation.",
	},
	"rises": {
		"ツールは使わず、整数列 values の隣り合う要素で直前より値が増えた回数を返す count_rises(values) をPythonで書いて。ループを使い、コードのみ。説明、Markdown、テストは不要。",
		"同じ処理をGoの countRises(values []int) int に書き換えて。コードのみ。パッケージ宣言、説明、Markdown、ツールは不要。",
	},
	"sign": {
		"Without tools, write count_sign_changes(values) in Python to count adjacent pairs of integers with opposite signs. Ignore pairs with a zero. Use a loop. Only plain code, no markdown, tests or explanation.",
		"Rewrite it in Go as countSignChanges(values []int) int. Only plain code, no package, markdown, tools or explanation.",
	},
}

func schedule(pilot bool) []trial {
	tasks := []string{"rises", "sign", "rises", "sign", "sign", "rises", "sign", "rises"}
	if pilot {
		tasks = []string{"pilot"}
	}
	var out []trial
	for i, task := range tasks {
		for m, mode := range []string{"chat", "agent"} {
			order := []string{"python", "go"}
			if ("ABBAABBA"[i] == 'B') != (m == 1) {
				order[0], order[1] = order[1], order[0]
			}
			for k, v := range order {
				out = append(out, trial{i + 1, mode, task, v, k + 1})
			}
		}
	}
	return out
}

func (r result) check() error {
	if r.Ready <= 0 || len(r.Turns) != 2 {
		return errors.New("incomplete launch")
	}
	for k, s := range r.Turns {
		if err := s.check(k); err != nil {
			return fmt.Errorf("turn %d: %w", k+1, err)
		}
	}
	return nil
}

// A TUI may redraw old content while the next request is in flight.
// Gate the new keyword on the first body event, never a role or heartbeat.
func (s stats) firstDisplay(candidates []float64) float64 {
	for _, at := range candidates {
		if at >= s.ToHTTP+s.FirstHTTP {
			return at
		}
	}
	return 0
}
