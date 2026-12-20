package train

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/replay"
)

const usage = `pillm train TASK [options]
  identity relation trace kin mix-A mix-O mix-L mix-P
  direct step rotate multi-trace
  grammar person person3 person_aux time time3 time_shift lex joint large large3
  ja wm ten context base hundred merged authors
pillm train pixel [--modes ABCD --steps 64 --seed 42 --seeds 3 --run pixel --curve --cooldown-from DIR] (Metal)
pillm train fit-kin|fit-swaps [--seed N] RUN
pillm train fit-mix [--seed N] RUN O.safetensors L.safetensors P.safetensors
pillm train fit-gate [--person person3 --time time_shift] RUN GRAMMAR PERSON TIME LEX
Run make prepare or make prepare-books first. Use --device metal with build/pillm-metal. --steps is the
absolute stopping step. --resume requires the same options and data.
`

func (c config) schedule(i int) (float64, int, int) {
	total, ramp, phase, warm := 1080, 40, 0, 0
	rate, base := .003, .6
	switch c.Task {
	case "ja", "wm":
		total, ramp, rate, base = 1400, 50, .0015, .55
		if c.Task == "wm" {
			total = 1024
		}
	case "ten":
		total, ramp, rate, base = 768, 50, .00065, .55
	case "context":
		total, ramp, rate, base = 1640, 80, .001, .55
	case "base":
		total, ramp, rate = 1640, 60, .00048
	case "hundred":
		total, ramp, rate = 128, 10, .000008
	case "merged", "authors":
		total, ramp, rate, base = 320, 24, .000014, .55
	case "direct", "step", "rotate", "multi-trace":
		total = 1620
		if i >= total {
			phase, total, ramp, rate = 1620, 135, 8, .0005
			if c.Task == "direct" {
				warm = 4
			}
			if c.Task == "multi-trace" {
				warm = 5
			}
		}
	case "kin", "mix-A", "mix-O", "mix-L", "mix-P":
		total = 1755
		if i >= total {
			phase, total, ramp, rate, warm = 1755, 270, 8, .0006, 1
		}
	case "relation", "identity", "trace":
		if c.Names != "" {
			total = c.boundary()
			if i >= total {
				phase, total, ramp, rate, warm = total, 135, 8, .0005, 5
			}
		}
		if c.Names == "extra" {
			phase, total, ramp, rate, warm = 0, 810, 8, .0015, 5
		}
		if c.Repair {
			total, ramp, rate, warm = 135, 8, .0005, 5
		}
	default:
		total, ramp, rate = 2500, 60, .004
		switch c.Task {
		case "person3", "large3":
			total = 4000
		case "person_aux":
			total = 3500
		case "time3", "time_shift":
			total = 5000
		}
	}
	age := i - phase
	if c.Rate > 0 {
		return c.Rate, age, warm
	}
	t := age
	if base == .55 || c.Task == "base" || c.Task == "hundred" {
		t++
	}
	return rate * min(1, float64(age+1)/float64(ramp)) * (base + (1-base)*math.Cos(math.Pi*float64(min(t, total))/float64(total))), age, warm
}

