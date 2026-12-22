package main

import (
	"fmt"
	"os"
)

func run(args []string) error {
	if len(args) > 0 && args[0] == "report" {
		return report(os.Stdout, args[1:])
	}
	if len(args) == 1 && args[0] == "sim" {
		return runSim()
	}
	if len(args) == 2 && (args[0] == "late" || args[0] == "cold" || args[0] == "clocks" || args[0] == "late64") {
		return runPi(args[0], args[1])
	}
	return fmt.Errorf("expected sim, late OUT, cold OUT, clocks OUT, late64 OUT or report [files...]")
}
func main() {
	if err := os.MkdirAll(dir, 0755); err != nil {
		panic(err)
	}
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
