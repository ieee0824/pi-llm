//go:build pixelsampler && cgo

package train

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

func decodeMetrics(s string) (int, bool) {
	r := []rune(s)
	seen := map[[3]rune]bool{}
	repeats := 0
	loop := false
	for i := range r {
		if i >= 2 {
			key := [3]rune(r[i-2 : i+1])
			if seen[key] {
				repeats++
			}
			seen[key] = true
		}
		for k := 1; k <= 4 && i+4*k <= len(r); k++ {
			if !loop && string(r[i:i+4*k]) == strings.Repeat(string(r[i:i+k]), 4) {
				loop = true
			}
		}
	}
	return repeats, loop
}

var samplingCases = []pixelSampling{
	{"greedy", 0, 0, 1}, {"penalty", 0, 0, 1.15}, {"raw", 1, 0, 1},
	{"temp", 0.8, 0, 1}, {"top20", 0.8, 20, 1}, {"combined", 0.8, 20, 1.15},
}

func TestPixelSampling(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE to a Pixel A prefix relative to repo root")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	var prior, extra, test []string
	alpha, _, _, e := pixelWindowsFollowup(&prior, 6, 1024, &extra, &test, 512+128)
	if e != nil {
		t.Fatal(e)
	}
	if c.Mode != "A" || alpha != c.Alphabet {
		t.Fatal("vocabulary mismatch")
	}
	test = test[512:]
	examples := []string{"吾輩は猫である。", "雨の降る夜", "ある日の朝、", "私はその時、"}
	f, e := os.Create("build/pixel-samples.tsv")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var csv strings.Builder
	fmt.Fprintln(&csv, "method,seed,n,first,match12,duplicates,triples,loops")
	fmt.Fprintln(f, "method\tseed\tid\tprompt\toutput")
	for _, p := range samplingCases {
		for seed := uint32(42); seed <= 44; seed++ {
			var wg sync.WaitGroup
			outputs := make([]string, len(test))
			for worker := range 5 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for i := worker; i < len(test); i += 5 {
						prompt := string([]rune(test[i])[:4])
						outputs[i] = p.generate(m, c, prompt, seed+uint32(i)*65537, 96)
					}
				}()
			}
			wg.Wait()
			var first, hits, reps, loops int
			for i, v := range outputs {
				r := []rune(test[i])
				for j, x := range []rune(v)[:12] {
					if r[4+j] == x {
						hits++
						if j == 0 {
							first++
						}
					}
				}
				n, loop := decodeMetrics(v)
				reps += n
				if loop {
					loops++
				}
				fmt.Fprintf(f, "%s\t%d\t%d\t%s\t%s\n", p.name, seed, i, string(r[:4]), v)
			}
			for i, prompt := range examples {
				v := p.generate(m, c, prompt, seed, 113-len(c.encode(prompt)))
				fmt.Fprintf(f, "%s\t%d\t%d\t%s\t%s\n", p.name, seed, -1-i, prompt, v)
			}
			line := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%d", p.name, seed, len(test), first, hits, reps, len(test)*94, loops)
			fmt.Println(line)
			fmt.Fprintln(&csv, line)
			if p.temperature == 0 {
				break
			}
		}
	}
	if e := f.Sync(); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile("build/pixel-sampling.csv", []byte(csv.String()), 0644); e != nil {
		t.Fatal(e)
	}
}

func TestDecodeMetrics(t *testing.T) {
	for _, tt := range []struct {
		text    string
		repeats int
		loop    bool
	}{
		{"たたた", 0, false}, {"たたたた", 1, true}, {"見た見た見た見た", 4, true}, {"あいうえあいうえあいうえあいうえ", 10, true}, {"あいうあいう", 1, false},
	} {
		if n, l := decodeMetrics(tt.text); n != tt.repeats || l != tt.loop {
			t.Errorf("%q: %d %v", tt.text, n, l)
		}
	}
}

// The ARM smoke test and the Go decoder use the same two fixed prompts.
func TestPixelSamplingARM(t *testing.T) {
	path := os.Getenv("PIXEL_COMPARE")
	if path == "" {
		t.Skip("set PIXEL_COMPARE and build the six ARM logs first")
	}
	t.Chdir("../..")
	m, c, e := loadPixel(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range samplingCases {
		raw, e := os.ReadFile("build/decoding/" + p.name + ".log")
		if e != nil {
			t.Fatal(e)
		}
		for _, q := range []string{"吾輩は猫である。", "雨の降る夜"} {
			n := 113 - len(c.encode(q))
			_, tail, ok := strings.Cut(strings.ReplaceAll(string(raw), "\r", ""), "\npi-llm / pixel-a\n"+q)
			body, _, done := strings.Cut(tail, "\n[stats tokens="+fmt.Sprint(n)+" ")
			got := []rune(body)
			if !ok || !done || len(got) != n {
				t.Errorf("%s %s invalid ARM transcript", p.name, q)
				continue
			}
			// FP32 differences can move a random draw across a CDF boundary.
			// Report the first mismatch even when both runs finish correctly.
			for i, want := range []rune(p.generate(m, c, q, 42, n)) {
				if got[i] == want {
					continue
				}
				t.Logf("%s %s ARM divergence at %d: %c vs %c", p.name, q, i+1, got[i], want)
				if p.temperature == 0 || os.Getenv("PIXEL_STRICT") != "" {
					t.Fail()
				}
				break
			}
		}
	}
}
