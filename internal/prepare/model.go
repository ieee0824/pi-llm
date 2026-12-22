package prepare

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const root = "build/prepare/"

func save(path string, data []byte) error {
	path = root + path
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type layout struct {
	d, f, v, h int
	standard   bool
}

var models = map[string]layout{
	"ja": {128, 384, 256, 16, true}, "wm": {128, 384, 576, 16, false}, "ten": {384, 1152, 4096, 32, false},
	"base": {384, 1152, 8192, 32, false}, "hundred": {1152, 4352, 8192, 32, false}, "merged": {1152, 1152, 8192, 32, false},
}

type field struct {
	name  string
	shape []int
	quant bool
}

func (m layout) fields() []field {
	d, f, h := m.d, m.f, m.h
	var fields []field
	add := func(name string, q bool, dims ...int) { fields = append(fields, field{name, dims, q}) }
	add("embed.weight", true, m.v, d)
	keys := "att q out ff gate down up"
	if m.standard {
		keys = "att q k v out ff gate down up"
	}
	for _, k := range strings.Fields(keys) {
		for i := range 5 {
			key := fmt.Sprintf("layers.%d.%s.weight", i, k)
			switch k {
			case "att", "ff":
				add(key, false, d)
			case "k", "v":
				add(key, true, d/2, d)
			case "up", "gate":
				add(key, true, f, d)
			case "down":
				add(key, true, d, f)
			default:
				add(key, true, d, d)
			}
		}
	}
	add("final.weight", false, d)
	if !m.standard {
		for _, p := range []string{"kmix.", "vmix."} {
			add(p+"pre.weight", false, d)
			add(p+"router.weight", false, 10, 3*d)
			add(p+"router.bias", false, 10)
			add(p+"post.weight", false, d)
			for i := range 2 {
				add(fmt.Sprintf("%sproj.%d.weight", p, i), true, d/2, d)
			}
		}
		for i := range 2 {
			add(fmt.Sprintf("kn.%d.weight", i), false, h)
		}
		add("boundary", false, 2, 2, 1, d/(2*h), 1, h)
	}
	return fields
}

func (f field) size() int {
	n := 1
	for _, v := range f.shape {
		n *= v
	}
	return n
}

type tensor struct {
	Type  string `json:"dtype"`
	Shape []int  `json:"shape"`
	Range []int  `json:"data_offsets"`
}

var le = binary.LittleEndian

func readModel(path string, m layout) (map[string][]float32, error) {
	return readFields(path, m.fields())
}

// ModelShapes shares the Pi export layout with the training code.
func ModelShapes(d, f, v, h int, standard bool) map[string][]int {
	out := map[string][]int{}
	for _, s := range (layout{d, f, v, h, standard}).fields() {
		out[s.name] = s.shape
	}
	return out
}

// LoadFP32 validates the entire checkpoint before handing it to the trainer.
func LoadFP32(path string, shapes map[string][]int) (map[string][]float32, error) {
	fields := make([]field, 0, len(shapes))
	for k, v := range shapes {
		fields = append(fields, field{k, v, false})
	}
	return readFields(path, fields)
}

func readFields(path string, fields []field) (map[string][]float32, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, e
	}
	if len(b) < 8 || le.Uint64(b) > uint64(len(b)-8) || le.Uint64(b) > 1<<20 {
		return nil, fmt.Errorf("invalid header in %s", path)
	}
	end := 8 + int(le.Uint64(b))
	var header map[string]json.RawMessage
	if e = json.Unmarshal(b[8:end], &header); e != nil {
		return nil, e
	}
	delete(header, "__metadata__")
	data := b[end:]
	out := map[string][]float32{}
	var spans [][]int
	for _, f := range fields {
		var t tensor
		if json.Unmarshal(header[f.name], &t) != nil || t.Type != "F32" || !slices.Equal(t.Shape, f.shape) || len(t.Range) != 2 || t.Range[0] < 0 || t.Range[1] > len(data) || t.Range[1] < t.Range[0] || t.Range[1]-t.Range[0] != 4*f.size() {
			return nil, fmt.Errorf("%s: expected F32 %s %v, got %v", path, f.name, f.shape, t)
		}
		spans = append(spans, t.Range)
		a := make([]float32, f.size())
		for i := range a {
			bits := le.Uint32(data[t.Range[0]+4*i:])
			if bits&0x7f800000 == 0x7f800000 {
				return nil, fmt.Errorf("nonfinite %s", f.name)
			}
			a[i] = math.Float32frombits(bits)
		}
		out[f.name] = a
	}
	slices.SortFunc(spans, func(a, b []int) int { return a[0] - b[0] })
	pos := 0
	for _, s := range spans {
		if s[0] != pos {
			return nil, fmt.Errorf("non-contiguous tensors")
		}
		pos = s[1]
	}
	if pos != len(data) || len(header) != len(out) {
		return nil, fmt.Errorf("unexpected tensors or trailing bytes")
	}
	return out, nil
}

