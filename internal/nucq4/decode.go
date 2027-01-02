package nucq4

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type Drafter interface {
	Prime([]int)
	Propose(committed []int, remaining int) []int
	Ahead()
}

type Request struct {
	IDs       []int
	Limit     int
	Scores    bool
	Narrow    bool
	Session   *Reservation
	Drafter   Drafter
	OnTokenID func(int)
	Progress  func()
}

type Prediction struct {
	ID, Second      int
	Score, RunnerUp uint32
}
type Result struct {
	Tokens        []Prediction
	Times         []float64
	Started, Done time.Time
	Total         float64
	Calls         int
	EOG           bool
	Scores        []byte
	Receipt       *Receipt
	Prefix        Prefix
	Draft         []int
}

func (r *Result) Visible() int {
	if r.EOG {
		return len(r.Tokens) - 1
	}
	return len(r.Tokens)
}
func (r *Result) DecodeSeconds() float64 {
	if len(r.Times) < 2 {
		return 0
	}
	return r.Times[len(r.Times)-1] - r.Times[0]
}
func (r *Result) Speed() float64 {
	if r.Visible() < 2 || r.DecodeSeconds() <= 0 {
		return 0
	}
	return float64(r.Visible()-1) / r.DecodeSeconds()
}

func IsEOG(id int) bool {
	switch id {
	case 248044, 248046, 248063, 248064, 248065:
		return true
	}
	return false
}

func validIDs(ids []int) bool {
	for _, id := range ids {
		if id < 0 || id >= VocabSize {
			return false
		}
	}
	return true
}
func ValidateQuestion(ids []int, limit int) error {
	if limit < 1 || limit > MaxOutput || len(ids) < 1 || len(ids) > MaxContext+1-limit || !validIDs(ids) {
		return ErrBounds
	}
	return nil
}

func parseToken(line string, pos int) (Prediction, error) {
	var t Prediction
	f := strings.Split(line, " ")
	bad := errors.New("invalid token frame")
	if len(f) != 7 || f[0] != "Q4" || f[1] != "TOKEN" || f[2] != strconv.Itoa(pos) {
		return t, bad
	}
	for i, dst := range []*int{&t.ID, &t.Second} {
		v, err := strconv.Atoi(f[3+i])
		if err != nil || v < 0 || v >= VocabSize || f[3+i] != strconv.Itoa(v) {
			return t, bad
		}
		*dst = v
	}
	for i, dst := range []*uint32{&t.Score, &t.RunnerUp} {
		s := f[i+5]
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil || len(s) != 8 || strings.ToLower(s) != s || v&0x7f800000 == 0x7f800000 {
			return t, bad
		}
		*dst = uint32(v)
	}
	a, b := math.Float32frombits(t.Score), math.Float32frombits(t.RunnerUp)
	if t.ID == t.Second || a < b || a == b && t.ID > t.Second {
		return t, errors.New("invalid prediction ranking")
	}
	return t, nil
}

func (q *Channel) scores(first Prediction) ([]byte, error) {
	data := make([]byte, VocabSize*4)
	top := Prediction{ID: -1, Second: -1}
	for offset := 0; offset < VocabSize; offset += 512 {
		line, err := q.Line()
		if err != nil {
			return nil, err
		}
		part, ok := strings.CutPrefix(line, fmt.Sprintf("Q4 SCORES %d ", offset))
		n := min(VocabSize-offset, 512)
		if !ok || len(part) != 8*n || strings.ToLower(part) != part {
			return nil, errors.New("invalid scores length")
		}
		dst := data[4*offset : 4*(offset+n)]
		if _, err = hex.Decode(dst, []byte(part)); err != nil {
			return nil, err
		}
		for i := range n {
			buf := dst[4*i:]
			bits := binary.BigEndian.Uint32(buf)
			if bits&0x7f800000 == 0x7f800000 {
				return nil, errors.New("nonfinite score")
			}
			binary.LittleEndian.PutUint32(buf, bits)
			v := math.Float32frombits(bits)
			if top.ID < 0 || v > math.Float32frombits(top.Score) {
				top.Second, top.RunnerUp = top.ID, top.Score
				top.ID, top.Score = offset+i, bits
			} else if top.Second < 0 || v > math.Float32frombits(top.RunnerUp) {
				top.Second, top.RunnerUp = offset+i, bits
			}
		}
	}
	if top != first {
		return nil, errors.New("score dump and prediction differ")
	}
	return data, nil
}
func AppendIDs(s string, ids []int) string {
	var b strings.Builder
	b.Grow(len(s) + 7*len(ids))
	b.WriteString(s)
	for _, id := range ids {
		b.WriteByte(' ')
		b.WriteString(strconv.Itoa(id))
	}
	return b.String()
}
func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Decode consumes a whole reply. Only target tokens leave this function.
// A successful session reservation MUST be followed immediately by ASK.
func (q *Channel) Decode(req Request) (*Result, error) {
	return q.decode(req, false)
}

