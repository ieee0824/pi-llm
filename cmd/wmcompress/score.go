package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

var prompts = []string{
	"ある日、黒猫は",
	"昔々、あるところに、宇宙飛行士がいました。",
	"ある日、小さなロボットは新しいコンピューターを組み立てました。",
	"北海道に住むプログラマーは",
}

type rowScore struct {
	hits int
	loss float64
	top  []byte
}

func parse(data []byte, n int) []rowScore {
	rows := strings.Split(strings.TrimSpace(string(data)), "\n")
	require(len(rows) == n, "got %d rows, want %d", len(rows), n)
	results := make([]rowScore, n)
	for i, s := range rows {
		f := strings.Fields(s)
		require(len(f) == 3 && len(f[0]) == 252, "malformed score row %d", i)
		top, err := hex.DecodeString(f[0])
		check(err)
		hits, err := strconv.Atoi(f[1])
		check(err)
		loss, err := strconv.ParseFloat(f[2], 64)
		check(err)
		require(hits >= 0 && hits <= 63 && loss >= 0 && !math.IsInf(loss, 0), "invalid score row %d", i)
		results[i] = rowScore{hits, loss, top}
	}
	return results
}
func sum(rows []rowScore) (hits int, mean float64) {
	for _, r := range rows {
		hits += r.hits
		mean += r.loss
	}
	return hits, mean / float64(len(rows)*63)
}
func promptRows() []byte {
	var input []byte
	for _, s := range prompts {
		b, err := prepare.HundredPrompt(s)
		check(err)
		input = append(input, b...)
	}
	return input
}

func score(which string) {
	test := read(record + "final.u16")
	require(len(test) == 124*128 && sha(test) == "82eecea01aafcdace235151a6145f8203612bb43f0cc1e6fd3776377b6fe197a", "final split mismatch")
	input := promptRows()
	for _, v := range variants(which) {
		m := metadata(v)
		require(sha(read(v.raw())) == m.DecodedSHA256, "wrong INT8 image for %s", v.Name)
		program := "score" + v.suffix()
		if v.Name == "I8" {
			dev := native(program, "score", source, read("ja/hundred/validation.u16"))
			hits, nll := sum(parse(dev, 128))
			require(hits == 1823 && math.Abs(nll-5.06027719) < 5e-9, "historical baseline mismatch: %d %.9f", hits, nll)
			write("orig.dev", dev)
		}
		raw := native(program, "score", v.raw(), test)
		hits, nll := sum(parse(raw, len(test)/128))
		sample := native(program, "sample", v.raw(), input)
		require(bytes.Count(sample, []byte{'\n'}) == len(prompts), "wrong number of completions")
		if v.Name == "Z4" && which == "all" {
			require(bytes.Equal(raw, read(work+"Q4.score")) && bytes.Equal(sample, read(work+"Q4.sample")), "Q4/Z4 disagreement")
		}
		write(v.Name+".score", raw)
		write(v.Name+".sample", sample)
		fmt.Printf("%-8s %d/%d %.8f\n", v.Name, hits, len(test)/128*63, nll)
	}
}

// Run every position directly from compressed files on the main candidates.
// Equal summary metrics alone would miss changes in individual predictions.
func direct(row bool) {
	test := read(record + "final.u16")
	suffix := "-fm"
	if row {
		suffix = "-row"
	}
	for _, id := range []string{"Q4", "F4", "FW50", "W50"} {
		v := variants(id)[0]
		program := "packed" + v.suffix()
		model := work + id + suffix + ".wm4"
		data := native(program, "score", model, test)
		require(bytes.Equal(data, read(work+id+".score")), "direct scores differ: %s", id)
		sample := native(program, "sample", model, promptRows())
		require(bytes.Equal(sample, read(work+id+".sample")), "direct samples differ: %s", id)
		write(id+suffix+".score", data)
		write(id+suffix+".sample", sample)
		fmt.Printf("%s: %d top-1, %d row losses and %d continuations identical, score SHA256 %s\n", id, len(test)/128*63, len(test)/128, len(prompts), sha(data))
	}
}
