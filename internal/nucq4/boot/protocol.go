package boot

import (
	"fmt"
	"strconv"
	"strings"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// Both emulators use the same control protocol. A malformed selection must
// fail without changing the previous choice, including trailing whitespace.
func (p *probe) reject(name, current string, bad ...string) {
	for _, s := range bad {
		p.want("Q4 "+name+" "+s, "ERROR Q4 "+strings.ToLower(name))
		p.q(name, current)
	}
}
func (p *probe) opt(v string) {
	expected := "Q4 OPT " + v
	if v == "2 333333" {
		expected = "Q4 OPT 2 3"
	}
	p.want("Q4 OPT "+v, expected)
	p.want("Q4 OPT", expected)
}
func (p *probe) options() {
	p.q("QSA", "7")
	p.q("OPT", "2 0")
	p.want("Q4 OPT LAST", noStats)
	for pv := range 3 {
		for mode := range 8 {
			p.opt(fmt.Sprintf("%d %d", pv, mode))
		}
	}
	for _, value := range []string{"2 333333", "0 000001", "2 751234"} {
		p.opt(value)
	}
	p.reject("OPT", "2 751234", "", "2", "2 ", "3 0", "0 8", "+1 0", "1 -1", "02 0", "1 07",
		"1 0 ", " 1 0", "1  2", "1 2 3", "1 12345", "1 1234567", "1 123a56", "1 123458", "1 800000", "LAST 1", "last")
	p.opt("2 0")
	p.q("QSA", "7")
	p.want("Q4 OPT LAST", noStats)
}
func (p *probe) qsa() {
	p.q("QSA", "7")
	p.want("Q4 QSA LAST", noStats)
	for i := range 8 {
		p.set("QSA " + strconv.Itoa(i))
		p.q("QSA", strconv.Itoa(i))
	}
	p.reject("QSA", "7", "", "8", "10", "+1", "-1", "07", "0 1", "7 ", " 0", "last", "LAST 1")
	p.want("Q4 QSA LAST", noStats)
	for _, probe := range []string{"qsa", "qsa32"} {
		p.want("Q4 TEST fast 2 "+probe, badConfig)
		p.want("Q4 TEST kv 4 "+probe, badConfig)
	}
	if !p.wide {
		p.want("Q4 TEST fast 4 qsa", badConfig)
		p.want("Q4 TEST fast 4 qsa32", badConfig)
	}
}
func (p *probe) spec() {
	p.specOff()
	for mode := range 6 {
		p.set("SPEC " + strconv.Itoa(mode))
		p.q("SPEC", strconv.Itoa(mode))
		p.q("SPEC LAST", "0 0 0 0")
	}
	p.reject("SPEC", "5", "", "6", "9", "10", "05", "-1", "+1", "5 ", " 5", "1 2", "LAST 0", "last")
	p.want("Q4 ASK 4 0 123", incomplete)
	p.q("SPEC LAST", "0 0 0 0")
	p.set("SPEC 0")
	p.q("SPEC", "0")
	p.q("OPT", "2 0")
	p.q("QSA", "7")
}
func (p *probe) fullQuestion() {
	p.want("Q4 ASK 1 0"+strings.Repeat(" 248319", q4.MaxContext), incomplete)
	p.want("PING", "PONG")
}
func (p *probe) session(tcp bool) {
	const scope = "0123456789abcdef0123456789abcdef"
	const use = "Q4 SESSION USE "
	p.q("SESSION", "1 2")
	p.want("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
	p.want("Q4 SESSION LAST", q4.NoSession)
	for _, s := range []string{"", scope + " 64", scope + " 64 1 extra", scope + " 064 2", scope + " 0 1", scope + " 32769 1",
		scope + " 64 0", scope + " 64 3", scope[:31] + " 64 2", scope + "0 64 2", strings.ToUpper(scope) + " 64 2", scope[:31] + "z 64 2"} {
		p.want(use+s, q4.NoSession)
	}
	for _, v := range []string{"1 1", "4059 2", "32768 1"} {
		p.want(use+scope+" "+v, "Q4 SESSION READY")
		p.want("Q4 ASK 1 0 123", incomplete)
		p.want("Q4 SESSION LAST", q4.NoSession)
	}
	p.want(use+scope+" 64 2", "Q4 SESSION READY")
	p.want("PING", "PONG")
	p.want("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
	p.want("Q4 SESSION LAST", q4.NoSession)
	if tcp {
		p.want(use+scope+" 32761 2", "Q4 SESSION READY")
		p.fullQuestion()
		p.want("Q4 SESSION LAST", q4.NoSession)
	}
}
func (p *probe) input() {
	p.draft()
	p.want("Q4 DRAFT TEST", "Q4 DRAFT 4182 4")
	p.want("Q4 OFFER 4182 11 12 13", "Q4 DRAFT TEST 3")
	p.want("Q4 DRAFT TEST", "Q4 DRAFT 4182 4")
	p.want("Q4 OFFER 4182", "Q4 DRAFT TEST 0")
	p.want("Q4 GUIDE CLEAR", "Q4 GUIDE 1 256 0")
	prefix := "Q4 SESSION USE " + strings.Repeat("1", 32) + " "
	for _, bad := range []string{"272 2 GUIDE", "273 2 GUIDE 1", "273 2 guide", "273 2 GUIDE "} {
		p.want(prefix+bad, q4.NoSession)
	}
	p.want(prefix+"273 2 GUIDE", "Q4 SESSION READY")
	p.q("SESSION", "1 2")
	for _, v := range []string{"8 1", "16 63", "16 127", "16 191", "4 0"} {
		p.set("BATCH " + v)
		p.reject("BATCH", v, "0 1", "4 00", "8 192", "16 256", "16 -1", "16 1 ", "16 1 1", "32 0")
	}
}
func (p *probe) tcp() error {
	p.q("MODE", "base 1 0")
	p.q("PACKED", "0 0")
	for _, cmd := range []string{"PACK", "DENSE PACK", "LINE PACK", "STREAM EXPERTS", "STREAM ROUTERS"} {
		p.want("Q4 "+cmd, incomplete)
	}
	for _, name := range []string{"STRIDE", "EMIT", "STREAM", "DECODE", "MIXER", "EXPERT", "BLOCK4", "JOINT", "Q8"} {
		p.q(name, "1")
	}
	for _, name := range []string{"EMIT LAST", "DECODE LAST", "MIXER LAST", "EXPERT LAST", "JOINT LAST", "PHASE"} {
		p.want("Q4 "+name, noStats)
	}
	p.q("STREAM INFO", "0 0")
	for _, mode := range []string{"pall 4 1", "r-vfast 4 0", "vfast 4 0", "sfast 4 0"} {
		p.want("Q4 MODE "+mode, "ERROR Q4 pack required")
	}
	for _, mode := range []string{"tx-qp-nt-ar-bc-du16-tvfast 4 0", "tx-tx-fc-du16-tvfast 4 0", "qs-nt-ar-bc-du16-tvfast 4 0", "wu16-tvfast 4 0", "x-tvfast 4 0", "kp-tvfast 4 0", "j-pfast 2 0"} {
		p.want("Q4 MODE "+mode, badConfig)
	}
	for _, test := range []string{
		"q3-x-tvfast 4 line-lite", "qp-x-tvfast 4 walk-lite", "du16-tvfast 4 stream-lite",
		"x-tvfast 4 decode-lite", "tvfast 4 hc-lite", "kp-tvfast 4 q8k", "tvfast 4 block4",
		"j-tvfast 4 joint", "tvfast 4 q8", "pfast 4 prefill",
	} {
		p.want("Q4 TEST "+test, badConfig)
	}
	p.q("PREFILL", "off 0 0")
	p.want("Q4 PREFILL off", "Q4 PREFILL off 0 0")
	for _, v := range strings.Fields("mixq4 mixb4 mix4 share4 quad4 both4 proj4 pair4 pair8") {
		p.want("Q4 PREFILL "+v, "ERROR Q4 prefill")
	}
	p.q("PREFIX", "0 0 0 0")
	p.want("Q4 PREFIX ON", "Q4 PREFIX 1 0 0 0")
	p.want("Q4 PREFIX on", "ERROR Q4 prefix")
	p.want("Q4 PREFIX OFF", "Q4 PREFIX 0 0 0 0")
	p.q("PREFIX TEST", "66813952")
	p.want("Q4 PREFIX CLEAR", "Q4 PREFIX 0 0 0 0")
	p.unchanged()
	for _, name := range []string{"experts 2 rows", "experts 4 rows", "experts 4 pages"} {
		cmd := "Q4 TEST " + name
		reply := p.get(cmd)
		ok := strings.HasPrefix(reply, cmd+" 296 ")
		if strings.HasSuffix(name, " pages") {
			ok = strings.HasPrefix(reply, cmd+" 2568 ") && strings.Contains(reply, "jobs=5 work=[134,132,132,130]")
		}
		if !ok && p.err == nil {
			p.err = fmt.Errorf("%s: unexpected %.160q", cmd, reply)
		}
		p.unchanged()
	}
	p.set("MODE experts 4 0")
	p.want("Q4 ASK 1 0 123", incomplete)
	p.q("LIMITS", "32768 1024")
	p.fullQuestion()
	p.spec()
	p.options()
	p.qsa()
	p.session(true)
	p.q("OPT", "2 0")
	p.specOff()
	p.input()
	p.unchanged()
	p.want("DETACH", "DETACHED")
	return p.err
}
