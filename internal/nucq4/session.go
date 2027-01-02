package nucq4

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	GuideCheck   = 272
	GuidePos     = 256
	GuideHash    = "10419a952046aef34c9cf88948bfa0b9b8de1dd2af8f40a8decccb14d868fc36"
	SessionBytes = (30*(32*128*128+8192*3) + 9*8192) * 4
)

type Reservation struct {
	Scope      string
	End, Slots int
	Guide      bool
}
type Receipt struct {
	LCP     int    `json:"lcp"`
	Skipped int    `json:"skipped"`
	Points  []int  `json:"points"`
	Bytes   int    `json:"bytes"`
	Reason  string `json:"reason"`
}

func PublicGuide(ids []int, end int) bool {
	if end <= GuideCheck || end > len(ids) {
		return false
	}
	var b [4 * GuideCheck]byte
	for i, v := range ids[:GuideCheck] {
		binary.LittleEndian.PutUint32(b[4*i:], uint32(v))
	}
	return fmt.Sprintf("%x", sha256.Sum256(b[:])) == GuideHash
}
func Points(end, slots int) []int {
	p := make([]int, 0, 2)
	for i, v := 0, (end-1)/16*16; i < slots && v > 16; i, v = i+1, v-16 {
		p = append(p, v)
	}
	return p
}
func (s Reservation) valid(length int) bool {
	_, err := hex.DecodeString(s.Scope)
	return err == nil && len(s.Scope) == 32 && strings.ToLower(s.Scope) == s.Scope && s.End >= 1 && s.End <= length && (s.Slots == 1 || s.Slots == 2)
}
func (q *Channel) supports(cmd string, want string) (bool, error) {
	v, err := q.Ask(cmd)
	if err != nil || v == Missing {
		return false, err
	}
	if v != want {
		return false, fmt.Errorf("invalid %s", cmd)
	}
	return true, nil
}
func (q *Channel) Sessions() (bool, error) { return q.supports("Q4 SESSION", "Q4 SESSION 1 2") }
func (q *Channel) Indexed() (bool, error)  { return q.supports("Q4 INDEX", "Q4 INDEX 1 2051") }
func (q *Channel) ClearSession() (bool, error) {
	yes, err := q.Sessions()
	if !yes || err != nil {
		return false, err
	}
	return true, q.Check("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
}

// Guide returns support and whether a public checkpoint is resident.
func (q *Channel) Guide() (bool, bool, error) {
	s, err := q.Ask("Q4 GUIDE")
	if err != nil || s == Missing {
		return false, false, err
	}
	if s != "Q4 GUIDE 1 256 0" && s != "Q4 GUIDE 1 256 1" {
		return false, false, errors.New("invalid Q4 GUIDE")
	}
	return true, strings.HasSuffix(s, " 1"), nil
}
func (q *Channel) reserve(ids []int, s *Reservation) (*Reservation, error) {
	if s == nil {
		return nil, nil
	}
	if ok, err := q.Sessions(); !ok || err != nil {
		return nil, err
	}
	v := *s
	v.Guide = s.Guide && PublicGuide(ids, v.End)
	cmd := fmt.Sprintf("Q4 SESSION USE %s %d %d", v.Scope, v.End, v.Slots)
	if v.Guide {
		ok, _, err := q.Guide()
		if err != nil {
			return nil, err
		}
		v.Guide = ok
		if ok {
			cmd += " GUIDE"
		}
	}
	return &v, q.Check(cmd, "Q4 SESSION READY")
}

func ParseReceipt(s string, length int, req Reservation) (*Receipt, error) {
	bad := errors.New("inconsistent session receipt")
	k := strings.LastIndexByte(s, ' ')
	if k < 0 {
		return nil, bad
	}
	why := s[k+1:]
	vs, err := Numbers(s[:k], "Q4 SESSION LAST", 5)
	if err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"hit", "guide", "cold", "scope", "config", "memory", "short", "miss", "unsupported"}, why) {
		return nil, bad
	}
	lcp, skip := vs[0], vs[1]
	guide := why == "guide"
	if (guide && (!req.Guide || req.End <= GuideCheck || skip != GuidePos)) || lcp > length || skip > vs[2] || (!guide && skip > lcp) || skip >= length || skip%16 != 0 || skip == 16 ||
		(why == "hit" || guide) != (skip > 0) || (lcp > 0 && slices.Contains([]string{"cold", "scope", "short", "unsupported"}, why)) {
		return nil, bad
	}
	pts := Points(req.End, req.Slots)
	if why == "memory" || why == "unsupported" {
		pts = []int{}
	} else if (why == "short") != (len(pts) == 0) {
		return nil, bad
	}
	var expected [2]int
	copy(expected[:], pts)
	if vs[2] != expected[0] || vs[3] != expected[1] || vs[4] != len(pts)*SessionBytes {
		return nil, bad
	}
	return &Receipt{lcp, skip, pts, vs[4], why}, nil
}