func Run(a []string) error {
	if len(a) > 0 && a[0] == "pixel" {
		return trainPixel(a[1:])
	}
	if len(a) > 0 && (a[0] == "fit-mix" || a[0] == "fit-gate") {
		return router(a)
	}
	if len(a) > 0 && (a[0] == "fit-kin" || a[0] == "fit-swaps") {
		return fit(a)
	}
	if len(a) == 0 || a[0] == "--help" {
		fmt.Print(usage)
		if len(a) == 0 {
			return nil
		}
		a = []string{"identity", "--help"}
	}
	c := config{Task: a[0]}
	arch := "wm"
	if strings.Contains(" ja grammar person person3 person_aux time time3 time_shift lex joint large large3 ", " "+c.Task+" ") {
		arch = "tf"
	}
	fs := flag.NewFlagSet("train "+c.Task, flag.ContinueOnError)
	device := fs.String("device", "cpu", "cpu or metal")
	fs.StringVar(&c.Arch, "arch", arch, "tf or wm")
	fs.StringVar(&c.Names, "names", "", "trace name training: plain, alias, drill, only, sphere, ico, extra")
	fs.BoolVar(&c.Staged, "staged", false, "relation: start with no-swap cases")
	fs.BoolVar(&c.Repair, "repair", false, "trace: warm up five extra sweeps from --init")
	fs.IntVar(&c.Seed, "seed", 42, "nonnegative seed")
	fs.IntVar(&c.Width, "width", 8, "relation/trace embedding width")
	fs.IntVar(&c.Batch, "batch", 4, "sequences per update")
	fs.IntVar(&c.Tokens, "tokens", 0, "limit LM prediction positions (0 = full)")
	fs.Float64Var(&c.Rate, "lr", 0, "constant learning rate (0 = scheduled)")
	steps := fs.Int("steps", 10, "absolute stopping step")
	interval := fs.Int("save-every", 0, "periodic resume checkpoint interval")
	validation := fs.Int("validate", -1, "held-out rows at exit (default one batch or all identity pairs, 0 disables)")
	initPath := fs.String("init", "", "initial FP32 safetensors")
	resume := fs.Bool("resume", false, "resume from state.bin")
	run := fs.String("run", "", "new run directory name under build/train")
	if e := fs.Parse(a[1:]); errors.Is(e, flag.ErrHelp) {
		return nil
	} else if e != nil {
		return e
	}
	if fs.NArg() != 0 || *steps < 1 || *steps > 10000000 || *interval < 0 || *validation < -1 || c.Batch < 1 || c.Batch > 4096 || c.Seed < 0 || c.Seed > 1<<31 || c.Tokens < 0 || c.Tokens > 112 || !(c.Rate >= 0 && c.Rate <= 1) || *resume && *initPath != "" {
		return fmt.Errorf("invalid training options")
	}
	if c.Staged && c.Task != "relation" || c.Repair && (c.Task != "trace" || c.Names != "") || c.Names != "" && (c.Task != "trace" || c.Width != 8 || !slices.Contains([]string{"plain", "alias", "drill", "only", "sphere", "ico", "extra"}, c.Names)) {
		return fmt.Errorf("invalid curriculum options")
	}
	if (c.Repair || c.Names == "extra") && !*resume && *initPath == "" {
		return fmt.Errorf("specify --init with the previous phase weights")
	}
	s, file, e := c.spec()
	if e != nil {
		return e
	}
	if c.Tokens > 0 && s.v < 256 {
		return fmt.Errorf("--tokens only applies to language models")
	}
	if *run == "" {
		*run = fmt.Sprintf("%s-%s-%d", c.Task, c.Arch, c.Seed)
	}
	if filepath.Base(*run) != *run || *run == "." || *run == ".." {
		return fmt.Errorf("invalid run name")
	}
	dir := filepath.Join("build/train", *run)
	state := dir + "/state.bin"
	if !*resume {
		if _, e = os.Stat(dir); e == nil {
			return fmt.Errorf("%s exists: use --resume or another --run", dir)
		} else if !os.IsNotExist(e) {
			return e
		}
	}
	var gpu accelerator
	switch *device {
	case "cpu":
	case "metal":
		gpu, e = newMetal(c, s)
		if e != nil {
			return e
		}
		defer gpu.close()
	default:
		return fmt.Errorf("unknown device %q", *device)
	}
	d, e := c.dataset(s, file)
	if e != nil {
		return e
	}
	if *validation > len(d.valid) {
		return fmt.Errorf("requested %d validation rows, only %d available", *validation, len(d.valid))
	}
	initSeed := c.Seed
	if s.kind == "phrase" {
		initSeed = 10*c.Seed + map[string]int{"person": 1, "person3": 1, "person_aux": 1, "time": 2, "time3": 2, "time_shift": 2, "lex": 3, "joint": 4, "large": 5, "large3": 5}[c.Task]
	}
	if c.fixedKin() {
		initSeed += map[string]int{"mix-O": 810, "mix-L": 1721, "mix-P": 2531}[c.Task]
	}
	m := newModel(s, initSeed)
	if *initPath != "" {
		if e = m.load(*initPath); e != nil {
			return e
		}
	}
	o := newOptimizer(m)
	if *resume {
		if e = o.state(state, d.digest, true); e != nil {
			return e
		}
		if o.step > *steps {
			return fmt.Errorf("checkpoint already at %d", o.step)
		}
	}
	if !*resume {
		if e = os.MkdirAll("build/train", 0755); e != nil {
			return e
		}
		if e = os.Mkdir(dir, 0755); e != nil {
			return e
		}
		if e = saveJSON(dir+"/config.json", map[string]any{"initial_device": *device, "training": c, "initial_weights": *initPath, "data": file, "fingerprint": fmt.Sprintf("%x", d.digest), "parameters": m.count()}); e != nil {
			return e
		}
	}
	fmt.Printf("%s %s params=%d train=%d held_out=%d start=%d batch=%d\n", c.Task, c.Arch, m.count(), len(d.rows), len(d.valid), o.step, c.Batch)
	next := c.stream(d, s)
	rot := replay.NewRandom(c.Seed + 44000)
	fixed := codes(c.Seed)
	if c.Names == "sphere" {
		fixed = sphereCodes(c.Seed)
	}
	rotate := c.fixedKin() || c.Task == "rotate"
	if c.fixed() {
		copy(m.emb.x, fixed)
	}
	for range o.step {
		for range c.Batch {
			next()
		}
		if rotate {
			for range 4 {
				rot.Uniform()
			}
		}
	}
	start := time.Now()
	for o.step < *steps {
		lr, age, warm := c.schedule(o.step)
		m.clear()
		if rotate {
			rotateCodes(m.emb.x, fixed, rot)
		}
		res, e := trainBatch(m, c, next, warm, o.step, gpu)
		if e != nil {
			return e
		}
		if !finite(res.loss) {
			return fmt.Errorf("nonfinite loss at step %d", o.step+1)
		}
		if e = o.update(res.n, age, lr, c.Task != "ja" && c.Task != "wm"); e != nil {
			return e
		}
		if c.fixed() {
			copy(m.emb.x, fixed)
		}
		if o.step == 1 || o.step%50 == 0 || o.step == *steps {
			fmt.Printf("step=%d loss=%.6f acc=%.4f lr=%.7g elapsed=%s\n", o.step, res.loss/float64(res.n), float64(res.hits)/float64(res.n), lr, time.Since(start).Round(time.Millisecond))
		}
		if *interval > 0 && o.step%*interval == 0 && o.step < *steps {
			if e = o.state(state, d.digest, false); e != nil {
				return e
			}
		}
	}
	if e = o.state(state, d.digest, false); e != nil {
		return e
	}
	if e = m.export(dir + "/model.safetensors"); e != nil {
		return e
	}
	report := map[string]any{"device": *device, "step": o.step, "parameters": m.count(), "training_rows": len(d.rows)}
	if len(d.valid) > 0 && *validation != 0 {
		var r metrics
		limit := min(len(d.valid), c.Batch)
		if c.Task == "identity" {
			limit = len(d.valid)
		}
		if *validation > 0 {
			limit = *validation
		}
		for _, x := range d.valid[:limit] {
			m.sample(x, 0, false, &r)
		}
		if !finite(r.loss) {
			return fmt.Errorf("nonfinite validation loss")
		}
		fmt.Printf("held_out rows=%d targets=%d loss=%.6f acc=%.4f\n", limit, r.n, r.loss/float64(r.n), float64(r.hits)/float64(r.n))
		report["validation"] = map[string]any{"rows": limit, "targets": r.n, "loss": r.loss / float64(r.n), "correct": r.hits}
	}
	if e = saveJSON(dir+"/metrics.json", report); e != nil {
		return e
	}
	fmt.Println(dir + "/model.safetensors")
	return nil
}

func finite(x float64) bool { return !math.IsInf(x, 0) && !math.IsNaN(x) }

type accelerator interface {
	batch(*model, []example, int, *metrics) error
	close()
}

func trainBatch(m *model, c config, next func() example, warm, step int, gpu accelerator) (metrics, error) {
	var res metrics
	if gpu != nil {
		batch := make([]example, c.Batch)
		for i := range batch {
			batch[i] = next()
		}
		err := gpu.batch(m, batch, warm, &res)
		return res, err
	}
	for j := range c.Batch {
		x := next()
		if c.drills() {
			x = c.drill(x.ids, j)
		}
		m.supervise(x, warm, true, &res, c, step, j)
	}
	return res, nil
}
