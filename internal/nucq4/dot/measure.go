package dot

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func clock(q *q4.Channel) (int, error) {
	x, err := q.Counts("CLOCK", 5)
	if err != nil {
		return 0, err
	}
	slices.Sort(x)
	if x[2] <= 1000000 || x[2] >= 1000000000 || x[0] == 0 || float64(x[4])/float64(x[0]) >= 1.1 {
		return 0, errors.New("unstable TSC")
	}
	return x[2] * 50, nil
}
func parseStats(line string, audit bool) (stats, error) {
	var s stats
	fields := strings.Split(line, " ")
	keys := []string{"ids", "jobs", "work", "entered", "restored", "ticks", "total"}
	dst := []any{&s.IDs, &s.Jobs, &s.Work, &s.Entered, &s.Restored, &s.Ticks, &s.Total}
	if audit {
		keys = append(keys, "logits", "routes")
	}
	if len(keys) != len(fields) {
		return s, errors.New("missing CPU statistics")
	}
	for i, k := range keys {
		v, ok := strings.CutPrefix(fields[i], k+"=")
		if !ok {
			return s, fmt.Errorf("expected %s in CPU statistics", k)
		}
		switch k {
		case "logits":
			s.Logits = v
		case "routes":
			s.Routes = v
		default:
			if strings.Contains(v, "null") || json.Unmarshal([]byte(v), dst[i]) != nil {
				return s, fmt.Errorf("bad %s value", k)
			}
		}
	}
	return s, s.validate(audit)
}
func selectDot(q *q4.Channel, mode int) error {
	cmd := fmt.Sprint("Q4 DOT ", mode)
	if err := q.Set(cmd); err != nil {
		return err
	}
	return q.Check("Q4 DOT", cmd)
}
func setMode(q *q4.Channel, audit bool) error {
	cmd := "Q4 MODE " + q4.Fast + " 4 0"
	if audit {
		cmd = "Q4 MODE " + q4.Fast + " 4 1"
	}
	if err := q.Set(cmd); err != nil {
		return err
	}
	if err := q.Check("Q4 MODE", cmd); err != nil {
		return err
	}
	return q.Check("Q4 PREFILL mix4", "Q4 PREFILL mix4 0 0")
}
func ready(q *q4.Channel, h q4.Hello) error {
	if h.Pages != q4.Pages || h.Wide != 1 || h.Checked != 1 || h.State != q4.State {
		return errors.New("need a fully resident, checked model")
	}
	for _, p := range [][2]string{
		{"Q4 SESSION", "Q4 SESSION 1 2"}, {"Q4 SMP", "Q4 SMP 2"}, {"Q4 MODE", "Q4 MODE " + q4.Fast + " 4 0"},
		{"Q4 QSA", "Q4 QSA 7"}, {"Q4 OPT", "Q4 OPT 2 770000"}, {"Q4 SPEC", "Q4 SPEC 0"},
		{"Q4 SESSION LAST", q4.NoSession}, {"Q4 INDEX", "Q4 INDEX 1 2051"}, {"Q4 DOT", "Q4 DOT 0"},
	} {
		if err := q.Check(p[0], p[1]); err != nil {
			return err
		}
	}
	if g, err := q.Prefill(""); err != nil {
		return err
	} else if g.Name != "mix4" {
		return errors.New("require mix4 prefill")
	}
	if p, err := q.Prefix(""); err != nil {
		return err
	} else if !p.Enabled {
		return errors.New("unexpected prefix state")
	}
	return nil
}
func tokenDigest(tokens []q4.Prediction) string {
	// Historical records use [id, runner-up, hex score, hex runner-up].
	var b bytes.Buffer
	b.WriteByte('[')
	for i, t := range tokens {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `[%d,%d,"%08x","%08x"]`, t.ID, t.Second, t.Score, t.RunnerUp)
	}
	b.WriteByte(']')
	return q4.Digest(b.Bytes())
}
func modelStats(q *q4.Channel, h q4.Hello, answer *q4.Result, audit bool) (stats, error) {
	if err := q.CheckState(h, false); err != nil {
		return stats{}, err
	}
	line, err := q.Ask("Q4 LAST")
	if err != nil {
		return stats{}, err
	}
	tail, ok := strings.CutPrefix(line, "Q4 LAST "+q4.Fast+" 4 ")
	if !ok {
		return stats{}, errors.New("unexpected Q4 LAST plan")
	}
	s, err := parseStats(tail, audit)
	if err != nil {
		return stats{}, err
	}
	if sum(s.Entered) != answer.Calls {
		return stats{}, errors.New("wrong vector call count")
	}
	return s, nil
}
func measure(q *q4.Channel, h q4.Hello, name string, req q4.Request, s step) (row, *q4.Result, error) {
	r := row{Case: name, Audit: s.round == 0, Inputs: len(req.IDs), InputHash: inputs[name].digest, Limit: req.Limit, Mode: "16-127", Round: s.round, Variant: s.variant}
	if err := selectDot(q, s.variant); err != nil {
		return r, nil, err
	}
	hz, err := clock(q)
	if err != nil {
		return r, nil, err
	}
	r.Hz = hz
	if err = setMode(q, r.Audit); err != nil {
		return r, nil, err
	}
	a, err := q.Decode(req)
	if err != nil {
		return r, nil, err
	}
	r.Stats, err = modelStats(q, h, a, r.Audit)
	if err != nil {
		return r, nil, err
	}
	mem, err := q.Memory(q4.Pages)
	if err != nil {
		return r, nil, err
	}
	if mem.Runtime != 1 {
		return r, nil, errors.New("runtime lost")
	}
	for _, pair := range [][2]string{
		{"Q4 DOT", fmt.Sprint("Q4 DOT ", s.variant)}, {"Q4 OPT", "Q4 OPT 2 770000"},
		{"Q4 SESSION LAST", q4.NoSession}, {"Q4 PREFIX", "Q4 PREFIX 0 0 0 0"}, {"Q4 BATCH", "Q4 BATCH 16 127"},
	} {
		if err = q.Check(pair[0], pair[1]); err != nil {
			return r, nil, err
		}
	}
	for _, entry := range []struct {
		cmd string
		n   int
		dst *[]int
	}{
		{"OPT LAST", 8, &r.Opt}, {"DOT LAST", 3, &r.Dot}, {"PHASE", 6, &r.Phase}, {"DECODE LAST", 13, &r.Decode},
		{"BATCH LAST", 6, &r.Batch}, {"EXPERT LAST", 3, &r.Experts}, {"EMIT LAST", 4, &r.Emit}, {"QSA LAST", 4, &r.QSA},
	} {
		*entry.dst, err = q.Counts("Q4 "+entry.cmd, entry.n)
		if err != nil {
			return r, nil, err
		}
	}
	r.Predictions, r.Visible, r.EOG = len(a.Tokens), a.Visible(), a.EOG
	r.FirstS, r.TotalS, r.DecodeS, r.TPS = a.Times[0], a.Total, a.DecodeSeconds(), a.Speed()
	r.First, r.Top2, r.Free = q4.Digest(a.Scores), tokenDigest(a.Tokens), mem.Free
	return r, a, nil
}
func execute(ctx context.Context, q *q4.Channel, h q4.Hello, folder, name string, req q4.Request, winner int, prior *row, raw []byte, out io.Writer) ([]row, error) {
	var rows []row
	var ref *q4.Result
	for _, s := range schedule(name, winner) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fmt.Fprint(out, time.Now().Format(time.RFC3339), " ", name, " ", s.round, " ", s.variant, " ")
		r, a, err := measure(q, h, name, req, s)
		if err != nil {
			return nil, err
		}
		rows = append(rows, r)
		if err = save(filepath.Join(folder, "run.partial"), rows); err != nil {
			return nil, err
		}
		if err = r.validate(); err != nil {
			return nil, err
		}
		if ref == nil {
			if prior != nil {
				if err = r.match(*prior); err != nil {
					return nil, err
				}
				if !bytes.Equal(raw, a.Scores) {
					return nil, errors.New("changed first logits since primary series")
				}
			}
			ref = a
			if err = q4.WriteNew(filepath.Join(folder, "first.f32"), a.Scores); err != nil {
				return nil, err
			}
		} else {
			if err = r.match(rows[0]); err != nil {
				return nil, err
			}
			if !bytes.Equal(ref.Scores, a.Scores) || !slices.Equal(ref.Tokens, a.Tokens) {
				return nil, errors.New("different predictions or first score payload")
			}
		}
		m := r.metrics()
		fmt.Fprintf(out, "%.3f ms target %.3f ms Q8 %.3f tok/s %v\n", m["target_ms"], m["q8_ms"], r.TPS, r.Dot)
	}
	return rows, check(rows, name, winner)
}

