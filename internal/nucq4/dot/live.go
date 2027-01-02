package dot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// Configuration changes are scoped to one board connection. Never replay
// a generation or issue cleanup over a transport known to have failed.
func micro(ctx context.Context, path string, out io.Writer, open q4.OpenFunc) error {
	if err := q4.WriteNew(path, []byte("[]\n")); err != nil {
		return err
	}
	b := q4.Board{Timeout: 120 * time.Second, Open: open}
	return b.With(ctx, func(q *q4.Channel, h q4.Hello) (err error) {
		if h.Pages != 0 {
			return errors.New("synthetic trials need a checked, empty guest")
		}
		for _, pair := range [][2]string{{"Q4 OPT", "Q4 OPT 2 0"}, {"Q4 DOT", "Q4 DOT 0"}, {"Q4 QSA", "Q4 QSA 7"}} {
			if err = q.Check(pair[0], pair[1]); err != nil {
				return err
			}
		}
		if err = q.Set("Q4 OPT 2 7"); err != nil {
			return err
		}
		defer func() {
			if q4.TransportError(err) {
				return
			}
			e := q.Set("Q4 OPT 2 0")
			if e == nil {
				e = q.Check("Q4 DOT", "Q4 DOT 0")
			}
			if e == nil {
				e = q.CheckState(h, false)
			}
			err = errors.Join(err, e)
		}()
		var rows []microRow
		for _, s := range order() {
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = selectDot(q, s.variant); err != nil {
				return err
			}
			hz, e := clock(q)
			if e != nil {
				return e
			}
			line, e := q.Ask("Q4 TEST x-tvfast 4 dot")
			if e != nil {
				return e
			}
			r, e := parseMicro(line, s, hz)
			if e != nil {
				return e
			}
			if err = q.Check("VSTATE", h.State); err != nil {
				return err
			}
			rows = append(rows, r)
			if err = save(path, rows); err != nil {
				return err
			}
			fmt.Fprintf(out, "%d %d %.2f us per 2048-column projection\n", s.round, s.variant, float64(r.Shape[2])*1e6/(4*float64(hz)))
		}
		return nil
	})
}

func selectControl(name, control string, digits bool) (int, *row, []byte, error) {
	if name == dev {
		if control != "" || digits {
			return 0, nil, nil, errors.New("development takes no control")
		}
		return 0, nil, nil, nil
	}
	if control == "" {
		return 0, nil, nil, errors.New("require a completed development series")
	}
	rows, _, err := readCase(control)
	if err != nil {
		return 0, nil, nil, err
	}
	winner, _, _, err := choose(rows)
	if err != nil || !digits {
		return winner, nil, nil, err
	}
	if winner == 1 {
		return 0, nil, nil, errors.New("primary already includes the packed kernel")
	}
	var prior *row
	var scores []byte
	for _, key := range names[1:] {
		rows, raw, err := readCase(filepath.Join(filepath.Dir(filepath.Clean(control)), key))
		if err != nil {
			return 0, nil, nil, err
		}
		if err = check(rows, key, winner); err != nil {
			return 0, nil, nil, err
		}
		if key == name {
			prior = &rows[0]
			scores = raw
		}
	}
	if prior == nil {
		return 0, nil, nil, errors.New("unknown comparison")
	}
	return 1, prior, scores, nil
}
func reset(q *q4.Channel, h q4.Hello) error {
	if err := selectDot(q, 0); err != nil {
		return err
	}
	if err := setMode(q, false); err != nil {
		return err
	}
	if _, err := q.Prefix("ON"); err != nil {
		return err
	}
	if err := q.Check("Q4 SESSION LAST", q4.NoSession); err != nil {
		return err
	}
	if err := q.Check("Q4 DOT", "Q4 DOT 0"); err != nil {
		return err
	}
	return q.CheckState(h, false)
}
func bench(ctx context.Context, root, name, folder, control string, digits bool, out io.Writer) error {
	winner, prior, scores, err := selectControl(name, control, digits)
	if err != nil {
		return err
	}
	v, err := q4.OpenVocab(root, false)
	if err != nil {
		return err
	}
	req, err := sample(v, name)
	if err != nil {
		return err
	}
	if err = q4.NewDir(folder); err != nil {
		return err
	}
	b := q4.Board{Timeout: 45 * time.Second}
	var rows []row
	err = b.With(ctx, func(q *q4.Channel, h q4.Hello) (err error) {
		if err = ready(q, h); err != nil {
			return err
		}
		if err = q.Check("Q4 GUIDE", "Q4 GUIDE 1 256 0"); err != nil {
			return err
		}
		if err = q.Check("Q4 PREFIX", "Q4 PREFIX 1 0 0 0"); err != nil {
			return err
		}
		if err = q.PreferBatch(); err != nil {
			return err
		}
		if err = q.Check("Q4 BATCH", "Q4 BATCH 16 127"); err != nil {
			return err
		}
		defer func() {
			if !q4.TransportError(err) {
				err = errors.Join(err, reset(q, h))
			}
		}()
		if err = q.Check("Q4 PREFIX OFF", "Q4 PREFIX 0 0 0 0"); err != nil {
			return err
		}
		rows, err = execute(ctx, q, h, folder, name, req, winner, prior, scores, out)
		return err
	})
	if err != nil {
		return err
	}
	if err = os.Rename(filepath.Join(folder, "run.partial"), filepath.Join(folder, "samples.json")); err != nil {
		return err
	}
	if name == dev {
		selected, n, pass, err := choose(rows)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "winner, wins, supported", selected, n, pass)
	}
	fmt.Fprintln(out, "Q4_DOTS_OK", name, len(rows))
	return nil
}

