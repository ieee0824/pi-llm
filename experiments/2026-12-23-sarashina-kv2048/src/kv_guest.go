//go:build sarafm

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"
)

type kvPoint struct {
	Target, Best int
	NLL          float64
}

func kvRank() []int {
	var rank []int
	check(json.Unmarshal(kvRead(kvRoot+"/rank.json"), &rank))
	return rank
}

func kvPlanByName(name string) kvPlan {
	var rank []int
	if strings.HasPrefix(name, "sel") {
		rank = kvRank()
	}
	for _, p := range kvPlans(rank) {
		if p.Name == name {
			return p
		}
	}
	panic("unknown plan")
}
func kvRequest(p kvPlan, ids []int) []byte {
	n := len(ids) - 1
	require(n > 0 && n <= kvPositions, "length")
	raw := kvIDs(ids)
	h := sha256.Sum256(raw)
	input := le.AppendUint32([]byte("KV01"), uint32(n))
	input = le.AppendUint32(input, uint32(p.bytes()))
	input = append(input, h[:4]...)
	input = append(input, p.K[:]...)
	input = append(input, p.V[:]...)
	return append(input, raw...)
}
func kvGuestPoint(line string, pos int, truth int) kvPoint {
	var got, y, q int
	var peak, actual uint32
	var den uint64
	fields, e := fmt.Sscanf(line, "P %d %d %d %x %x %x", &got, &y, &q, &peak, &actual, &den)
	check(e)
	require(fields == 6 && pos == got && y == truth && q >= 0 && q < 102400, "invalid prediction: %s", line)
	require(line == fmt.Sprintf("P %d %d %d %08x %08x %016x", got, y, q, peak, actual, den), "malformed prediction: %s", line)
	require(math.Float32frombits(peak) >= math.Float32frombits(actual) && (q != y || peak == actual), "inconsistent peak and target")
	z := math.Float64frombits(den)
	loss := (float64(math.Float32frombits(peak)) - float64(math.Float32frombits(actual))) + math.Log(z)
	require(z >= 1 && z <= 102400 && loss >= 0 && loss < 1e6, "invalid score")
	return kvPoint{truth, q, loss}
}
func kvQEMU(name string, ids []int, plan kvPlan) {
	const dir = kvRoot + "/qemu"
	check(os.MkdirAll(dir, 0755))
	prefix := dir + "/" + name + "-" + plan.Name
	input := kvRequest(plan, ids)
	log, e := os.OpenFile(prefix+".log.part", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	check(e)
	complete := false
	defer func() {
		log.Close()
		if !complete {
			_ = os.Rename(prefix+".log.part", fmt.Sprintf("%s.failed-%d", prefix, time.Now().UnixNano()))
		}
	}()
	kvSave(prefix+".bin", input)
	args := []string{"-M", "raspi0", "-display", "none", "-monitor", "none", "-serial", "stdio", "-no-reboot", "-bios", kvRoot + "/kernel.img",
		"-device", "loader,file=" + zeroModel + ",addr=0x01800000,force-raw=on",
		"-device", "loader,file=" + prefix + ".bin,addr=0x01400000,force-raw=on"}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
	defer cancel()
	cmd := exec.CommandContext(ctx, "qemu-system-arm", args...)
	cmd.Stderr = os.Stderr
	out, e := cmd.StdoutPipe()
	check(e)
	start := time.Now()
	kernel := sha256.Sum256(kvRead(kvRoot + "/kernel.img"))
	fmt.Fprintf(log, "START %s model=%s kernel=%x input=%x\n", start.Format(time.RFC3339), zeroSHA, kernel, sha256.Sum256(input))
	check(cmd.Start())
	defer func() { cancel(); cmd.Wait() }()
	lines := bufio.NewScanner(out)
	points := []kvPoint{}
	n := len(ids) - 1
	header, crc, done := false, false, false
	for lines.Scan() {
		l := strings.TrimSpace(lines.Text())
		fmt.Fprintf(log, "%s\n", l)
		switch {
		case strings.HasPrefix(l, "KV01 "):
			want := fmt.Sprintf("KV01 tag=%08x n=%d ctx=2048 batch=16 kv=%d meta=384 ", le.Uint32(input[12:]), n, plan.bytes())
			require(!header && strings.HasPrefix(l, want), "guest layout: %s, want %s", l, want)
			header = true
		case l == "CRC 96b9bf49":
			require(header && !crc, "bad CRC record")
			crc = true
		case strings.HasPrefix(l, "P "):
			pos := len(points) + 1
			require(crc && pos <= n, "unexpected prediction")
			points = append(points, kvGuestPoint(l, pos, ids[pos]))
			if pos%16 == 0 || pos == n {
				fmt.Fprintf(log, "TIME %d %.3f\n", pos, time.Since(start).Seconds())
			}
			if pos%128 != 0 && pos != 16 && pos != n {
				continue
			}
		case l == fmt.Sprintf("DONE n=%d guards=ok", n):
			done = len(points) == n
		case !strings.HasPrefix(l, "LAYER "):
			panic("unexpected guest output: " + l)
		}
		fmt.Printf("qemu %s %s %.1fs %s\n", name, plan.Name, time.Since(start).Seconds(), l)
		if done {
			break
		}
	}
	check(lines.Err())
	require(done, "guest terminated before guard check: %v", ctx.Err())
	check(log.Close())
	kvJSON("qemu/"+name+"-"+plan.Name+".json", points)
	check(os.Rename(prefix+".log.part", prefix+".log"))
	complete = true
}
func kvLaunch(args []string) {
	require(len(args) >= 3, "kv-qemu cal0|eval0 positions plan...")
	name, n := args[0], iOf(args[1])
	idx := -1
	data := kvData()
	for i := range data {
		if (i < kvCal && name == fmt.Sprintf("cal%d", i)) || (i >= kvCal && name == fmt.Sprintf("eval%d", i-kvCal)) {
			idx = i
		}
	}
	require(idx >= 0 && n > 0 && n <= kvPositions, "invalid work or length")
	zeroHash(zeroModel, zeroSHA)
	for _, label := range args[2:] {
		kvQEMU(fmt.Sprintf("%s-%04d", name, n), data[idx].Tokens[:n+1], kvPlanByName(label))
	}
}
func init() { actions["kv-qemu"] = kvLaunch }
