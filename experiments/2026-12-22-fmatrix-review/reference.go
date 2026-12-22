// Rebuild the strict Go reference from the pinned FMatrix templates in build/.
// Only the development split is evaluated. This command never opens a device.
package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const root = "build/fmatrix-review/"
const checkout = root + "source/"
const refdir = checkout + "build/_pixel/"

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func read(path string) []byte    { b, e := os.ReadFile(path); must(e); return b }
func write(path, content string) { must(os.WriteFile(path, []byte(content), 0600)) }
func subst(s, a, b string) string {
	if strings.Count(s, a) != 1 {
		panic("source drift: " + a)
	}
	return strings.Replace(s, a, b, 1)
}
func segment(s, a, b string) string {
	i, j := strings.Index(s, a), strings.Index(s, b)
	if i < 0 || i >= j {
		panic(a + "..." + b)
	}
	return s[i:j]
}
func digest(path string) string { return fmt.Sprintf("%x", sha256.Sum256(read(path))) }

const checkpoint = "build/more-prose/New-42"

func prepare() {
	tmpl := checkout + "tools/pixel/"
	pins := string(read(tmpl + "reference.py"))
	for _, s := range []string{".json", ".safetensors"} {
		if !strings.Contains(pins, digest(checkpoint+s)) {
			panic("different model or metadata")
		}
	}
	source := func(name string) string {
		p := "internal/" + name + ".go"
		if !strings.Contains(pins, fmt.Sprintf("%q: %q", name, digest(p))) {
			panic("source mismatch: " + p)
		}
		return strings.Replace(string(read(p)), "package train", "package main", 1)
	}
	must(os.MkdirAll(refdir+"prepare", 0700))
	write(refdir+"prepare/model.go", "package prepare\nimport (\"encoding/binary\"; \"encoding/json\"; \"fmt\"; \"math\"; \"os\"; \"slices\"; \"strings\")\n"+segment(source("prepare/model"), "type layout struct", "func appendFP("))
	m, _, ok := strings.Cut(source("train/model"), "func (m *model) forward(")
	if !ok {
		panic("model.go")
	}
	write(refdir+"model.go", subst(m, "github.com/ieee0824/pi-llm/internal/prepare", "fmatrix/build/_pixel/prepare"))
	g := source("train/pixel_generate")
	g, _, ok = strings.Cut(g, "func (d *pixelDecoder) generate(")
	if !ok {
		panic("decoder")
	}
	g += segment(source("train/pixel_generate"), "func loadPixel(", "func Pixel(")
	for _, imp := range []string{"math/rand/v2", "path/filepath", "slices", "strings", "time"} {
		g = subst(g, fmt.Sprintf("%q", imp), "")
	}
	write(refdir+"pixel_generate.go", g)
	write(refdir+"pixel_lora.go", source("train/pixel_lora"))
	write(refdir+"pixel.go", subst(source("train/pixel"), "return m.emb.part(z[0]*m.d, m.d)", "if lookup != nil { return lookup(z[0]) }; return m.emb.part(z[0]*m.d, m.d)"))
	ops := source("train/ops")
	for _, ab := range [][2]string{
		{"v += x * b[i]", "v += float32(x * b[i])"},
		{"y[i] += v * k", "y[i] += float32(v * k)"},
		{"a.x[i]*c - a.x[i+1]*s", "float32(a.x[i]*c) - float32(a.x[i+1]*s)"},
		{"a.x[i]*s + a.x[i+1]*c", "float32(a.x[i]*s) + float32(a.x[i+1]*c)"},
	} {
		ops = subst(ops, ab[0], ab[1])
	}
	h := "func (t *tape) linear(w, a vec) vec {"
	write(refdir+"ops.go", subst(ops, h, h+"\n if project!=nil { if b:=project(w,a); b.x!=nil {return b} }"))
	for _, n := range []string{"capture", "quality", "greedy", "oracle"} {
		p := n + ".go"
		write(filepath.Join(refdir, p), string(read(tmpl+p+".txt")))
	}
}
