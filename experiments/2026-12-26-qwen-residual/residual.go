//go:build qwf

package main

import (
	"fmt"
	"os"
	"time"
)

const residualDir = "build/qwen-residual"

var commands = map[string]func([]string){
	"survey": func(_ []string) { survey(original()) },
}

func main() {
	*dest = residualDir
	start := time.Now()
	defer func() {
		if v := recover(); v != nil {
			fmt.Fprintln(os.Stderr, "qres:", v)
			os.Exit(1)
		}
	}()
	if len(os.Args) < 2 {
		panic("run.sh build | reproduce | winners | html | verify FILE | restore FILE OUTPUT")
	}
	if op := commands[os.Args[1]]; op != nil {
		op(os.Args[2:])
	} else {
		panic("unknown subcommand")
	}
	fmt.Printf("%s in %v\n", os.Args[1], time.Since(start).Round(time.Millisecond))
}
