//go:build sarafm

// Run inside the same Mac package as the original Sarashina BF16 trial.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type qkvBias struct{ q, k, v []float32 }

func readQwen(dir string) (*weights, []qkvBias) {
	var cfg struct {
		architecture
		Tied    bool   `json:"tie_word_embeddings"`
		Sliding bool   `json:"use_sliding_window"`
		Kind    string `json:"model_type"`
		Act     string `json:"hidden_act"`
	}
	config, e := os.ReadFile(filepath.Join(dir, "config.json"))
	check(e)
	check(json.Unmarshal(config, &cfg))
	require(cfg.Tied && !cfg.Sliding && cfg.Kind == "qwen2" && cfg.Act == "silu" && cfg.KV == 2 && cfg.H > 0 && cfg.H%cfg.KV == 0 && cfg.D%cfg.H == 0 && cfg.Theta == 1e6 && cfg.Eps == 1e-6, "Qwen architecture")
	cfg.Head = cfg.D / cfg.H
	f, e := os.Open(filepath.Join(dir, "model.safetensors"))
	check(e)
	defer f.Close()
	size := le.Uint64(read(f, 8))
	require(size > 0 && size < 1<<24, "header")
	hdr := read(f, int(size))
	ts := parse(hdr)
	st, e := f.Stat()
	check(e)
	require(st.Size() == int64(8+len(hdr)+ts[len(ts)-1].Span[1]), "size")
	w := &weights{architecture: cfg.architecture, file: f, index: map[string]record{}}
	byName := map[string][]float32{}
	for _, t := range ts {
		start := int64(8 + len(hdr) + t.Span[0])
		if strings.HasSuffix(t.Name, ".bias") {
			require(len(t.Shape) == 1, "bias shape")
			b := make([]byte, t.Span[1]-t.Span[0])
			_, err := f.ReadAt(b, start)
			check(err)
			v := make([]float32, t.Shape[0])
			for i := range v {
				v[i] = bf(le.Uint16(b[i*2:]))
			}
			byName[t.Name] = v
		} else {
			require(strings.HasSuffix(t.Name, ".weight"), "unknown tensor %s", t.Name)
			w.index[t.Name] = record{t, start}
		}
	}
	require(len(w.index) == 9*w.Layers+2 && len(byName) == 3*w.Layers, "tensor count")
	bias := make([]qkvBias, w.Layers)
	for l := range bias {
		b := fmt.Sprintf("model.layers.%d.self_attn.", l)
		bias[l] = qkvBias{byName[b+"q_proj.bias"], byName[b+"k_proj.bias"], byName[b+"v_proj.bias"]}
		require(len(bias[l].q) == w.D && len(bias[l].k) == w.KV*w.Head && len(bias[l].v) == w.KV*w.Head, "QKV bias shape")
	}
	mem, c := resident(w)
	c[head] = c["model.embed_tokens"]
	require(len(c[head]) > 0, "embedding")
	return mem, bias
}

func addBias(data, b []float32) {
	require(len(data)%len(b) == 0, "bias size")
	for i := 0; i < len(data); i += len(b) {
		residual(data[i:i+len(b)], b)
	}
}

// The projection matrices are the same shape as in the Llama path. Qwen2
// adds Q/K/V bias before rotary position encoding and BF16 cache storage.
func qwenStep(base *weights, bias []qkvBias, kv *storedKV, ids []int) []float32 {
	w := *base
	x := w.embeddings(ids)
	for l, b := range bias {
		w.attention = func(_ []int, q, k, v []float32) []float32 {
			addBias(q, b.q)
			addBias(k, b.k)
			addBias(v, b.v)
			return kv.cacheAttention(l, q, k, v)
		}
		w.block(l, x, []int{0, len(ids)})
	}
	kv.used += len(ids)
	return w.linear(head, w.norm("model.norm", x[len(x)-w.D:]), w.D, w.V)
}

type asmAnswer struct {
	Prompt              string
	InputIDs, OutputIDs []int
	Stop, Answer        string
}

func runComparison(args []string) {
	require(len(args) == 2, "expected model name and output directory")
	name, out := args[0], args[1]
	var w *weights
	var bias []qkvBias
	var encode func(string) []int
	var decode func([]int) string
	var eos func(int) bool
	switch name {
	case "sarashina-1b":
		dir := "build/sarashina/1b"
		t := textModelFrom(dir)
		encode = func(s string) []int { return promptIDs(t, s) }
		decode = t.decoded
		eos = func(n int) bool { return n == 2 }
		src := openWeights(dir, 0)
		require(src.D == 1792 && src.Head == 112 && src.group == 0, "Sarashina model")
		w, _ = resident(src)
		check(src.file.Close())
	case "qwen-0.5b", "qwen-1.5b":
		dir := filepath.Join("build/asm-comparison", name)
		t := newQwenTokenizer(dir)
		encode, decode, eos = t.prompt, t.decode, t.isEOS
		w, bias = readQwen(dir)
	default:
		panic(name)
	}
	fmt.Printf("%s layers=%d hidden=%d kv_heads=%d\n", name, w.Layers, w.D, w.KV)
	const limit = 256
	for i := 1; i <= 3; i++ {
		filename := fmt.Sprintf("q%d.json", i)
		raw, e := os.ReadFile(filepath.Join("experiments/2026-12-24-sarashina-asm", filename))
		check(e)
		var old asmAnswer
		check(json.Unmarshal(raw, &old))
		r := asmAnswer{Prompt: old.Prompt, InputIDs: encode(old.Prompt), Stop: "limit"}
		if bias == nil {
			require(slices.Equal(r.InputIDs, old.InputIDs), "different Sarashina IDs")
		}
		fmt.Printf("Q%d input=%d\n", i, len(r.InputIDs))
		kv := newKV(w.architecture, len(r.InputIDs)+limit)
		input := r.InputIDs
		for step := 0; step < limit; step++ {
			var logits []float32
			if bias == nil {
				logits = kv.advance(w, input, true)
			} else {
				logits = qwenStep(w, bias, kv, input)
			}
			next, z := normalize(logits)
			require(!math.IsNaN(z) && !math.IsInf(z, 0), "non-finite logits")
			if eos(next) {
				r.Stop = "eos"
				break
			}
			r.OutputIDs = append(r.OutputIDs, next)
			input = []int{next}
		}
		r.Answer = decode(r.OutputIDs)
		b, e := json.MarshalIndent(r, "", "  ")
		check(e)
		check(os.WriteFile(filepath.Join(out, filename), append(b, '\n'), 0644))
		fmt.Printf("Q%d output=%d stop=%s\n%s\n", i, len(r.OutputIDs), r.Stop, r.Answer)
	}
}
func init() { actions["compare-asm"] = runComparison }
