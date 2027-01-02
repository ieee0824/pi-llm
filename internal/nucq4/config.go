package nucq4

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	Fast        = "nt-ar-bc-du16-tvfast"
	panelBytes  = 2585591808
	routerBytes = 41943040
	expertBytes = 18622709760
	denseBytes  = 351797248
	lineBytes   = 2233794560
)

var (
	Prefills  = strings.Fields("off order2 order4 reuse2 reuse4 pair2 pair4 qkv4 proj4 share4 quad4 both4 mixq4 mixb4 mix4")
	SpecModes = []string{"off", "pair", "auto", "strict"}
	plans     = cpuPlans()
)

type plan struct {
	level                                                          int
	packed, selectable, four, joint, expert, group, decode, seeded bool
	stream, dense, line, stride, emit                              bool
	routers, experts, bf16, linear                                 int
}

// Construct the same whitelist as the firmware, including historical modes.
// A flag denotes required support; bytes describe the extra resident views.
func cpuPlans() map[string]plan {
	modes := map[string]plan{}
	for _, s := range strings.Fields("base rows cached dense swap gdn kv quant experts no-gdn no-kv") {
		modes[s] = plan{level: 1}
	}
	for _, s := range strings.Fields("hc silu gates fast") {
		modes[s] = plan{level: 2}
	}
	for _, s := range strings.Fields("p8 p16 pall prows pgates p8fast p16fast rfast sfast s8fast srfast") {
		modes[s] = plan{level: 2, packed: true, seeded: s[0] == 's'}
	}
	simple := plan{level: 2, packed: true, selectable: true}
	for _, s := range strings.Fields("pfast vfast tfast ffast tvfast fvfast") {
		modes[s] = simple
		v := simple
		v.four = true
		v.joint = true
		modes["r-"+s] = v
		modes["j-"+s] = v
	}
	for _, s := range strings.Fields("k g p kg kp") {
		v := simple
		v.four = true
		v.expert = true
		v.group = s != "k"
		modes[s+"-tvfast"] = v
	}
	base := simple
	base.four = true
	base.group = true
	base.decode = true
	for _, s := range strings.Fields("z b zb h zh bh x2") {
		modes[s+"-tvfast"] = base
	}
	for _, s := range strings.Fields("x d16 w16 u16 du16 wu16 fc-x bc-x fc-u16 bc-u16 fc-du16 bc-du16 fc-wu16 bc-wu16") {
		v := base
		v.stream = s != "x"
		v.dense = strings.Contains(s, "-")
		if v.dense {
			v.bf16 = denseBytes
		}
		if strings.HasSuffix(s, "u16") {
			v.routers = routerBytes
		}
		if s == "d16" || s == "w16" || strings.HasSuffix(s, "du16") || strings.HasSuffix(s, "wu16") {
			v.experts = expertBytes
		}
		for _, prefix := range []string{"", "co-", "ar-", "car-", "nt-", "nt-co-", "nt-ar-", "nt-car-"} {
			a := v
			a.line = prefix != ""
			if strings.HasSuffix(prefix, "co-") || strings.HasSuffix(prefix, "car-") {
				a.linear = lineBytes
			}
			for _, stride := range []string{"", "q3-", "q4-", "qs-", "qp-"} {
				if stride != "" && a.linear != 0 {
					continue
				}
				b := a
				b.stride = stride != ""
				name := stride + prefix + s + "-tvfast"
				modes[name] = b
				if s == "fc-du16" || s == "bc-du16" {
					b.emit = true
					modes["tx-"+name] = b
				}
			}
		}
	}
	return modes
}

type Mode struct {
	SMP          int
	Name         string
	Width, Audit int
}
type Options struct {
	Threads            int
	Baseline, NoPrefix bool
	Q8, Prefill, Spec  string
}
type Prefix struct {
	Supported, Enabled, Ready bool
	Skipped, Bytes            int
}
type Groups struct {
	Name      string
	Two, Four int
}
type Batch struct{ Width, Flags int }

