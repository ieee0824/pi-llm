package train

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Each pass has independent history at the same token positions.
// Four snapshots per prefix reproduce the alternating parallel sweeps.
// A position contributes its current KV to a sweep before being updated.
type pixelDecoder struct {
	m     *model
	c     pixelCodec
	cache [][4][2][]kv
	pos   int
}

func decoder(m *model, c pixelCodec) *pixelDecoder {
	d := &pixelDecoder{m: m, c: c, cache: make([][4][2][]kv, c.Loop.passes())}
	half := m.d / 2
	bd := m.w["boundary"]
	for j := range d.cache {
		for t := range d.cache[j] {
			for i := range 2 {
				d.cache[j][t][i] = []kv{{bd.part(i*half, half), bd.part((2+i)*half, half)}}
			}
		}
	}
	return d
}

func (d *pixelDecoder) push(z symbol) vec {
	m := d.m
	t := &tape{eval: true}
	x := d.c.input(m, t, z)
	for j := range d.cache {
		x = d.pass(t, x, j)
	}
	d.pos++
	return t.norm(m.final, x)
}

func (d *pixelDecoder) pass(t *tape, x vec, pass int) vec {
	m, pos := d.m, d.pos
	cache := &d.cache[pass]
	pair := m.pool(t, [5]vec{x, x, x, x, x}, pos, pass)
	var y vec
	for turn := range 4 {
		if turn%2 == pos%2 {
			h := x
			var states [5]vec
			for i, b := range m.blocks {
				states[i] = h
				for range d.c.Loop.applications(i) {
					q := t.rotate(m.projectQuery(t, h, i, pass), m.h, pos)
					h = m.layer(t, b, h, q, cache[turn][i%2])
				}
			}
			y = h
			if turn < 3 {
				next := m.pool(t, states, pos, pass)
				for k := range 2 {
					cache[turn][k] = append(cache[turn][k], pair[k])
				}
				pair = next
				continue
			}
		}
		for k := range 2 {
			cache[turn][k] = append(cache[turn][k], pair[k])
		}
	}
	return y
}

func (d *pixelDecoder) generate(prompt string, n int, rng *rand.Rand) ([]byte, time.Duration) {
	t := &tape{eval: true}
	var h vec
	z := absent
	for _, p := range d.c.encode(prompt) {
		if d.c.Mode == "C" && p[2] < 0 {
			z = p
			break
		}
		h = d.push(p)
	}
	if h.x == nil {
		h = d.push(symbol{0, 0, 0, -1})
	}
	start := time.Now()
	var out []byte
	for len(out) < n {
		known := 0
		for j := range d.c.widths {
			if z[j] >= 0 {
				known++
				continue
			}
			if d.c.Mode == "D" && j > 0 && j >= utfWidth(z[0]) {
				break
			}
			scores := d.c.logits(d.m, t, h, z, j).x
			z[j] = slices.Index(scores, slices.Max(scores))
			if rng != nil {
				softmax(scores)
				u := rng.Float64()
				for k, p := range scores {
					u -= float64(p)
					if u < 0 {
						z[j] = k
						break
					}
				}
			}
		}
		out = append(out, d.c.bytes(z)[known:]...)
		if len(out) < n {
			h = d.push(z)
		}
		z = absent
	}
	return out, time.Since(start)
}

func invalidBytes(b []byte) (bad, partial int) {
	for len(b) > 0 {
		if !utf8.FullRune(b) {
			return bad, len(b)
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			bad++
		}
		b = b[n:]
	}
	return bad, 0
}