func appendFP(b []byte, a []float32) []byte {
	for _, x := range a {
		b = le.AppendUint32(b, math.Float32bits(x))
	}
	return b
}

func matrix(b []byte, a []float32, width int) []byte {
	scales := make([]float32, len(a)/width)
	for i := range scales {
		row := a[i*width : (i+1)*width]
		peak := float32(1e-9)
		for _, x := range row {
			peak = max(peak, x, -x)
		}
		scale := peak / 127
		scales[i] = scale
		for _, x := range row {
			b = append(b, byte(int8(math.RoundToEven(float64(x/scale)))))
		}
	}
	return appendFP(b, scales)
}

func quantize(name, path string) error {
	m, ok := models[name]
	if !ok || name == "base" {
		return fmt.Errorf("unknown model %q", name)
	}
	w, e := readModel(path, m)
	if e != nil {
		return e
	}
	b := make([]byte, 0, estimate(m)/4+1024*1024)
	for _, f := range m.fields() {
		if f.quant {
			b = matrix(b, w[f.name], f.shape[1])
		} else {
			b = appendFP(b, w[f.name])
		}
	}
	return save(name+"/weights.bin", b)
}

func estimate(m layout) int {
	n := 0
	for _, f := range m.fields() {
		n += 4 * f.size()
	}
	return n
}

func convert(mode, path string) error {
	src, dst, file := "hundred", "merged", "merged/fold.safetensors"
	switch mode {
	case "widen":
		src, dst, file = "base", "hundred", "hundred/wide.safetensors"
	case "remap":
		src, dst, file = "ten", "base", "hundred/initial.safetensors"
	case "fold":
	default:
		return fmt.Errorf("unknown conversion %q", mode)
	}
	w, e := readModel(path, models[src])
	if e != nil {
		return e
	}
	if mode == "remap" {
		w["embed.weight"], e = remap(w["embed.weight"])
		if e != nil {
			return e
		}
	}
	fields := models[dst].fields()
	header := map[string]tensor{}
	pos := 0
	for _, f := range fields {
		end := pos + 4*f.size()
		header[f.name] = tensor{"F32", f.shape, []int{pos, end}}
		pos = end
	}
	h, e := json.Marshal(header)
	if e != nil {
		return e
	}
	h = append(h, bytes.Repeat([]byte(" "), (-len(h))&7)...)
	b := make([]byte, 8, 8+len(h)+pos)
	le.PutUint64(b, uint64(len(h)))
	b = append(b, h...)
	rng := rand.New(rand.NewPCG(100, 42))
	for _, f := range fields {
		a := w[f.name]
		if mode == "widen" {
			a = widen(f, a, rng)
		} else if mode == "fold" && strings.HasSuffix(f.name, "down.weight") {
			a = fold(a, models[src].f, models[dst].f)
		} else {
			a = a[:f.size()]
		}
		if len(a) != f.size() {
			return fmt.Errorf("bad conversion %s", f.name)
		}
		b = appendFP(b, a)
	}
	return save(file, b)
}

// Preserve special IDs and shared tokens. Initialize only new embeddings.
func remap(old []float32) ([]float32, error) {
	vocab := func(name string) ([]string, error) {
		raw, e := os.ReadFile("ja/" + name + "/tokens.json")
		if e != nil {
			return nil, e
		}
		var v []string
		if e = json.Unmarshal(raw, &v); e != nil {
			return nil, e
		}
		if len(v) != models[name].v-3 || len(lookup(v)) != len(v) {
			return nil, fmt.Errorf("invalid vocabulary %s", name)
		}
		return v, nil
	}
	v, e := vocab("ten")
	if e != nil {
		return nil, e
	}
	ids := lookup(v)
	next, e := vocab("hundred")
	if e != nil {
		return nil, e
	}
	d := models["base"].d
	out := make([]float32, models["base"].v*d)
	copy(out, old[:3*d])
	rng := rand.New(rand.NewPCG(100, 42))
	var copied int
	for i, s := range next {
		row := out[(i+3)*d : (i+4)*d]
		if id, ok := ids[s]; ok {
			copy(row, old[id*d:])
			copied++
			continue
		}
		for j := range row {
			row[j] = float32(rng.NormFloat64() / math.Sqrt(float64(d)))
		}
	}
	fmt.Printf("copied embeddings: %d/%d\n", copied+3, len(next)+3)
	return out, nil
}

func fold(a []float32, width, target int) []float32 {
	out := make([]float32, len(a)/width*target)
	for i, x := range a {
		out[i/width*target+(i%width)%target] += x
	}
	return out
}

