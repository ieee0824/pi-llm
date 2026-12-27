//go:build ignore

// Convert the study's ordered, NUL-delimited (id, prompt, reference) records
// into a queue request. No flags, paths or prompts are evaluated as commands.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

func main() {
	if len(os.Args) != 10 {
		panic("variant stage order pass image sha256 features length count")
	}
	args := os.Args[1:]
	number := func(v string) int {
		n, e := strconv.Atoi(v)
		if e != nil {
			panic(e)
		}
		return n
	}
	b := piqueue.Block{Name: args[0], Stage: args[1], Order: args[2], Pass: number(args[3]),
		Kernel: args[4], KernelSHA256: args[5], Model: "build/qwen/boot/model.sfm",
		ModelSHA256: "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf",
		Activation:  "if-changed", CleanOnly: strings.Contains(args[6], ",qwen-clean-only,"),
		Metering: os.Getenv("QWEN_METERING") == "1",
		Warmup:   &piqueue.Question{Prompt: "1", Length: 2}, Questions: []piqueue.Question{}}
	if b.Stage == "final" {
		b.Activation = "reload"
		b.RequireResidentModel = true
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	fields := strings.Split(string(raw), "\x00")
	if len(fields) != 3*number(args[8])*len(b.Order)+1 || fields[len(fields)-1] != "" {
		panic("incomplete study block")
	}
	for len(fields) > 1 {
		p := piqueue.Question{ID: fields[0], Prompt: fields[1], Reference: fields[2], Length: number(args[7])}
		if strings.HasSuffix(p.ID, "-D") {
			p.RepeatPenalty = "1.20"
			p.RepeatNgram = 4
		}
		b.Questions = append(b.Questions, p)
		fields = fields[3:]
	}
	req := piqueue.Request{Version: 1, Kind: "dev-measure", Name: fmt.Sprintf("%s-%s-%s-%d", b.Name, b.Stage, b.Order, b.Pass),
		StartWithin: "2h", RunTimeout: "45m", Blocks: []piqueue.Block{b}}
	if err = json.NewEncoder(os.Stdout).Encode(req); err != nil {
		panic(err)
	}
}