func loadPixel(path string) (*model, pixelCodec, error) {
	var meta pixelCodec
	raw, err := os.ReadFile(path + ".json")
	if err != nil {
		return nil, meta, err
	}
	if err = json.Unmarshal(raw, &meta); err != nil {
		return nil, meta, err
	}
	c := codec(meta.Mode, meta.Alphabet)
	switch meta.Loop {
	case "":
	case "W2", "W3", "M2":
		if meta.Mode != "A" {
			return nil, c, fmt.Errorf("loop requires Pixel A")
		}
		c.Loop = meta.Loop
	default:
		return nil, c, fmt.Errorf("unknown pixel loop %q", meta.Loop)
	}
	if len(c.widths) == 0 || len(c.ids) > 4096 || len(c.ids) != utf8.RuneCountInString(meta.Alphabet) {
		return nil, c, fmt.Errorf("invalid pixel metadata")
	}
	if meta.QueryLoRA != "" || meta.FFNWidth != 0 {
		// The staged model can also be exported before reaching width 320.
		staged := meta.QueryLoRA == queryValue && meta.FFNWidth >= 8 &&
			meta.FFNWidth <= 320 && meta.FFNWidth%8 == 0
		wide := meta.FFNWidth == 322 && meta.QueryLoRA == ""
		if c.Loop != "W2" || c.Mode != "A" || len(c.ids) != 4096 ||
			(meta.FFNWidth != 0 && !wide && !staged) ||
			(meta.QueryLoRA != "" && !meta.QueryLoRA.valid()) {
			return nil, c, fmt.Errorf("invalid Pixel W2 adaptation")
		}
		c.FFNWidth, c.QueryLoRA = meta.FFNWidth, meta.QueryLoRA
	}
	m := c.model(0, 96, c.FFNWidth)
	if c.QueryLoRA != "" {
		m.attachQuery(c.QueryLoRA, 0)
	}
	return m, c, m.load(path + ".safetensors")
}

func Pixel(args []string) error {
	if len(args) == 2 && args[0] == "--compare" {
		return comparePixels(args[1], os.Stdout)
	}
	sample := len(args) > 0 && args[0] == "--sample"
	if sample {
		args = args[1:]
	}
	random := func(index int) *rand.Rand {
		if !sample {
			return nil
		}
		return rand.New(rand.NewPCG(42, uint64(index)))
	}
	if len(args) != 2 {
		return fmt.Errorf("pillm pixel [--sample] MODEL_PREFIX PROMPT | pillm pixel [--sample] --bench RUN_DIRECTORY")
	}
	if args[0] != "--bench" {
		if !utf8.ValidString(args[1]) || len(args[1]) == 0 || len(args[1]) > 512 {
			return fmt.Errorf("provide 1..512 UTF-8 bytes")
		}
		m, c, err := loadPixel(strings.TrimSuffix(args[0], ".safetensors"))
		if err != nil {
			return err
		}
		b, _ := decoder(m, c).generate(args[1], 48, random(0))
		bad, partial := invalidBytes(b)
		fmt.Printf("%s%q\nbytes=%d invalid=%d incomplete=%d\n", args[1], strings.ToValidUTF8(string(b), "�"), len(b), bad, partial)
		return nil
	}
	_, _, valid, err := pixelCorpus()
	if err != nil {
		return err
	}
	paths, err := filepath.Glob(filepath.Join(args[1], "*.safetensors"))
	if err != nil || len(paths) == 0 {
		return fmt.Errorf("no pixel checkpoints under %s", args[1])
	}
	fmt.Println("model,bytes,invalid_bytes,incomplete_bytes,bytes_sec")
	for _, path := range paths {
		prefix := strings.TrimSuffix(path, ".safetensors")
		m, c, err := loadPixel(prefix)
		if err != nil {
			return err
		}
		var total, bad, partial int
		var elapsed time.Duration
		for i, s := range valid[:16] {
			b, duration := decoder(m, c).generate(string([]rune(s)[:4]), 24, random(i))
			x, y := invalidBytes(b)
			total += len(b)
			bad += x
			partial += y
			elapsed += duration
		}
		fmt.Printf("%s,%d,%d,%d,%.3f\n", filepath.Base(prefix), total, bad, partial, float64(total)/elapsed.Seconds())
	}
	return nil
}