func (o Options) Validate() error {
	four := !o.Baseline && (o.Threads == 0 || o.Threads == 4)
	if !slices.Contains([]int{0, 1, 2, 4}, o.Threads) || o.Baseline && o.Threads != 0 {
		return errors.New("invalid CPU options")
	}
	if o.Q8 != "" && (!plans[o.Q8].selectable || !four) {
		return errors.New("指定したQ8方式には対応する4スレッド設定が必要です")
	}
	if o.Prefill != "" && (!slices.Contains(Prefills, o.Prefill) || !four && o.Prefill != "off") {
		return errors.New("invalid prefill mode")
	}
	if o.Spec != "" && (!slices.Contains(SpecModes, o.Spec) || !four || o.Prefill != "" && o.Prefill != "mix4") {
		return errors.New("先読みには4スレッドと mix4 が必要です")
	}
	return nil
}

func (q *Channel) Mode() (Mode, error) {
	v, err := q.Ask("Q4 SMP")
	if err != nil {
		return Mode{}, err
	}
	if v == Missing {
		return Mode{0, "base", 1, 0}, nil
	}
	if v != "Q4 SMP 1" && v != "Q4 SMP 2" {
		return Mode{}, errors.New("invalid Q4 SMP")
	}
	level := int(v[len(v)-1] - '0')
	s, err := q.Ask("Q4 MODE")
	if err != nil {
		return Mode{}, err
	}
	f := strings.Split(s, " ")
	if len(f) != 5 {
		return Mode{}, errors.New("invalid Q4 MODE")
	}
	p, ok := plans[f[2]]
	a, err := Numbers(s, "Q4 MODE "+f[2], 2)
	if err != nil || !ok || p.level > level || !slices.Contains([]int{1, 2, 4}, a[0]) || a[1] > 1 || p.four && a[0] != 4 || f[2] == "base" && a[0] != 1 {
		return Mode{}, errors.New("unsupported CPU mode")
	}
	return Mode{level, f[2], a[0], a[1]}, nil
}

func (q *Channel) Prefix(action string) (Prefix, error) {
	cmd := "Q4 PREFIX"
	if action != "" {
		cmd += " " + action
	}
	line, err := q.Ask(cmd)
	if err != nil || line == Missing {
		return Prefix{}, err
	}
	a, err := Numbers(line, "Q4 PREFIX", 4)
	if err != nil || a[0] > 1 || a[1] > 1 || a[2] != 0 && a[2] != 16 || a[3] != 66813952*a[1] || a[2] > 0 && a[1] == 0 || action != "" && (a[0] == 1) != (action == "ON") {
		return Prefix{}, errors.New("invalid prefix state")
	}
	return Prefix{true, a[0] == 1, a[1] == 1, a[2], a[3]}, nil
}
func (q *Channel) Prefill(method string) (Groups, error) {
	cmd := "Q4 PREFILL"
	if method != "" {
		if !slices.Contains(Prefills, method) {
			return Groups{}, errors.New("unknown prefill")
		}
		cmd += " " + method
	}
	s, err := q.Ask(cmd)
	if err != nil || s == Missing {
		return Groups{}, err
	}
	f := strings.Split(s, " ")
	if len(f) != 5 || !slices.Contains(Prefills, f[2]) {
		return Groups{}, errors.New("invalid prefill")
	}
	m := f[2]
	a, err := Numbers(s, "Q4 PREFILL "+m, 2)
	if err != nil || a[0] >= MaxContext/2 || a[1] >= MaxContext/4 || 2*a[0]+4*a[1] >= MaxContext ||
		(!strings.HasSuffix(m, "4") && a[1] > 0) || (strings.HasSuffix(m, "4") && a[0] > 1) || m == "off" && a[0] > 0 || method != "" && (method != m || a[0]+a[1] != 0) {
		return Groups{}, errors.New("invalid prefill counts")
	}
	return Groups{m, a[0], a[1]}, nil
}
func (q *Channel) Batch() (Batch, error) {
	s, err := q.Ask("Q4 BATCH")
	if err != nil || s == Missing {
		return Batch{}, err
	}
	a, err := Numbers(s, "Q4 BATCH", 2)
	if err != nil || !slices.Contains([]int{4, 8, 16}, a[0]) || a[1] >= 192 {
		return Batch{}, errors.New("invalid Q4 BATCH")
	}
	return Batch{a[0], a[1]}, nil
}
func (q *Channel) Opt() (string, error) {
	s, err := q.Ask("Q4 OPT")
	if err != nil || s == Missing {
		return "", err
	}
	opt, ok := strings.CutPrefix(s, "Q4 OPT ")
	if !ok || len(opt) != 3 && len(opt) != 8 || opt[0] < '0' || opt[0] > '2' || opt[1] != ' ' || strings.Trim(opt[2:], "01234567") != "" {
		return "", errors.New("invalid Q4 OPT")
	}
	return opt, nil
}
func (q *Channel) Spec() (int, error) {
	s, err := q.Ask("Q4 SPEC")
	if err != nil || s == Missing {
		return -1, err
	}
	a, err := Numbers(s, "Q4 SPEC", 1)
	if err != nil || a[0] > 5 {
		return -1, errors.New("invalid Q4 SPEC")
	}
	return a[0], nil
}
func (q *Channel) canTune() (bool, error) {
	s, err := q.Ask("Q4 QSA")
	if err != nil || s != "Q4 QSA 7" {
		return false, err
	}
	s, err = q.Ask("Q4 SESSION LAST")
	return s == NoSession, err
}