func warm(q *q4.Channel, h q4.Hello, req q4.Request) (err error) {
	if err = q.Check("Q4 SESSION CLEAR", "Q4 SESSION CLEARED"); err != nil {
		return err
	}
	defer func() {
		if !q4.TransportError(err) {
			err = errors.Join(err, q.Check("Q4 SESSION CLEAR", "Q4 SESSION CLEARED"))
		}
	}()
	a, err := q.Decode(req)
	if err != nil {
		return err
	}
	if a.Receipt == nil || len(a.Tokens) != 1 || a.Receipt.Skipped != 0 {
		return errors.New("unexpected public guide creation")
	}
	if _, err = modelStats(q, h, a, false); err != nil {
		return err
	}
	g, err := q.Prefill("")
	if err != nil {
		return err
	}
	n := len(req.IDs) - 1
	if g != (q4.Groups{Name: "mix4", Two: n % 4 / 2, Four: n / 4}) {
		return errors.New("public guide input grouping")
	}
	counters, err := q.Counts("Q4 DECODE LAST", 13)
	if err != nil {
		return err
	}
	opt, err := q.Counts("Q4 OPT LAST", 8)
	if err != nil {
		return err
	}
	if sum(opt[:6]) != counters[1] {
		return errors.New("public guide Q8 partition")
	}
	return nil
}
func restore(ctx context.Context, root, path string) error {
	v, err := q4.OpenVocab(root, false)
	if err != nil {
		return err
	}
	req, err := prime(v, path)
	if err != nil {
		return err
	}
	b := q4.Board{Timeout: 45 * time.Second}
	return b.With(ctx, func(q *q4.Channel, h q4.Hello) error {
		if err := ready(q, h); err != nil {
			return err
		}
		if err := q.Check("Q4 BATCH", "Q4 BATCH 16 127"); err != nil {
			return err
		}
		ok, resident, err := q.Guide()
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("guest does not support the public guide")
		}
		if !resident {
			if err = warm(q, h, req); err != nil {
				return err
			}
		}
		if err = setMode(q, false); err != nil {
			return err
		}
		if err = q.Check("Q4 GUIDE", "Q4 GUIDE 1 256 1"); err != nil {
			return err
		}
		if err = ready(q, h); err != nil {
			return err
		}
		return q.CheckState(h, false)
	})
}
