package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
)

var words = strings.Fields("太郎 花子 翔 葵 蓮 結衣 鍵 本 傘 台所 書斎 玄関")
var relations = []string{"持ち主", "場所", "親"}

type tensor struct {
	Dtype   string
	Shape   []int
	Offsets [2]int `json:"data_offsets"`
}
type weights map[string][]float32

// Only the little-endian, packed FP32 checkpoints used by this repository.
func readWeights(path string) (weights, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if len(b) < 8 || binary.LittleEndian.Uint64(b) > uint64(len(b)-8) {
		return nil, fmt.Errorf("invalid safetensors header: %s", path)
	}
	n := 8 + int(binary.LittleEndian.Uint64(b))
	var meta map[string]json.RawMessage
	if e = json.Unmarshal(b[8:n], &meta); e != nil {
		return nil, e
	}
	b = b[n:]
	w := weights{}
	used := make([]bool, len(b)/4)
	total := 0
	for name, raw := range meta {
		if name == "__metadata__" {
			continue
		}
		var t tensor
		if e = json.Unmarshal(raw, &t); e != nil {
			return nil, e
		}
		a, z := t.Offsets[0], t.Offsets[1]
		if t.Dtype != "F32" || a < 0 || a >= z || z > len(b) || a%4 != 0 || z%4 != 0 {
			return nil, fmt.Errorf("invalid tensor %s", name)
		}
		size := 1
		for _, d := range t.Shape {
			if d <= 0 || size > len(b)/4/d {
				return nil, fmt.Errorf("invalid shape %s", name)
			}
			size *= d
		}
		if size != (z-a)/4 {
			return nil, fmt.Errorf("wrong size %s", name)
		}
		v := make([]float32, size)
		for i := range v {
			j := a/4 + i
			if used[j] {
				return nil, fmt.Errorf("overlap %s", name)
			}
			used[j] = true
			v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[j*4:]))
			if !finite(v[i]) {
				return nil, fmt.Errorf("nonfinite %s", name)
			}
		}
		w[name] = v
		total += size
	}
	if total*4 != len(b) {
		return nil, fmt.Errorf("unclaimed weights")
	}
	return w, nil
}
func finite(f float32) bool { return !math.IsInf(float64(f), 0) && !math.IsNaN(float64(f)) }

func kinHeader() error {
	path := os.Getenv("PI_LLM_KIN_WEIGHTS")
	if path == "" {
		path = "ja/kin/wm_42.safetensors"
	}
	w, e := readWeights(path)
	if e != nil {
		return e
	}
	var out strings.Builder
	array := func(name string, dims []int, values []float32) {
		fmt.Fprintf(&out, "static const float %s", name)
		for _, d := range dims {
			fmt.Fprintf(&out, "[%d]", d)
		}
		out.WriteByte('=')
		var emit func([]int)
		emit = func(shape []int) {
			if len(shape) == 0 {
				fmt.Fprintf(&out, "%xf", values[0])
				values = values[1:]
				return
			}
			out.WriteByte('{')
			for i := range shape[0] {
				if i > 0 {
					out.WriteByte(',')
				}
				emit(shape[1:])
			}
			out.WriteByte('}')
		}
		emit(dims)
		out.WriteString(";\n")
	}
	var err error
	group := func(name string, dims []int, keys ...string) {
		if err != nil {
			return
		}
		count := 1
		for _, d := range dims {
			count *= d
		}
		var values []float32
		for _, k := range keys {
			if len(w[k])*len(keys) != count {
				err = fmt.Errorf("missing or incompatible tensor %s", k)
				return
			}
			values = append(values, w[k]...)
			delete(w, k)
		}
		array(name, dims, values)
	}
	group("embedding", []int{24, 8}, "embed.weight")
	group("final_norm", []int{8}, "final.weight")
	group("boundary", []int{2, 2, 4}, "boundary")
	for i, k := range []string{"att", "ff", "q", "out", "up", "gate", "down"} {
		var keys []string
		for j := range 5 {
			keys = append(keys, fmt.Sprintf("layers.%d.%s.weight", j, k))
		}
		group("layer_"+k, []int{5, []int{8, 8, 64, 64, 192, 192, 192}[i]}, keys...)
	}
	for i, k := range []string{"pre", "post", "bias", "router"} {
		suffix := []string{"pre.weight", "post.weight", "router.bias", "router.weight"}[i]
		group(k, []int{2, []int{8, 8, 10, 240}[i]}, "kmix."+suffix, "vmix."+suffix)
	}
	group("project", []int{2, 2, 32}, "kmix.proj.0.weight", "kmix.proj.1.weight", "vmix.proj.0.weight", "vmix.proj.1.weight")
	group("kn", []int{2, 4}, "kn.0.weight", "kn.1.weight")
	if err != nil {
		return err
	}
	if len(w) != 0 {
		return fmt.Errorf("unexpected weights")
	}
	for i, fn := range []func(float64) float64{math.Cos, math.Sin} {
		var v []float32
		for p := range 6 {
			for _, f := range []float64{1, .01} {
				v = append(v, float32(fn(float64(p)*f)))
			}
		}
		array([]string{"rcos", "rsin"}[i], []int{6, 2}, v)
	}
	fmt.Fprintf(&out, "static const char *const labels[]={\"%s\"};\n", strings.Join(words, "\",\""))
	_, e = fmt.Print(out.String())
	return e
}
