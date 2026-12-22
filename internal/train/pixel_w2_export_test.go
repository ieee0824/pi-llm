package train

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

// No local checkpoint, GPU, Pi or QEMU required. Probe each tensor boundary
// using the original training model, independently of the Pi field list.
func TestPixelW2Export(t *testing.T) {
	letters := make([]rune, 4096)
	for i := range letters {
		letters[i] = rune(0x4e00 + i)
	}
	c := codec("A", string(letters))
	c.Loop, c.QueryLoRA = "W2", queryValue
	m := c.model(42, 96, 320)
	base := m.count()
	m.attachQuery(queryValue, 42)
	var tail []float32
	for _, group := range [][]queryFactors{m.queryDelta[:], m.valueDelta[:]} {
		for _, right := range []bool{false, true} {
			for _, pair := range group {
				v := pair.a.x
				if right {
					v = pair.b.x
				}
				for i := range v {
					v[i] = float32(len(tail) + 1)
					tail = append(tail, v[i])
				}
			}
		}
	}
	prefix := filepath.Join(t.TempDir(), "model")
	if err := m.export(prefix + ".safetensors"); err != nil {
		t.Fatal(err)
	}
	if err := saveJSON(prefix+".json", c); err != nil {
		t.Fatal(err)
	}
	digest := func(ext string) string {
		data, err := os.ReadFile(prefix + ext)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(data))
	}
	cfg := prepare.RecallConfig{Format: prepare.RecallFormat, Weight: digest(".safetensors"), Metadata: digest(".json")}
	for i := range 7 {
		x := float64(i) - 2.25
		cfg.Coefficients = append(cfg.Coefficients, &x)
		tail = append(tail, float32(x))
	}
	load := func() ([]byte, []byte, error) {
		path := prefix + "-weights.json"
		if err := saveJSON(path, cfg); err != nil {
			t.Fatal(err)
		}
		return prepare.PixelW2Bytes(prefix, path)
	}
	data, alphabet, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if base != 996612 || len(data) != 4*999499 || string(alphabet) != c.Alphabet {
		t.Fatal("wrong model dimensions or dictionary")
	}
	for i, x := range tail {
		if bits := binary.LittleEndian.Uint32(data[4*(base+i):]); bits != math.Float32bits(x) {
			t.Fatalf("adapter/recall index %d: %g, want %g", i, math.Float32frombits(bits), x)
		}
	}
	if _, _, err := prepare.PixelABytes(prefix); err == nil {
		t.Fatal("one-pass exporter accepted W2")
	}
	*cfg.Coefficients[0] = math.MaxFloat64
	if _, _, err := load(); err == nil {
		t.Fatal("coefficient overflows FP32")
	}
	*cfg.Coefficients[0] = 0
	cfg.Weight = cfg.Metadata
	if _, _, err := load(); err == nil {
		t.Fatal("accepted another checkpoint's coefficients")
	}
}
