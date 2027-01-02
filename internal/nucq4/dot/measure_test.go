package dot

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"github.com/ieee0824/pi-llm/internal/nucq4/internal/testboard"
)

type frame = [2]string

func trialFrames(mode, hz int) []frame {
	cmd := fmt.Sprint("Q4 DOT ", mode)
	return []frame{{cmd, cmd}, {"Q4 DOT", cmd}, {"CLOCK", "CLOCK" + strings.Repeat(fmt.Sprint(" ", hz/50), 5)}}
}

// Exercise the actual host loop with the published timing counters. The
// simulated guest also checks the order and the mandatory reset on failure.
func TestMicroControl(t *testing.T) {
	data := archive(t)
	for _, bad := range []bool{false, true} {
		t.Run(fmt.Sprintf("wrongGuard=%v", bad), func(t *testing.T) {
			const empty = "Q4 STATUS 1 1 0 491 0 32897838496 1 0"
			state := frame{"VSTATE", q4.State}
			status := frame{"Q4 STATUS", empty}
			steps := []frame{{"", "READY pillm-nuc/1"}, {"PING", "PONG"}, {"CAPS", "RAM 1"}, state, status,
				{"Q4 CHECK", "Q4 CHECK 80 1"}, state, status, {"Q4 OPT", "Q4 OPT 2 0"}, {"Q4 DOT", "Q4 DOT 0"},
				{"Q4 QSA", "Q4 QSA 7"}, {"Q4 OPT 2 7", "Q4 OPT 2 7"}}
			for _, m := range data.Micro {
				steps = append(steps, trialFrames(m.Mode, m.Hz)...)
				line := fmt.Sprintf("Q4 TEST x-tvfast 4 dot %d %s shape=%s prep=%d dot=%s", 4*microRows, info(m.Stats), vector(m.Shape), m.Prep, vector(m.Dot))
				steps = append(steps, frame{"Q4 TEST x-tvfast 4 dot", line})
				if bad {
					steps = append(steps, frame{"VSTATE", q4.State + " 0"})
					break
				}
				steps = append(steps, state)
			}
			steps = append(steps, frame{"Q4 OPT 2 0", "Q4 OPT 2 0"}, frame{"Q4 DOT", "Q4 DOT 0"}, state, status)
			if !bad {
				steps = append(steps, frame{"DETACH", "DETACHED"})
			}
			path := filepath.Join(t.TempDir(), "micro.json")
			err := micro(context.Background(), path, io.Discard, func(context.Context, time.Duration) (*q4.Channel, error) {
				return q4.NewChannel(testboard.Connect(t, steps...)), nil
			})
			if (err != nil) != bad {
				t.Fatalf("unexpected error %v", err)
			}
			var rows []microRow
			if err = load(path, &rows); err != nil {
				t.Fatal(err)
			}
			if (bad && len(rows) != 0) || (!bad && !reflect.DeepEqual(rows, data.Micro)) {
				t.Fatalf("incorrect saved results, %d rows", len(rows))
			}
		})
	}
}

// Exercise both paths with synthetic tokens and the full 248,320-score
// response. Only the public counters come from the saved run.
func TestMeasureModelProtocol(t *testing.T) {
	samples := archive(t).Samples[dev]
	for _, index := range []int{1, 5} {
		saved := samples[index]
		t.Run(fmt.Sprintf("audit=%v", saved.Audit), func(t *testing.T) {
			req := q4.Request{IDs: make([]int, saved.Inputs), Limit: saved.Limit, Scores: true}
			var reply strings.Builder
			fmt.Fprintln(&reply, "Q4 START", saved.Inputs, saved.Limit)
			for i := range saved.Inputs - 1 {
				fmt.Fprintln(&reply, "Q4 INPUT", i)
			}
			for i := range saved.Predictions {
				fmt.Fprintln(&reply, "Q4 TOKEN", saved.Inputs-1+i, "0 1 00000000 00000000")
			}
			fmt.Fprintln(&reply, "Q4 END", saved.Predictions, 0, sum(saved.Stats.Entered))
			zeros := strings.Repeat("0", 512*8)
			for i := 0; i < q4.VocabSize; i += 512 {
				fmt.Fprintln(&reply, "Q4 SCORES", i, zeros)
			}
			reply.WriteString("Q4 DONE")
			mode := "Q4 MODE " + q4.Fast + " 4 0"
			if saved.Audit {
				mode = "Q4 MODE " + q4.Fast + " 4 1"
			}
			steps := append(trialFrames(saved.Variant, saved.Hz),
				frame{mode, mode}, frame{"Q4 MODE", mode}, frame{"Q4 PREFILL mix4", "Q4 PREFILL mix4 0 0"},
				frame{q4.AppendIDs("Q4 ASK 64 1", req.IDs), reply.String()},
				frame{"VSTATE", q4.State}, frame{"Q4 STATUS", "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0"},
				frame{"Q4 LAST", "Q4 LAST " + q4.Fast + " 4 " + info(saved.Stats)},
				frame{"Q4 MEMORY", fmt.Sprint("Q4 MEMORY 491 32897839104 1 ", saved.Free, " 4096")},
				frame{"Q4 DOT", fmt.Sprint("Q4 DOT ", saved.Variant)}, frame{"Q4 OPT", "Q4 OPT 2 770000"},
				frame{"Q4 SESSION LAST", q4.NoSession}, frame{"Q4 PREFIX", "Q4 PREFIX 0 0 0 0"}, frame{"Q4 BATCH", "Q4 BATCH 16 127"})
			for _, p := range []struct {
				key string
				ns  []int
			}{
				{"OPT LAST", saved.Opt}, {"DOT LAST", saved.Dot}, {"PHASE", saved.Phase}, {"DECODE LAST", saved.Decode},
				{"BATCH LAST", saved.Batch}, {"EXPERT LAST", saved.Experts}, {"EMIT LAST", saved.Emit}, {"QSA LAST", saved.QSA},
			} {
				cmd := "Q4 " + p.key
				steps = append(steps, frame{cmd, cmd + " " + strings.Trim(fmt.Sprint(p.ns), "[]")})
			}
			q := q4.NewChannel(testboard.Connect(t, steps...))
			h := q4.Hello{Status: q4.Status{Pages: q4.Pages, Wide: 1, Checked: 1}, State: q4.State}
			r, a, err := measure(q, h, dev, req, step{saved.Round, saved.Variant})
			if err != nil {
				t.Fatal(err)
			}
			if err = r.validate(); err != nil {
				t.Fatal(err)
			}
			if len(a.Scores) != q4.VocabSize*4 || r.First != q4.Digest(make([]byte, q4.VocabSize*4)) {
				t.Fatal("bad score dump")
			}
			saved.First, saved.Top2 = r.First, r.Top2
			saved.FirstS, saved.TotalS, saved.DecodeS, saved.TPS = r.FirstS, r.TotalS, r.DecodeS, r.TPS
			if !reflect.DeepEqual(r, saved) {
				t.Fatal("incorrect counters")
			}
		})
	}
}