// Do not evict a private checkpoint or override an explicitly tuned setting.
func (q *Channel) PreferProjections() error {
	v, err := q.Opt()
	if err != nil || v != "2 0" {
		return err
	}
	if ok, err := q.canTune(); !ok || err != nil {
		return err
	}
	if err = q.Set("Q4 OPT 2 770000"); err != nil {
		return err
	}
	return q.Check("Q4 OPT", "Q4 OPT 2 770000")
}
func (q *Channel) PreferBatch() error {
	b, err := q.Batch()
	if err != nil || b != (Batch{4, 0}) {
		return err
	}
	v, err := q.Opt()
	if err != nil || v != "2 770000" {
		return err
	}
	if ok, err := q.canTune(); !ok || err != nil {
		return err
	}
	guide, _, err := q.Guide()
	if err != nil {
		return err
	}
	flags := 127
	if !guide {
		flags = 63
	}
	cmd := "Q4 BATCH 16 " + strconv.Itoa(flags)
	if err = q.Set(cmd); err != nil {
		return err
	}
	return q.Check("Q4 BATCH", cmd)
}
func (p plan) extra() int { return p.routers + p.experts + p.bf16 + p.linear }
func (q *Channel) views(p plan, prepare bool) (bool, error) {
	if p.routers+p.experts > 0 {
		commands := []string{"INFO"}
		if prepare {
			commands = nil
			if p.routers > 0 {
				commands = append(commands, "ROUTERS")
			}
			if p.experts > 0 {
				commands = append(commands, "EXPERTS")
			}
		}
		for i, action := range commands {
			a, err := q.Counts("Q4 STREAM "+action, 2)
			if err != nil {
				return false, err
			}
			if a[0] != 0 && a[0] != routerBytes || a[1] != 0 && a[1] != expertBytes {
				return false, errors.New("invalid stream sizes")
			}
			if (i == len(commands)-1 || action == "ROUTERS") && a[0] < p.routers || i == len(commands)-1 && a[1] < p.experts {
				return false, nil
			}
		}
	}
	for _, item := range []struct {
		name string
		size int
	}{{"DENSE", p.bf16}, {"LINE", p.linear}} {
		if item.size == 0 {
			continue
		}
		cmd := "Q4 " + item.name + " INFO"
		if prepare {
			cmd = "Q4 " + item.name + " PACK"
		}
		vs, err := q.Counts(cmd, 1)
		if err != nil {
			return false, err
		}
		if vs[0] == 0 {
			return false, nil
		}
		if vs[0] != item.size {
			return false, fmt.Errorf("wrong %s view size", item.name)
		}
	}
	return true, nil
}
func (q *Channel) supported(p plan, known map[string]bool) (bool, error) {
	for _, c := range []struct {
		name   string
		needed bool
	}{{"STREAM", p.stream}, {"DENSE", p.dense}, {"LINE", p.line}, {"STRIDE", p.stride}, {"EMIT", p.emit}} {
		if !c.needed {
			continue
		}
		if _, ok := known[c.name]; !ok {
			yes, err := q.Capability(c.name)
			if err != nil {
				return false, err
			}
			known[c.name] = yes
		}
		if !known[c.name] {
			return false, nil
		}
	}
	return true, nil
}
func (q *Channel) selectPlan(o Options) (string, string, error) {
	bad := errors.New("requested CPU plan not supported by this EFI")
	caps := map[string]bool{}
	name, method := "pfast", "pair4"
	for i, key := range []string{"Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER"} {
		yes, err := q.Capability(key)
		if err != nil {
			return "", "", err
		}
		if !yes {
			break
		}
		caps[key] = true
		name = []string{"tvfast", "tvfast", "tvfast", "kp-tvfast", "kp-tvfast"}[i]
		method = []string{"proj4", "proj4", "both4", "both4", "mix4"}[i]
	}
	if o.Prefill != "" {
		method = o.Prefill
	}
	if !caps["Q8"] && ((o.Q8 != "" && o.Q8 != "pfast") || slices.Index(Prefills, method) >= 7) ||
		!caps["BLOCK4"] && slices.Contains(Prefills[9:12], method) || !caps["MIXER"] && strings.HasPrefix(method, "mix") {
		return "", "", bad
	}
	if o.Q8 != "" {
		name = o.Q8
	}
	if caps["MIXER"] && (o.Q8 == "" || plans[name].decode) {
		yes, err := q.Capability("DECODE")
		if err != nil {
			return "", "", err
		}
		caps["DECODE"] = yes
		if o.Q8 == "" && yes {
			name = "x-tvfast"
			for _, choice := range []string{Fast, "fc-du16-tvfast"} {
				p := plans[choice]
				ok, err := q.supported(p, caps)
				if err != nil {
					return "", "", err
				}
				if !ok {
					continue
				}
				ready, err := q.views(p, false)
				if err != nil {
					return "", "", err
				}
				if ready {
					name = choice
					break
				}
			}
		}
	}
	p := plans[name]
	if !p.selectable || p.joint && !caps["JOINT"] || p.expert && !caps["EXPERT"] || p.decode && !caps["DECODE"] {
		return "", "", bad
	}
	if ok, err := q.supported(p, caps); err != nil {
		return "", "", err
	} else if !ok {
		return "", "", bad
	}
	if p.group && method != "share4" && method != "both4" && !strings.HasPrefix(method, "mix") {
		if o.Q8 != "" {
			return "", "", bad
		}
		name = "tvfast"
	}
	return name, method, nil
}