func (q *Channel) decode(req Request, requireSession bool) (*Result, error) {
	ids, limit := req.IDs, req.Limit
	if err := ValidateQuestion(ids, limit); err != nil {
		return nil, err
	}
	if q.Log != nil || req.Session != nil && !req.Session.valid(len(ids)) {
		return nil, errors.New("invalid or logged generation")
	}
	if limit > 128 || len(ids)+limit-1 > 2048 {
		limits, err := q.Limits()
		if err != nil {
			return nil, err
		}
		if limit > limits.Output || len(ids)+limit-1 > limits.Context {
			return nil, ErrBounds
		}
	}
	name := "Q4 ASK"
	if req.Drafter != nil {
		if err := q.Check("Q4 DRAFT", "Q4 DRAFT 1 3"); err != nil {
			return nil, err
		}
		req.Drafter.Prime(ids)
		name = "Q4 DRAFT ASK"
	}
	cmd := AppendIDs(fmt.Sprintf("%s %d %d", name, limit, bit(req.Scores)), ids)
	reservation, err := q.reserve(ids, req.Session)
	if err != nil {
		return nil, err
	}
	if requireSession && reservation == nil {
		return nil, errors.New("missing idle session")
	}
	r := &Result{Started: time.Now()}
	if err = q.Check(cmd, fmt.Sprintf("Q4 START %d %d", len(ids), limit)); err != nil {
		return nil, err
	}
	for i := 0; i < len(ids)-1; i++ {
		if err = q.Expect("Q4 INPUT " + strconv.Itoa(i)); err != nil {
			return nil, err
		}
		if req.Progress != nil {
			req.Progress()
		}
	}
	var offered, history []int
	for i := range limit {
		s, err := q.Line()
		if err != nil {
			return nil, err
		}
		r.Times = append(r.Times, time.Since(r.Started).Seconds())
		pos := len(ids) - 1 + i
		token, err := parseToken(s, pos)
		if err != nil {
			return nil, err
		}
		r.Tokens = append(r.Tokens, token)
		if IsEOG(token.ID) {
			r.EOG = true
			break
		}
		if req.OnTokenID != nil {
			req.OnTokenID(token.ID)
		}
		if req.Drafter == nil {
			continue
		}
		history = append(history, token.ID)
		if len(offered) > 0 && offered[0] == token.ID {
			offered = offered[1:]
			continue
		}
		remaining := limit - i - 1
		if remaining < 2 {
			continue
		}
		if err = q.Expect(fmt.Sprintf("Q4 DRAFT %d %d", pos+1, remaining)); err != nil {
			return nil, err
		}
		offered = req.Drafter.Propose(history, remaining)
		if len(offered) >= remaining || len(offered) != 0 && len(offered) != 1 && len(offered) != 3 || !validIDs(offered) {
			offered = nil
		}
		if err = q.Send(AppendIDs(fmt.Sprintf("Q4 OFFER %d", pos+1), offered)); err != nil {
			return nil, err
		}
		req.Drafter.Ahead()
	}
	end, err := q.Line()
	if err != nil {
		return nil, err
	}
	r.Total = time.Since(r.Started).Seconds()
	counts, err := Numbers(end, "Q4 END", 3)
	if err != nil || counts[0] != len(r.Tokens) || counts[1] != bit(r.EOG) || (counts[2] > 0) == req.Narrow {
		return nil, errors.New("invalid Q4 completion")
	}
	r.Calls = counts[2]
	if req.Scores {
		r.Scores, err = q.scores(r.Tokens[0])
		if err != nil {
			return nil, err
		}
	}
	if err = q.Expect("Q4 DONE"); err != nil {
		return nil, err
	}
	r.Done = time.Now()
	if reservation != nil {
		s, err := q.Ask("Q4 SESSION LAST")
		if err != nil {
			return nil, err
		}
		r.Receipt, err = ParseReceipt(s, len(ids), *reservation)
		if err != nil {
			return nil, err
		}
	}
	return r, nil
}
