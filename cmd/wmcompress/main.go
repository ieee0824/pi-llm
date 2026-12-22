// wmcompress runs the fixed post-training compression experiment on WhiteMatter 100M.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

const (
	work   = "build/hundred-compression/"
	record = "experiments/2026-12-22-hundred-compression/"
	source = "ja/hundred/weights.bin"
)

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func require(ok bool, format string, args ...any) {
	if !ok {
		check(fmt.Errorf(format, args...))
	}
}
func read(path string) []byte     { b, err := os.ReadFile(path); check(err); return b }
func write(path string, b []byte) { check(os.WriteFile(work+path, b, 0644)) }
func sha(b []byte) string         { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func saveJSON(path string, m any) {
	b, err := json.MarshalIndent(m, "", "  ")
	check(err)
	write(path, append(b, '\n'))
}
func books() []prepare.CompressionBook {
	var b []prepare.CompressionBook
	check(json.Unmarshal(read(record+"books.json"), &b))
	return b
}

func cases() {
	c, err := prepare.BuildCompressionCases(books(), "build/long-ja/library")
	check(err)
	write("final.u16", c.Test)
	write("calibrate.u16", c.Calibration)
	saveJSON("rows.json", struct {
		Starts                        []int
		Unknown                       int
		TestSHA256, CalibrationSHA256 string
	}{c.Starts, c.Unknown, sha(c.Test), sha(c.Calibration)})
	fmt.Printf("%d windows, %d unknown targets, %d calibration sequences\n", len(c.Test)/128, c.Unknown, len(c.Calibration)/128)
}

func native(program, task, model string, rows []byte) []byte {
	cmd := exec.Command(work+program, task, model)
	cmd.Stdin = bytes.NewReader(rows)
	cmd.Stderr = os.Stderr
	b, err := cmd.Output()
	check(err)
	return b
}

func main() {
	check(os.MkdirAll(work, 0755))
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "bank" {
		bank()
		return
	}
	if len(args) == 1 && args[0] == "cases" {
		cases()
		return
	}
	if len(args) == 2 && args[0] == "pack" {
		pack(args[1])
		return
	}
	if len(args) == 2 && args[0] == "score" {
		score(args[1])
		return
	}
	if len(args) == 1 && (args[0] == "repack" || args[0] == "rows") {
		repack(args[0] == "rows")
		return
	}
	if len(args) == 1 && (args[0] == "direct" || args[0] == "direct-rows") {
		direct(args[0] == "direct-rows")
		return
	}
	if len(args) == 1 && (args[0] == "verify" || args[0] == "verify-rows") {
		verify(args[0] == "verify-rows")
		return
	}
	if len(args) == 3 && args[0] == "sample" {
		fmt.Println(complete(args[1], args[2]))
		return
	}
	if len(args) == 2 && args[0] == "check-boot" {
		qemuCheck(args[1])
		return
	}
	if len(args) == 1 && args[0] == "report" {
		report()
		return
	}
	if len(args) == 1 && (args[0] == "bench" || args[0] == "bench-rows") {
		benchmark(args[0] == "bench-rows")
		return
	}
	check(fmt.Errorf("usage: wmcompress cases | pack|score NAME|all | repack | rows | bank | direct[-rows] | verify[-rows] | sample NAME PROMPT | check-boot NAME | report | bench[-rows]"))
}
