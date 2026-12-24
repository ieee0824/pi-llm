package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectBadTimingAndMissingResults(t *testing.T) {
	b, err := os.ReadFile("profile.log")
	if err != nil {
		t.Fatal(err)
	}
	_ = read("profile.log")
	for _, key := range []string{"STATS ", "flags=", "boost_error=", "TOKEN 3 ", "RESULT ", "first_us=", "eos="} {
		t.Run(strings.TrimSpace(key), func(t *testing.T) {
			data := strings.Replace(string(b), key, "missing", 1)
			if data == string(b) {
				t.Fatalf("fixture missing %s", key)
			}
			file := filepath.Join(t.TempDir(), "corrupt.log")
			if err := os.WriteFile(file, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if recover() == nil {
					t.Fatal("accepted incomplete log")
				}
			}()
			_ = read(file)
		})
	}
}

func TestBaseline(t *testing.T) {
	logs := read("base.log")
	var n, us int64
	for _, l := range logs {
		n += int64(len(l.out)) - 1
		us += l.stats["decode_us"]
	}
	if len(logs) != 9 || n != 423 || us != 165093394 {
		t.Fatalf("unexpected baseline: %d runs, %d predictions, %d us", len(logs), n, us)
	}
}
