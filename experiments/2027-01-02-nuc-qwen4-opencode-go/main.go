package main

import (
	"fmt"
	"os"
)

func run(args []string) error {
	if len(args) == 3 && (args[0] == "verify" || args[0] == "timing") {
		a, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer a.Close()
		b, err := os.Open(args[2])
		if err != nil {
			return err
		}
		defer b.Close()
		if args[0] == "timing" {
			return setupResults(a, b, os.Stdout)
		}
		return auditResults(a, b, os.Stdout)
	}
	if len(args) == 2 {
		switch args[0] {
		case "report":
			f, err := os.Open(args[1])
			if err != nil {
				return err
			}
			defer f.Close()
			return report(f, os.Stdout)
		case "direct":
			return live(directSchedule(), args[1])
		case "startup":
			return live(startupSchedule(), args[1])
		case "audit":
			return live(auditSchedule(), args[1])
		case "pilot", "measure":
			return live(schedule(args[0] == "pilot"), args[1])
		}
	}
	return fmt.Errorf("usage: compare pilot|measure|audit|startup|direct NEW.jsonl  or  compare report BOARD.jsonl  or  compare verify|timing BOARD.jsonl DIAGNOSTIC.jsonl")
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
