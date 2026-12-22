//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The portable file contains no examples. Recompute eligibility from
// archived scores and bind the readout to the original two model files.
func TestRecallWeightExport(t *testing.T) {
	if os.Getenv("AW_EXPORT") != "all" {
		t.Skip("AW_EXPORT=all")
	}
	t.Chdir("../..")
	const runs = awArchive + "runs/"
	b := awSummary(t, runs, pgSeeds, []string{"New", "Calm"})
	decision, err := os.ReadFile(awArchive + "decision.csv")
	if err != nil || string(decision) != b["decision"].String() {
		t.Fatal("archived decisions do not match the scores")
	}
	manifest, err := os.ReadFile(awArchive + "models.sha256")
	mustWiki(err)
	hashes := make(map[string]string)
	for line := range strings.Lines(string(manifest)) {
		h, path, ok := strings.Cut(strings.TrimSpace(line), "  ")
		if !ok || len(h) != 64 || hashes[path] != "" {
			t.Fatal("bad model manifest", line)
		}
		hashes[path] = h
	}
	mustWiki(os.MkdirAll(awRoot, 0700))
	for _, r := range pgCSV(t, awArchive+"decision.csv", 13) {
		if r[5] != "true" {
			continue
		}
		base := r[0]
		root := map[string]string{"New": mpRoot, "Calm": stRoot}[base]
		for _, seed := range pgSeeds {
			name := pgName(base, seed)
			fit := awReadFit(t, runs, name, hashes[root+name+".safetensors"])
			meta := hashes[root+name+".json"]
			if len(meta) != 64 {
				t.Fatal("missing model metadata", name)
			}
			cfg := recallConfig{Format: recallFormat, Weight: fit.Weight, Metadata: meta}
			for i := range fit.Switch {
				cfg.Coefficients = append(cfg.Coefficients, &fit.Switch[i])
			}
			file := awRoot + name + "-weights.json"
			mustWiki(saveJSON(file, cfg))
			fmt.Println(file)
		}
	}
}

// Compare the public command to the archived hashes in both directions
// of the change in short cycles, plus both sources' first prompts.
func TestRecallWeightCommand(t *testing.T) {
	if os.Getenv("AW_CHECK_CLI") != "all" {
		t.Skip("AW_CHECK_CLI=all after make cli and AW_EXPORT=all")
	}
	t.Chdir("../..")
	pairs := pgCSV(t, awArchive+"paired.csv", 9)
	for _, r := range pgCSV(t, awArchive+"decision.csv", 13) {
		if r[5] != "true" {
			continue
		}
		base := r[0]
		root := map[string]string{"New": mpRoot, "Calm": stRoot}[base]
		for i, seed := range pgSeeds {
			name := pgName(base, seed)
			file := awRoot + name + "-weights.json"
			var x awResult
			pgJSON(awArchive+"runs/"+name+"-eval.json", &x)
			cases := pgCSV(t, awRoot+name+"-local.csv", 7)
			ids := []int{0, awN}
			for _, p := range pairs {
				if p[0] == name && p[2] == "Key" {
					ids = append(ids, qInt(p[7]), qInt(p[8]))
				}
			}
			if len(ids) != 4 || len(cases) != len(x.Rows) {
				t.Fatal(name, "missing comparisons")
			}
			checked := map[int]bool{}
			for _, j := range ids {
				if j < 0 || checked[j] {
					continue
				}
				got, err := exec.Command("./build/pillm", "pixel", "--chars", fmt.Sprint(ncGen), "--recall-weights", file, root+name, cases[j][2]).Output()
				if err != nil || string(got) != cases[j][6]+"\n" || ulDigest(cases[j][6]) != x.Rows[j].Generated[3].Hash {
					t.Fatal(name, j, "CLI output mismatch", err)
				}
				checked[j] = true
			}
			wrong := root + pgName(base, pgSeeds[(i+1)%len(pgSeeds)])
			out, err := exec.Command("./build/pillm", "pixel", "--chars", "1", "--recall-weights", file, wrong, "空").CombinedOutput()
			if err == nil || !strings.Contains(string(out), "does not match "+wrong+".safetensors") {
				t.Fatalf("%s wrong checkpoint: %s %v", name, out, err)
			}
			fmt.Println(name, "matching continuations", len(checked), "wrong checkpoint rejected")
		}
	}
}
