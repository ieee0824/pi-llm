package train

import (
	"bytes"
	"math"
	"os"
	"slices"
	"testing"
)

func TestGradients(t *testing.T) {
	for _, name := range []string{"kin", "relation", "time_shift", "grammar"} {
		t.Run(name, func(t *testing.T) {
			arch := "tf"
			if name == "kin" {
				arch = "wm"
			}
			s, _, e := (config{Task: name, Arch: arch, Width: 8}).spec()
			if e != nil {
				t.Fatal(e)
			}
			m := newModel(s, 42)
			x := example{[]int{6, 1, 12, 12, 18, 6, 1}, []int{2, 5, 6}}
			var r metrics
			m.sample(x, 0, true, &r)
			loss := func() float64 { var q metrics; m.sample(x, 0, false, &q); return q.loss }
			for _, k := range m.names {
				a := m.w[k]
				idx := 0
				for i, g := range a.g {
					if math.Abs(float64(g)) > math.Abs(float64(a.g[idx])) {
						idx = i
					}
				}
				g := float64(a.g[idx])
				prev := a.x[idx]
				const eps = .0005
				a.x[idx] = prev + eps
				hi := loss()
				a.x[idx] = prev - eps
				lo := loss()
				a.x[idx] = prev
				fd := (hi - lo) / (2 * eps)
				if !finite(g) || !finite(fd) || math.Abs(fd-g) > .003+.015*math.Abs(g) {
					t.Errorf("%s[%d] analytic %.7g finite difference %.7g", k, idx, g, fd)
				}
			}
		})
	}
}

func TestResume(t *testing.T) {
	t.Chdir(t.TempDir())
	if e := os.MkdirAll("build/prepare/kin", 0755); e != nil {
		t.Fatal(e)
	}
	input := []byte("{\"ids\":[6,1,12,12,18,6,1]}\n{\"ids\":[6,1,12,13,18,6,6]}\n{\"ids\":[6,1,12,12,18,2,2]}\n{\"ids\":[6,1,12,13,18,2,2]}\n")
	file := "build/prepare/kin/train.jsonl"
	if e := os.WriteFile(file, input, 0600); e != nil {
		t.Fatal(e)
	}
	for _, args := range [][]string{{"kin", "--run", "full", "--steps", "6"}, {"kin", "--run", "split", "--steps", "2"}, {"kin", "--run", "split", "--steps", "6", "--resume"}} {
		if e := Run(args); e != nil {
			t.Fatal(e)
		}
	}
	for _, file := range []string{"model.safetensors", "state.bin"} {
		a, e := os.ReadFile("build/train/full/" + file)
		if e != nil {
			t.Fatal(e)
		}
		b, e := os.ReadFile("build/train/split/" + file)
		if e != nil || !bytes.Equal(a, b) {
			t.Fatalf("resume diverged: %s %v", file, e)
		}
	}
	if e := os.WriteFile(file, append(input, '\n'), 0600); e != nil {
		t.Fatal(e)
	}
	if Run([]string{"kin", "--run", "split", "--resume"}) == nil {
		t.Fatal("accepted changed dataset")
	}
}

func TestOverfit(t *testing.T) {
	for _, arch := range []string{"tf", "wm"} {
		s, _, _ := (config{Task: "kin", Arch: arch, Width: 8}).spec()
		m := newModel(s, 42)
		o := newOptimizer(m)
		x := answer([]int{6, 1, 12, 12, 18, 6, 1}, false)
		for i := range 30 {
			m.clear()
			var r metrics
			m.sample(x, 0, true, &r)
			if e := o.update(r.n, i, .002, true); e != nil {
				t.Fatal(e)
			}
		}
		var r metrics
		m.sample(x, 0, false, &r)
		if r.loss > .05 || r.hits != 1 {
			t.Errorf("%s failed to learn: %+v", arch, r)
		}
	}
}

func TestCheckpointInteroperability(t *testing.T) {
	for _, task := range []string{"kin", "time_shift"} {
		arch := "tf"
		if task == "kin" {
			arch = "wm"
		}
		s, _, _ := (config{Task: task, Arch: arch, Width: 8}).spec()
		src := newModel(s, 1)
		dst := newModel(s, 2)
		path := t.TempDir() + "/model.safetensors"
		if e := src.export(path); e != nil {
			t.Fatal(e)
		}
		if e := dst.load(path); e != nil {
			t.Fatal(e)
		}
		for k, a := range src.w {
			if !slices.Equal(a.x, dst.w[k].x) {
				t.Fatal(k)
			}
		}
	}
}

func TestControlGradients(t *testing.T) {
	m := newModel(shape{8, 24, 24, 4, 5, "wm", 0}, 42)
	f := frozen{m, map[[6]int][]float32{}}
	for _, multi := range []bool{false, true} {
		var o controls
		value := func() dual {
			p, s := o.values()
			if multi {
				return f.swaps([]int{0, 12, 2, 13, 4, 14, 0, 2, 2, 4, 18, 0, 13}, p, s)
			}
			return f.kin([]fact{{6, 1, 12}, {6, 2, 12}, {0, 9, 13}, {3, 5, 14}}, 6, 12, 2, p, s)
		}
		v := value()
		for i, g := range []float64{v.order, v.scale} {
			const eps = 1e-5
			o.c[i] = eps
			hi := value()
			o.c[i] = -eps
			lo := value()
			o.c[i] = 0
			fd := (hi.x - lo.x) / (2 * eps)
			if math.Abs(fd-g) > 1e-7 {
				t.Fatalf("multi=%v control %d: %g != %g", multi, i, g, fd)
			}
		}
	}
}

func TestBridgeGradient(t *testing.T) {
	var base prefixes
	for i := range base {
		for r := range 2 {
			for c := range 2 {
				for j := range 6 {
					a := alloc(4)
					for k := range a.x {
						a.x[k] = float32(i+k+1) / 8
					}
					base[i][r][c][j] = a
				}
			}
		}
	}
	w := alloc(192)
	for i := range w.x {
		w.x[i] = .12
	}
	value := func(back bool) float32 {
		tr := tape{eval: !back}
		p := exchange(&tr, &base, w)
		z := p[0][0][0][1]
		z.g[1] = 1
		if back {
			tr.back()
		}
		return z.x[1]
	}
	value(true)
	for _, i := range []int{1, 65, 129} {
		old := w.x[i]
		w.x[i] = old + .002
		hi := value(false)
		w.x[i] = old - .002
		lo := value(false)
		w.x[i] = old
		if math.Abs(float64(w.g[i]-(hi-lo)/.004)) > 2e-5 || w.g[i] == 0 {
			t.Errorf("bridge %d: %g vs %g", i, w.g[i], (hi-lo)/.004)
		}
	}
}

func TestNoFutureLeak(t *testing.T) {
	for _, arch := range []string{"tf", "wm"} {
		m := newModel(shape{8, 24, 24, 4, 5, arch, 0}, 42)
		tr := tape{eval: true}
		a := m.forward(&tr, []int{1, 2, 3, 4, 5, 6}, 0)
		b := m.forward(&tr, []int{1, 2, 3, 4, 8, 9}, 0)
		for i := range 4 {
			if !slices.Equal(a[i].x, b[i].x) {
				t.Fatalf("%s attends to future at %d", arch, i)
			}
		}
	}
}
