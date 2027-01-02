package nucq4

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

func (r *Receipt) line() string {
	var points [2]int
	copy(points[:], r.Points)
	return fmt.Sprintf("Q4 SESSION LAST %d %d %d %d %d %s",
		r.LCP, r.Skipped, points[0], points[1], r.Bytes, r.Reason)
}

// Advance extends the last private checkpoint on this connection by 16
// positions. The last input is real history, not padding. Its one prediction
// is discarded. Never open/retry a connection or fall back to a cold ASK.
func (b *Board) Advance(ctx context.Context, ids, previous []int, req Reservation, saved *Receipt) (*Receipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	base := len(ids) - 17
	if !req.valid(len(ids)) || req.End != len(ids) || base < 32 || base%16 != 0 ||
		saved == nil || !slices.Equal(saved.Points, Points(base+1, req.Slots)) ||
		len(previous) <= base || !slices.Equal(previous[:base], ids[:base]) ||
		ValidateQuestion(ids, 1) != nil {
		return nil, errors.New("invalid idle prefix")
	}
	if !b.busy.CompareAndSwap(false, true) {
		return nil, ErrBusy
	}
	defer b.busy.Store(false)
	q := b.q
	if !b.Persistent || q == nil || b.hello.Pages != Pages || q.Log != nil {
		return nil, errors.New("no private idle connection")
	}
	timeout := q.Timeout
	q.Timeout = min(timeout, b.timeout())
	defer func() { q.Timeout = timeout }()
	if err := q.Check("Q4 SESSION LAST", saved.line()); err != nil {
		b.drop(false)
		return nil, err
	}
	// From the reservation until DONE and LAST, even an interrupted
	// request must drain and publish its new checkpoint before yielding.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result, err := q.decode(Request{IDs: ids, Limit: 1, Session: &req}, true)
	if err == nil {
		err = q.CheckState(b.hello, false)
	}
	if err != nil {
		b.drop(false)
		return nil, err
	}
	next := result.Receipt
	if next == nil || next.Reason != "hit" || next.Skipped != base ||
		next.LCP > len(previous) || !slices.Equal(ids[:next.LCP], previous[:next.LCP]) ||
		next.LCP < min(len(ids), len(previous)) && ids[next.LCP] == previous[next.LCP] {
		return nil, errors.New("idle restore mismatch")
	}
	return next, nil
}
