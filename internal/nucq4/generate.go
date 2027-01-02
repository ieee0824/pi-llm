package nucq4

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

func (q *Channel) Last(name string, n int) ([]int, error) {
	cmd := "Q4 " + name + " LAST"
	s, err := q.Ask(cmd)
	if err != nil || s == "ERROR Q4 no stats" {
		return nil, err
	}
	return Numbers(s, cmd, n)
}
func (q *Channel) DraftCounts() ([]int, error) {
	a, err := q.Last("SPEC", 4)
	if err != nil {
		return nil, err
	}
	if a == nil || a[0] >= MaxOutput || a[1] >= MaxOutput || a[2] != a[0]+3*a[1] || a[3] > a[2] || a[0]+a[1]+a[3] >= MaxOutput {
		return nil, errors.New("invalid speculative counts")
	}
	return a, nil
}

func (q *Channel) Generate(req Request, o Options) (*Result, error) {
	if err := ValidateQuestion(req.IDs, req.Limit); err != nil {
		return nil, err
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	four := !o.Baseline && (o.Threads == 0 || o.Threads == 4)
	if req.Session != nil && (!req.Session.valid(len(req.IDs)) || !four || o.NoPrefix) {
		return nil, errors.New("invalid generation session")
	}
	if req.Drafter != nil {
		if !four || o.Spec != "" || o.Prefill != "" && o.Prefill != "mix4" {
			return nil, errors.New("小型モデルの先読みには4スレッドと mix4 が必要です")
		}
		if o.Q8 != "" {
			o.Prefill = "mix4"
		}
	}
	prev, next := -1, slices.Index(SpecModes, o.Spec)
	if next >= 0 {
		var err error
		prev, err = q.Spec()
		if err != nil {
			return nil, err
		}
		if prev < 0 {
			return nil, errors.New("先読みに対応したEFIが必要です")
		}
	}
	mode, method, err := q.Configure(o)
	if err != nil {
		return nil, err
	}
	var head Prefix
	var groups Groups
	if mode.SMP == 2 && four {
		action := "ON"
		if o.NoPrefix {
			action = "OFF"
		}
		head, err = q.Prefix(action)
		if err != nil {
			return nil, err
		}
		if head.Supported {
			if method == "" {
				method = "pair4"
			}
			groups, err = q.Prefill(method)
			if err != nil {
				return nil, err
			}
		}
	}
	if groups.Name == "" && method != "" && method != "off" {
		return nil, errors.New("unsupported prefill")
	}
	if (next >= 0 || req.Drafter != nil) && groups.Name != "mix4" {
		return nil, errors.New("先読みには mix4 が必要です")
	}
	setSpec := func(v int) error { return q.Set(fmt.Sprint("Q4 SPEC ", v)) }
	if prev != next {
		if err = setSpec(next); err != nil {
			if !TransportError(err) {
				_ = setSpec(prev)
			}
			return nil, err
		}
	}
	r, err := q.Decode(req)
	if prev != next && (err == nil || !TransportError(err)) {
		if restore := setSpec(prev); err == nil {
			err = restore
		}
	}
	if err != nil {
		return nil, err
	}
	if req.Drafter != nil {
		r.Draft, err = q.DraftCounts()
		if err != nil {
			return nil, err
		}
	}
	if head.Supported {
		head, err = q.Prefix("")
		if err != nil {
			return nil, err
		}
		if !head.Supported || head.Enabled == o.NoPrefix || head.Skipped >= len(req.IDs) || o.NoPrefix && head.Skipped != 0 {
			return nil, errors.New("prefix changed")
		}
		r.Prefix = head
	}
	if groups.Name != "" {
		skipped := head.Skipped
		if r.Receipt != nil {
			if skipped > 0 {
				return nil, errors.New("overlapping session and prefix")
			}
			skipped = r.Receipt.Skipped
		}
		n := len(req.IDs) - 1 - skipped
		if strings.HasSuffix(method, "4") {
			groups.Four = n / 4
			n %= 4
		}
		if method != "off" {
			groups.Two = n / 2
		}
		got, err := q.Prefill("")
		if err != nil {
			return nil, err
		}
		if got != groups {
			return nil, errors.New("入力の分担数が一致しません")
		}
	}
	return r, nil
}

func (b *Board) Generate(ctx context.Context, v *Vocab, req Request, o Options, emit func(string)) (*Result, error) {
	if len(v.Pieces) != VocabSize {
		return nil, errors.New("missing token pieces")
	}
	if err := ValidateQuestion(req.IDs, req.Limit); err != nil {
		return nil, err
	}
	if err := o.Validate(); err != nil {
		return nil, err
	}
	renderer := Renderer{Emit: emit}
	req.OnTokenID = func(id int) { renderer.Push(v.Pieces[id]) }
	var result *Result
	err := b.With(ctx, func(q *Channel, h Hello) error {
		if h.Pages != Pages {
			return errors.New("Qwen4 upload incomplete")
		}
		var err error
		result, err = q.Generate(req, o)
		if err != nil {
			return err
		}
		return q.Check("VSTATE", h.State)
	})
	if err != nil {
		return nil, err
	}
	renderer.Finish()
	return result, nil
}
func (b *Board) Clear(ctx context.Context, conversation bool) error {
	return b.With(ctx, func(q *Channel, h Hello) error {
		if h.Pages != Pages {
			return errors.New("Qwen4 upload incomplete")
		}
		if conversation {
			if _, err := q.ClearSession(); err != nil {
				return err
			}
		} else {
			mode, err := q.Mode()
			if err != nil {
				return err
			}
			p, err := q.Prefix("")
			if err != nil {
				return err
			}
			if mode.SMP != 2 || !p.Supported {
				return errors.New("共通部分の保存に対応したEFIが必要です")
			}
			if p, err = q.Prefix("CLEAR"); err != nil {
				return err
			}
			if p != (Prefix{Supported: true}) {
				return errors.New("共通部分を消去できません")
			}
		}
		return q.CheckState(h, false)
	})
}
