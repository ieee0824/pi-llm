//go:build darwin && cgo && metal

package train

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type pixelAssessment struct {
	Model, Stage               string
	BPB                        float64
	Bytes, Correct, Characters int
	Greedy, Sample             []pixelContinuation `json:",omitempty"`
}

// Evaluate every scored character, not only the most likely first byte.
// pixelBatch lays out conditional heads channel-major, with padding masked.
func (gpu *metalDevice) assess(m *model, c pixelCodec, windows []string) (pixelAssessment, error) {
	var a pixelAssessment
	for off := 0; off < len(windows); off += 4 {
		group := windows[off:min(off+4, len(windows))]
		batch := make([][]symbol, len(group))
		for i, s := range group {
			if _, n := utf8.DecodeRuneInString(s); n != 3 || len(s) <= 3 || !utf8.ValidString(s) {
				return a, fmt.Errorf("expected three-byte context")
			}
			batch[i] = c.encode(s)
		}
		_, err := gpu.pixelBatch(m, c, batch, false)
		if err != nil {
			return a, err
		}

		for i, s := range group {
			var hits []bool
			// An out-of-vocabulary context in A consumes three fallback
			// tokens. Exclude every prediction inside the context.
			start := len(c.encode(s[:3])) - 1
			for j := start; j < len(batch[i])-1; j++ {
				for k := range c.widths {
					idx := k*gpu.rows + i*gpu.length + j
					if gpu.mem[gpu.labels+idx] >= 0 {
						a.BPB += float64(gpu.mem[gpu.losses+idx])
						hits = append(hits, gpu.mem[gpu.hits+idx] > 0)
					}
				}
			}
			correct, err := characterHits(c, s[3:], hits)
			if err != nil {
				return a, err
			}
			a.Correct += correct
			a.Bytes += len(s) - 3
			a.Characters += utf8.RuneCountInString(s[3:])
		}
	}
	if a.Bytes == 0 {
		return a, fmt.Errorf("no targets to assess")
	}
	a.BPB /= float64(a.Bytes) * math.Ln2
	return a, nil
}

func comparePixels(dir string, out io.Writer) error {
	var windows []string
	alpha, _, _, err := pixelSplit(&windows)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dev, err := newMetal(config{}, shape{})
	if err != nil {
		return err
	}
	defer dev.close()
	enc := json.NewEncoder(out)
	count := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".safetensors") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".safetensors")
		for _, stage := range []string{"best", "final"} {
			path := filepath.Join(dir, name)
			if stage == "best" {
				path = filepath.Join(dir, "best", name)
			}
			m, c, err := loadPixel(path)
			if err != nil {
				return err
			}
			if c.Mode == "A" && c.Alphabet != alpha {
				return fmt.Errorf("training alphabet mismatch for %s", name)
			}
			a, err := dev.(*metalDevice).assess(m, c, windows)
			if err != nil {
				return err
			}
			a.Model, a.Stage = name, stage
			if stage == "best" {
				for i, s := range windows[:32] {
					prompt := string([]rune(s)[:4])
					a.Greedy = append(a.Greedy, continuePixel(m, c, prompt, i, false))
					a.Sample = append(a.Sample, continuePixel(m, c, prompt, i, true))
				}
				if strings.HasSuffix(name, "-42") {
					for _, prompt := range []string{"吾輩は猫である。", "雨の降る夜", "彼女は静かに"} {
						a.Greedy = append(a.Greedy, continuePixel(m, c, prompt, 0, false))
						a.Sample = append(a.Sample, continuePixel(m, c, prompt, 0, true))
					}
				}
			}
			if err := enc.Encode(a); err != nil {
				return err
			}
			count++
		}
	}
	if count == 0 {
		return fmt.Errorf("no checkpoints found in %s", dir)
	}
	return nil
}