// Duplicate input channels with unequal shares that sum to one per source.
// Router rows consist of three independent groups. Boundary repeats per head.
func widen(f field, a []float32, rng *rand.Rand) []float32 {
	if len(a) == f.size() {
		return a
	}
	b := make([]float32, f.size())
	d := models["base"].d
	switch {
	case f.name == "boundary":
		for i := range b {
			span := d / 2
			b[i] = a[i/(3*span)*span+i%span]
		}
	case len(f.shape) == 1:
		for i := range b {
			b[i] = a[i%d]
			if f.name == "final.weight" {
				b[i] /= 3
			}
		}
	case f.name == "embed.weight":
		for i := range b {
			b[i] = a[i/(3*d)*d+i%d]
		}
	default:
		old, n := d, f.shape[1]
		if strings.HasSuffix(f.name, "router.weight") {
			n /= 3
		}
		if strings.HasSuffix(f.name, "down.weight") {
			old = models["base"].f
		}
		factors := make([]float32, n)
		sums := make([]float32, old)
		for i := range factors {
			factors[i] = 1 + .12*(2*rng.Float32()-1)
			sums[i%old] += factors[i]
		}
		for i := range factors {
			factors[i] /= sums[i%old]
		}
		for i := range b {
			b[i] = a[(i/n*old)%len(a)+(i%n)%old] * factors[i%n]
		}
	}
	return b
}

// PixelABytes serializes a one-pass Pixel A model without changing the local dictionary.
func PixelABytes(prefix string) ([]byte, []byte, error) {
	return pixelBytes(prefix, "")
}

// PixelW2Bytes adds the second-pass adapters and the checkpoint-bound recall head.
func PixelW2Bytes(prefix, recall string) ([]byte, []byte, error) {
	if recall == "" {
		return nil, nil, fmt.Errorf("Pixel W2 requires --recall-weights")
	}
	return pixelBytes(prefix, recall)
}

// Order matches the trailing fields in infer.c. Queries have ranks 1,1,1,1,2,
// and both value projections have rank 6. A and B are grouped separately.
func pixelAdapters() []field {
	var fields []field
	for _, tag := range []string{"a", "b"} {
		for i, rank := range []int{1, 1, 1, 1, 2} {
			shape := []int{rank, 96}
			if tag == "b" {
				shape = []int{96, rank}
			}
			fields = append(fields, field{fmt.Sprintf("layers.%d.q%s.weight", i, tag), shape, false})
		}
	}
	for _, tag := range []string{"a", "b"} {
		for i := range 2 {
			shape := []int{6, 96}
			if tag == "b" {
				shape = []int{48, 6}
			}
			fields = append(fields, field{fmt.Sprintf("vmix.proj.%d.%s.weight", i, tag), shape, false})
		}
	}
	return fields
}

func pixelBytes(prefix, recall string) ([]byte, []byte, error) {
	var meta struct {
		Mode, Alphabet, Loop, QueryLoRA string
		FFNWidth                        int
	}
	raw, err := os.ReadFile(prefix + ".json")
	if err != nil {
		return nil, nil, err
	}
	if err = json.Unmarshal(raw, &meta); err != nil {
		return nil, nil, err
	}
	letters := []rune(meta.Alphabet)
	if meta.Mode != "A" || len(letters) != 4096 {
		return nil, nil, fmt.Errorf("expected Pixel A with 4096 characters")
	}
	seen := map[rune]bool{}
	for _, r := range letters {
		if seen[r] || r < 32 {
			return nil, nil, fmt.Errorf("invalid alphabet character %q", r)
		}
		seen[r] = true
	}
	m := layout{96, 320, 4352, 8, false}
	fields := m.fields()
	var mix []float32
	if recall != "" {
		if meta.Loop != "W2" || meta.QueryLoRA != "second-qv" || (meta.FFNWidth != 0 && meta.FFNWidth != m.f) {
			return nil, nil, fmt.Errorf("expected Pixel A/W2 with second-qv and FFN width 320")
		}
		coeff, err := ReadRecallWeights(prefix, recall)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range coeff {
			if math.Abs(c) > math.MaxFloat32 {
				return nil, nil, fmt.Errorf("recall coefficient overflows FP32")
			}
			mix = append(mix, float32(c))
		}
		fields = append(fields, pixelAdapters()...)
	} else if meta.Loop != "" || meta.QueryLoRA != "" || (meta.FFNWidth != 0 && meta.FFNWidth != m.f) {
		return nil, nil, fmt.Errorf("expected a one-pass Pixel A checkpoint")
	}
	w, err := readFields(prefix+".safetensors", fields)
	if err != nil {
		return nil, nil, err
	}
	size := len(mix)
	for _, f := range fields {
		size += f.size()
	}
	b := make([]byte, 0, 4*size)
	for _, f := range fields {
		b = appendFP(b, w[f.name])
	}
	return appendFP(b, mix), []byte(meta.Alphabet), nil
}

func exportPixelA(prefix, recall string) error {
	b, alphabet, err := pixelBytes(prefix, recall)
	if err != nil {
		return err
	}
	if err := save("pixel-a/weights.bin", b); err != nil {
		return err
	}
	return save("pixel-a/alphabet.txt", alphabet)
}