func (q *Channel) Configure(o Options) (Mode, string, error) {
	if err := o.Validate(); err != nil {
		return Mode{}, "", err
	}
	cur, err := q.Mode()
	if err != nil {
		return cur, "", err
	}
	if cur.SMP < 2 && (o.Threads > 1 || o.Q8 != "") {
		return cur, "", errors.New("SMP 2 required")
	}
	if cur.SMP < 2 && o.Threads == 0 && !o.Baseline {
		return cur, o.Prefill, nil
	}
	mode := Mode{cur.SMP, "pfast", o.Threads, 0}
	if mode.Width == 0 {
		mode.Width = 4
	}
	if o.Baseline || cur.SMP < 2 {
		mode.Name = "base"
		mode.Width = 1
	}
	method := o.Prefill
	if mode.Width == 4 {
		mode.Name, method, err = q.selectPlan(o)
		if err != nil {
			return cur, "", err
		}
	}
	p := plans[mode.Name]
	if p.packed {
		if err = q.Check("Q4 PACK", fmt.Sprintf("Q4 PACK %d 415", panelBytes)); err != nil {
			return cur, "", err
		}
		ok, err := q.views(p, o.Q8 != "")
		if err != nil {
			return cur, "", err
		}
		if !ok {
			return cur, "", errors.New("missing Q4 packed views")
		}
	}
	if mode != cur {
		if err = q.Set(fmt.Sprintf("Q4 MODE %s %d 0", mode.Name, mode.Width)); err != nil {
			return cur, "", err
		}
	}
	if o.Q8 == "" && o.Prefill == "" && mode.Name == Fast && method == "mix4" {
		if err = q.PreferProjections(); err != nil {
			return cur, "", err
		}
		if err = q.PreferBatch(); err != nil {
			return cur, "", err
		}
	}
	return mode, method, nil
}