func parseMicro(line string, s step, hz int) (microRow, error) {
	r := microRow{Trial: s.round, Mode: s.variant, Hz: hz}
	bad := errors.New("bad Q8 micro response")
	body, ok := strings.CutPrefix(line, fmt.Sprintf("Q4 TEST x-tvfast 4 dot %d ", 4*microRows))
	if !ok {
		return r, bad
	}
	info, tail, ok := strings.Cut(body, " shape=")
	if !ok {
		return r, bad
	}
	shape, tail, ok := strings.Cut(tail, " prep=")
	if !ok {
		return r, bad
	}
	prep, dot, ok := strings.Cut(tail, " dot=")
	if !ok || strings.Contains(tail+shape, "null") || json.Unmarshal([]byte(shape), &r.Shape) != nil || json.Unmarshal([]byte(dot), &r.Dot) != nil {
		return r, bad
	}
	var err error
	r.Prep, err = strconv.Atoi(prep)
	if err != nil {
		return r, bad
	}
	r.Stats, err = parseStats(info, false)
	if err != nil {
		return r, err
	}
	return r, r.validate()
}

const guideDigest = "be8886a4390e68d07c6408b29efaa7d31a74482604dec86bb3d4b501cde79c32"

func prime(v *q4.Vocab, path string) (q4.Request, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return q4.Request{}, err
	}
	if q4.Digest(b) != guideDigest {
		return q4.Request{}, errors.New("wrong public tool list")
	}
	ids, err := v.Encode(string(b)+"\nuser: Return only the number 8.", 1)
	if err != nil {
		return q4.Request{}, err
	}
	end := len(ids) - len(suffix)
	if !q4.PublicGuide(ids, end) || !slices.Equal(ids[end:], suffix) {
		return q4.Request{}, errors.New("unexpected tool prefix")
	}
	var key [16]byte
	rand.Read(key[:])
	req := q4.Request{IDs: ids, Limit: 1, Session: &q4.Reservation{Scope: fmt.Sprintf("%x", key), End: end, Slots: 2, Guide: true}}
	return req, nil
}
