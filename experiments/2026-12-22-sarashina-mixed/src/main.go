//go:build sarafm

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const root = "build/sarashina/0.5b"
const outDir = "build/sarashina/mixed"
const oldData = "experiments/2026-12-22-sarashina-quality"
const budget = 300000000

var extra = []int{64, 320, 384, 768}
var choices = []int{32, 64, 128, 256, 320, 384, 512, 768, -1}
var actions = map[string]func([]string){}

func path(parts ...string) string { return filepath.Join(append([]string{outDir}, parts...)...) }
func main() {
	defer func() {
		var u syscall.Rusage
		check(syscall.Getrusage(syscall.RUSAGE_SELF, &u))
		fmt.Printf("max_rss_bytes=%d\n", u.Maxrss)
	}()
	widths = append(widths, extra...)
	if len(os.Args) < 2 {
		panic("mix <command>")
	}
	if os.Args[1] == "extra" {
		sweepGroups(root, extra, len(widths)-len(extra), "extra.csv")
		return
	}
	widths = append(widths, 448)
	if os.Args[1] == "near" {
		sweepGroups(root, []int{448}, len(widths)-1, "near.csv")
		return
	}
	run, ok := actions[os.Args[1]]
	require(ok, "unknown action: %s", os.Args[1])
	run(os.Args[2:])
}
