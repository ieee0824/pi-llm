package boot

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed serial.tsv
var compatibility string

// Summarize only the stable fields of a synthetic probe. Absolute timer
// values vary between runs. Keep completion counts and check each worker's
// vector state was restored, including the zero-guard scalar fallback.
func signature(cmd, line string, variable bool) string {
	body, ok := strings.CutPrefix(line, cmd+" ")
	if !ok {
		return ""
	}
	parts := strings.Split(body, " ")
	if len(parts) != 8 && len(parts) != 10 && len(parts) != 11 {
		return ""
	}
	count, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil || count == 0 {
		return ""
	}
	field := func(i int, name string) string {
		result, ok := strings.CutPrefix(parts[i], name+"=")
		if !ok {
			return ""
		}
		return result
	}
	mask := func(s string, n int) string {
		if n > 1 {
			if len(s) < 2 || s[0] != '[' || s[len(s)-1] != ']' {
				return ""
			}
			s = s[1 : len(s)-1]
		}
		values := strings.Split(s, ",")
		if len(values) != n {
			return ""
		}
		var result strings.Builder
		for _, v := range values {
			k, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return ""
			}
			if k == 0 {
				result.WriteByte('0')
			} else {
				result.WriteByte('1')
			}
		}
		return result.String()
	}
	ids := field(1, "ids")
	if mask(ids, 4) == "" {
		return ""
	}
	distinct := map[uint64]bool{}
	for _, s := range strings.Split(ids[1:len(ids)-1], ",") {
		v, _ := strconv.ParseUint(s, 10, 64)
		distinct[v] = true
	}
	if len(distinct) != 4 || field(4, "entered") != field(5, "restored") {
		return ""
	}
	work := field(3, "work")
	if mask(work, 4) == "" {
		return ""
	}
	v := parts[0]
	if variable {
		v = "*"
	}
	result := []string{"$test", v, field(2, "jobs"), work[1 : len(work)-1], mask(field(4, "entered"), 4), mask(field(6, "ticks"), 7), mask(field(7, "total"), 1)}
	if len(parts) >= 10 {
		result = append(result, mask(field(8, "shape"), 5), mask(field(9, "prep"), 1))
	}
	if len(parts) == 11 {
		result = append(result, field(10, "dot"))
	}
	for _, v := range result {
		if v == "" {
			return ""
		}
	}
	return strings.Join(result, " ")
}
func (p *probe) fixture(cmd, want string) {
	line := p.get(cmd)
	if p.err != nil {
		return
	}
	got := signature(cmd, line, strings.HasPrefix(want, "$test * "))
	if got != want {
		p.err = fmt.Errorf("%s: expected %s, got %s (%.300q)", cmd, want, got, line)
	}
}
func (p *probe) legacy() {
	for i, line := range strings.Split(compatibility, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) != 2 && len(parts) != 3 {
			p.err = fmt.Errorf("invalid serial.tsv line %d", i+1)
			return
		}
		cmd, want := parts[0], parts[1]
		if !p.wide && len(parts) == 3 {
			want = parts[2]
		}
		switch {
		case want == "-":
			continue
		case want == "$state":
			p.want(cmd, p.state)
		case strings.HasPrefix(want, "$test "):
			p.fixture(cmd, want)
		default:
			p.want(cmd, want)
		}
		if p.err != nil {
			return
		}
	}
}
func (p *probe) dots() {
	const cmd = "Q4 TEST x-tvfast 4 dot-lite"
	p.q("DOT", "0")
	p.want("Q4 DOT LAST", noStats)
	p.want("Q4 DOT 1", "ERROR Q4 dot")
	p.want(cmd, badConfig)
	p.set("OPT 2 7")
	for mode := range 5 {
		v := strconv.Itoa(mode)
		p.set("DOT " + v)
		for _, bad := range []string{"", "01", "-1", "5", "4 ", "0 0", "LAST 1"} {
			p.want("Q4 DOT "+bad, "ERROR Q4 dot")
		}
		p.q("DOT", v)
		if p.wide {
			counts := "[0,0,14336]"
			if mode == 0 {
				counts = "[0,0,0]"
			} else if mode == 1 {
				counts = "[7168,3584,3584]"
			}
			p.fixture(cmd, "$test 992 5 31,31,31,31 1111 0100000 1 11111 1 "+counts)
		} else {
			p.want(cmd, badConfig)
		}
		p.unchanged()
	}
	p.set("OPT 2 0")
	p.q("DOT", "0")
}
func (p *probe) serial() {
	wide := "0"
	if p.wide {
		wide = "1"
	}
	p.q("STATUS", "1 "+wide+" 0 491 0 32897838496 0 0")
	p.q("CHECK", "80 "+wide)
	p.options()
	if p.wide {
		p.opt("1 0")
		p.fixture("Q4 TEST fast 4 4191", "$test * 1 1,1,1,1 1111 0000000 0")
		p.unchanged()
		for i := 1; i <= 7; i++ {
			p.opt("2 " + strconv.Itoa(i))
			p.fixture("Q4 TEST x-tvfast 4 line-lite", "$test 960 5 30,30,30,30 1111 0100000 1 11111 1")
			p.unchanged()
		}
		p.opt("2 0")
	}
	p.q("QSA", "7")
	p.unchanged()
	p.qsa()
	if p.wide {
		for i, name := range []string{"qsa", "qsa32", "2052", "4191"} {
			work := []string{"262,262,262,261", "2048,2048,2048,2048", "1,1,1,1", "1,1,1,1"}[i]
			p.fixture("Q4 TEST fast 4 "+name, "$test * 1 "+work+" 1111 0000000 0")
			p.unchanged()
		}
	}
	p.q("QSA", "7")
	if p.err != nil {
		return
	}
	p.legacy()
	p.session(false)
	p.q("QSA", "7")
	p.unchanged()
	p.q("OPT", "2 0")
	p.unchanged()
	p.spec()
	p.unchanged()
	p.input()
	p.batch()
	p.q("INDEX", "1 2051")
	p.want("Q4 INDEX 0", "ERROR Q4 command")
	p.dots()
	p.unchanged()
}
