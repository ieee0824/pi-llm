package dot

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// Inclusive ranges for this exact image. Flatten branch paths in execution
// order, keeping the terminal loop branch in llvm-mca's model.
type span struct{ start, end int }

var head = span{0x14006dae4, 0x14006db8c}
var accumulate = span{0x14006da71, 0x14006dade}
var loops = []struct {
	name   string
	blocks int
	parts  []span
}{
	{"twin", 4, []span{{0x1400692e0, 0x14006956b}}},
	{"digits-8", 1, []span{head, {0x14006db92, 0x14006dc8b}, accumulate}},
	{"digits-4", 1, []span{head, {0x14006dc90, 0x14006ddbe}, accumulate}},
	{"fallback", 1, []span{{0x14006dae4, 0x14006db10}, {0x14006da30, 0x14006dade}}},
	{"seed", 4, []span{{0x140010c50, 0x140010e76}}},
	{"scales-seed", 4, []span{{0x140012b20, 0x140012d4a}}},
	{"scales-inline", 4, []span{{0x140012550, 0x1400127c6}}},
}
var jump = regexp.MustCompile(`^(j[a-z]+)\s+.*`)

func inspect(ctx context.Context, image, llvm string, out io.Writer) error {
	digest, err := q4.FileDigest(image)
	if err != nil {
		return err
	}
	if digest != q4.DotEFI {
		return errors.New("static ranges require the measured EFI")
	}
	dis := exec.CommandContext(ctx, filepath.Join(llvm, "llvm-objdump"), "-d", "--no-show-raw-insn", "--x86-asm-syntax=intel", "--start-address=0x140010c50", "--stop-address=0x14006ddbf", image)
	asm, err := dis.Output()
	if err != nil {
		return err
	}
	code := make(map[int]string)
	sc := bufio.NewScanner(strings.NewReader(string(asm)))
	for sc.Scan() {
		address, detail, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		pc, err := strconv.ParseInt(address, 16, 64)
		if err != nil {
			continue
		}
		op, _, _ := strings.Cut(detail, "#")
		code[int(pc)] = jump.ReplaceAllString(strings.TrimSpace(op), "$1 .loop")
	}
	if err = sc.Err(); err != nil {
		return err
	}
	fmt.Fprintln(out, "path,blocks,instructions,uops,dpbusd512,dpwssd512,block_rthroughput_per_8x32")
	for _, loop := range loops {
		var ops []string
		var bytes, words int
		for _, s := range loop.parts {
			if code[s.start] == "" || code[s.end] == "" {
				return fmt.Errorf("%s: missing code", loop.name)
			}
			for pc := s.start; pc <= s.end; pc++ {
				op, ok := code[pc]
				if !ok {
					continue
				}
				ops = append(ops, op)
				parts := strings.Fields(op)
				if len(parts) > 1 && strings.HasPrefix(parts[1], "zmm") {
					switch parts[0] {
					case "vpdpbusd":
						bytes++
					case "vpdpwssd":
						words++
					}
				}
			}
		}
		cmd := exec.CommandContext(ctx, filepath.Join(llvm, "llvm-mca"), "-mtriple=x86_64", "-mcpu=tigerlake", "-iterations=100", "-resource-pressure=false", "-instruction-info=false")
		cmd.Stdin = strings.NewReader(".intel_syntax noprefix\n.loop:\n" + strings.Join(ops, "\n") + "\n")
		raw, e := cmd.Output()
		if e != nil {
			return fmt.Errorf("llvm-mca %s: %w", loop.name, e)
		}
		fields := map[string]string{}
		for _, line := range strings.Split(string(raw), "\n") {
			k, v, ok := strings.Cut(line, ":")
			if ok {
				fields[k] = strings.TrimSpace(v)
			}
		}
		u, e1 := strconv.Atoi(fields["Total uOps"])
		n, e2 := strconv.Atoi(fields["Instructions"])
		rate, e3 := strconv.ParseFloat(fields["Block RThroughput"], 64)
		if e1 != nil || e2 != nil || e3 != nil || u <= 0 || rate <= 0 || n != len(ops)*100 || bytes*64+words*32 != loop.blocks*256 {
			return fmt.Errorf("%s: instruction coverage", loop.name)
		}
		value := strconv.FormatFloat(round(rate/float64(loop.blocks), 3), 'f', -1, 64)
		if !strings.Contains(value, ".") {
			value += ".0"
		}
		if _, err = fmt.Fprintf(out, "%s,%d,%d,%d,%d,%d,%s\n", loop.name, loop.blocks, len(ops), u/100, bytes, words, value); err != nil {
			return err
		}
	}
	return nil
}
