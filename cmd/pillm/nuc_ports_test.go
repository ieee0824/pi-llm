package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

func TestNucPortValidation(t *testing.T) {
	ok := nucRAM{kernel: "pi-block-avx2-mp", port: "direct"}
	if ok.checkPort() != nil || ok.checkInitialModel(int64(qwen.Coder3.Size())) != nil || ok.checkInitialModel(int64(qwen.Coder3.CompactSize())) == nil || ok.checkInitialModel(int64(qwen.Coder15.Size())) == nil {
		t.Fatal("incorrect model allowlist")
	}
	for _, r := range []nucRAM{{port: "fold"}, {kernel: "pi-block-avx2-mp", port: "expanded"}, {kernel: "pi-guide-avx2-mp", port: "stock"}, {kernel: "pi-block-copy-avx2-mp", port: "shuffle"}} {
		if r.checkPort() == nil {
			t.Fatalf("accepted %#v", r)
		}
	}
	for _, cmd := range []string{"/ports x", "/port expanded", "/port stock\nQUIT", "/microcheck x", "/vnnicheck x", "/port zword\nQUIT", "/contend zword hot same", "/micro stock 3 hot", "/micro stock 1 hot\nPING", "/micro xxx 1 stream", "/micro fold 01 mid"} {
		var tx bytes.Buffer
		l := nucLink{in: bufio.NewReader(strings.NewReader("")), out: &tx}
		if err := (nucRAM{}).command(&l, cmd, io.Discard, io.Discard); err == nil || tx.Len() > 0 {
			t.Fatalf("sent %q for %q", tx.String(), cmd)
		}
	}
	for _, tc := range []struct {
		req, reply string
		valid      bool
	}{
		{"/port fold", "PORT fold", true}, {"/port fold", "PORT pipe", false},
		{"/port zpair", "PORT zpair", true}, {"/port zpair", "ERROR vbmi unavailable", false},
		{"/port zvbmi", "PORT zswap", false}, {"/port zlocal", "PORT zlocal", true},
		{"/ports", "PORTS zvbmi 1 2 3 4", true}, {"/ports", "PORTS zlocal 1 2 3", false},
		{"/micro zpair 3 hot", "MICRO zpair 3 hot 11 4096 33", true},
		{"/port zgrain", "PORT zgrain", true}, {"/port ztable", "ERROR vbmi unavailable", false},
		{"/ports", "PORTS znext 1 2 3 4", true}, {"/ports", "PORTS ztable 1 2 3", false},
		{"/ports", "PORTS direct 3 4 1", true}, {"/ports", "PORTS direct 3 04 1", false},
		{"/ports", "PORTS expanded 3 1 1", false}, {"/ports", "PORTS stock 3 1 -1", false},
		{"/shadow on", "SHADOW on", true}, {"/shadow off", "SHADOW on", false},
		{"/shadowstats", "CHECKED 0", true}, {"/shadowstats", "CHECKED 1189072", true},
		{"/shadowstats", "CHECKED -1", false}, {"/shadowstats", "CHECKED 01", false},
		{"/vnnicheck", nucVNNITriple, true}, {"/vnnicheck", "VNNICHECK 72 61825", false},
		{"/vnnicheck", nucVNNIOK, true}, {"/vnnicheck", "VNNICHECK 54 46367", false},
		{"/vnnicheck", "ERROR vnni unavailable", false},
		{"/vnnicheck", nucVNNILegacy, true}, {"/vnnicheck", "VNNICHECK 63 54095", false},
		{"/ports", "PORTS zswap 1 2 3 4", true}, {"/ports", "PORTS zswap 1 2 3", false},
		{"/micro zswap 3 hot", "MICRO zswap 3 hot 11 4096 33", true},
		{"/ports", "PORTS zword3 1 2 3 4", true}, {"/ports", "PORTS zword3 1 2 3", false},
		{"/ports", "PORTS zwordpf 1 2 3 4", false}, {"/ports", "PORTS zword3 1 2 -5 4", false},
		{"/micro zword3 3 hot", "MICRO zword3 3 hot 11 4096 33", true},
		{"/micro zwordpf 3 hot", "MICRO zwordpf 3 hot 11 4096 33", true},
		{"/micro zword 1 hot", "MICRO zword 1 hot 11 4096 33", true},
		{"/micro ybyte 1 hot", "MICRO ybyte 1 hot 11 4096 33", false},
		{"/microcheck", nucMicroOK, true}, {"/microcheck", "ERROR micro mismatch", false},
		{"/micro stock 1 hot", "MICRO stock 1 hot 1 2048 33", true},
		{"/micro expanded 2 stream", "MICRO expanded 2 stream 44 131072 128", true},
		{"/micro stock 1 hot", "MICRO stock 1 hot 1 2048 32", false},
		{"/micro stock 1 hot", "MICRO stock 1 hot 0 2048 33", false},
		{"/micro stock 1 hot", "MICRO fold 1 hot 10 2048 33", false},
	} {
		l := nucLink{in: bufio.NewReader(strings.NewReader(tc.reply + "\n")), out: io.Discard}
		err := (nucRAM{}).command(&l, tc.req, io.Discard, io.Discard)
		if (err == nil) != tc.valid {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestNucPortMicroVM(t *testing.T) {
	if os.Getenv("NUC_PORT_TEST") != "micro" {
		t.Skip("set NUC_PORT_TEST=micro")
	}
	t.Chdir("../..")
	for _, legacy := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 45*time.Minute)
		vm := nucVM{lan: true, noAVX2: legacy, config: "ram " + nucGuestTCP, ram: 1536, cpus: 4, usb: true}
		err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
			for _, p := range [][2]string{{"CAPS", "RAM 1"}, {"PORT stock", "ERROR port"}, {"PORT expanded", "ERROR port"}, {"MICRO stock 3 hot", "ERROR micro"}, {"MICRO pipe 1 slow", "ERROR micro"}, {"MICRO stock 1 hot x", "ERROR micro"}} {
				if err := l.exchange(p[0], p[1]); err != nil {
					return err
				}
			}
			if legacy {
				if err := l.exchange("MICROCHECK", "ERROR micro vector"); err != nil {
					return err
				}
				if err := l.exchange("MICRO fold 1 hot", "ERROR micro vector"); err != nil {
					return err
				}
				if err := l.exchange("PING", "PONG"); err != nil {
					return err
				}
				return l.exchange("QUIT", "BYE")
			}
			if err := (nucRAM{}).command(l, "/microcheck", io.Discard, os.Stdout); err != nil {
				return err
			}
			variants := strings.Split(nucAVX2Ports+"|expanded", "|")
			for round := range 5 {
				fmt.Printf("ROUND %d\n", round+1)
				for i, size := range []string{"hot", "mid", "stream"} {
					for j, n := range []int{1, 2, 4} {
						for k := range variants {
							mode := variants[(round*3+i+j+k)%len(variants)]
							if err := l.micro(fmt.Sprintf("%s %d %s", mode, n, size), os.Stdout); err != nil {
								return err
							}
						}
					}
				}
			}
			return l.exchange("QUIT", "BYE")
		})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Count 8-row, 32-column panel visits at each position width, including
// both gate and up matrices. DRAFT 1:80 makes every proposal a pair.
func checkNucPortWork(l *nucLink, mode string, guided bool, width int) error {
	const bodyRows = 36 * (2560 + 2048 + 2*11008 + 2048)
	const body = 36 * ((2560+2048+2*11008)*2048 + 2048*11008) / 256
	const head = 151936 * 2048 / 256
	proposed, hits := 0, 0
	if guided {
		proposed, hits = 6, 5
	}
	heads := 16 - hits
	batches := 3 + heads - 1
	matrices := 4
	if mode == "plain" {
		matrices = 5
	}
	calls := matrices*36*batches + heads
	rows := uint64(bodyRows*batches + 151936*heads)
	if err := l.exchange("STATS", fmt.Sprintf("STATS %d %d %d 0", proposed, hits, calls)); err != nil {
		return err
	}
	v, err := l.vectorStats()
	if err != nil {
		return err
	}
	pool, err := l.poolStats()
	if err != nil {
		return err
	}
	if pool[0] != uint64(width) || pool[6] > uint64(calls) || (width != 0 && (pool[6] == 0 || pool[1]+pool[2]+pool[3]+pool[4] != rows)) ||
		(width == 4 && pool[5] < uint64(calls)) || v[0] != uint64(3*calls)+pool[5] || v[3] != 0 || v[4] != rows {
		return fmt.Errorf("mode=%s vectors=%v pool=%v jobs=%d rows=%d", mode, v, pool, calls, rows)
	}
	for i := 1; i <= width; i++ {
		if pool[i] < uint64(calls*64) {
			return fmt.Errorf("no reserved work on lane %d", i)
		}
	}
	// Three prefill chunks (16+16+12) and one vocabulary projection.
	want := [4]uint64{uint64((heads-1-proposed)*body + (heads-proposed)*head), uint64(proposed * (body + head)), 0, 11 * body}
	got, counts, err := l.portStats()
	if err != nil {
		return err
	}
	if mode == "plain" {
		if got != "stock" || counts != [4]uint64{} {
			return fmt.Errorf("plain unexpectedly used a PORT kernel: %s %v", got, counts)
		}
		return nil
	}
	if got != mode || counts != want {
		return fmt.Errorf("PORTS %s %v expected %s %v", got, counts, mode, want)
	}
	return nil
}

func TestNucPort3BVM(t *testing.T) {
	if os.Getenv("NUC_PORT_TEST") != "3b" {
		t.Skip("set NUC_PORT_TEST=3b")
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Minute)
	defer cancel()
	vm := nucVM{lan: true, usb: true, config: "ram " + nucGuestTCP, ram: 9216, cpus: 4}
	const prompt = "Write Python function inc(x) that returns x+1. Code only."
	const model = "MODEL QW41 1929527360 1ef377ed "
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		for _, p := range [][2]string{{"CAPS", "RAM 1"}, {"REUSE", "REUSE 1"}, {"POOLCHECK", "POOL OK"}, {"MICROCHECK", nucMicroOK}} {
			if err := l.exchange(p[0], p[1]); err != nil {
				return err
			}
		}
		l.session = chatSession()
		l.timing = os.Stdout
		if err := l.loadModel("build/nuc/qwen-3b/boot/model.sfm", os.Stdout); err != nil {
			return err
		}
		if err := l.exchange("PORT expanded", "ERROR port"); err != nil {
			return err
		}
		var base nucAnswer
		var wire string
		run := func(name string, guided bool, width int) error {
			k := "pi-block-avx2-mp"
			if name == "plain" {
				k = "pi-avx2-mp"
			}
			if guided {
				k = "pi-block-guide-avx2-" + map[int]string{0: "mp", 3: "pool3", 4: "pool4"}[width]
			}
			start := time.Now()
			if err := l.setKernel(k); err != nil {
				return err
			}
			fmt.Printf("NUC setup kernel=%s seconds=%.6f\n", k, time.Since(start).Seconds())
			if err := l.exchange("STATUS", model+k); err != nil {
				return err
			}
			if name == "plain" {
				if err := l.exchange("PORT split", "ERROR port"); err != nil {
					return err
				}
			} else if err := l.setPort(name); err != nil {
				return err
			}
			if guided {
				if err := l.exchange("DRAFT 1 80", "DRAFT 1 80"); err != nil {
					return err
				}
			}
			var raw bytes.Buffer
			l.trace = io.MultiWriter(os.Stdout, &raw)
			a, err := l.ask(prompt, 32, io.Discard)
			l.trace = os.Stdout
			if err != nil {
				return err
			}
			if a.Reused != 0 || !a.EOS || len(a.InputIDs) != 44 || len(a.Tokens) != 16 || !strings.Contains(a.Text, "def inc(x)") || !strings.Contains(strings.ReplaceAll(a.Text, " ", ""), "returnx+1") {
				return fmt.Errorf("unexpected output %q prefix=%d eos=%v", a.Text, a.Reused, a.EOS)
			}
			if wire == "" {
				base, wire = a, raw.String()
			} else if err := sameNucTrace(base, a); err != nil {
				return err
			} else if wire != raw.String() {
				return fmt.Errorf("wire trace differs for %s %s", name, k)
			}
			if err := checkNucPortWork(l, name, guided, width); err != nil {
				return err
			}
			fmt.Printf("mode=%s kernel=%s predictions=%d exact=ok\n", name, k, len(a.Tokens))
			return nil
		}
		if err := run("plain", false, 0); err != nil {
			return err
		}
		names := strings.Split(nucAVX2Ports, "|")
		for _, name := range names {
			if err := run(name, false, 0); err != nil {
				return err
			}
		}
		for i := len(names) - 1; i >= 0; i-- {
			if err := run(names[i], true, 0); err != nil {
				return err
			}
		}
		for _, c := range []struct {
			name  string
			width int
		}{{"stock", 3}, {"stock", 4}, {"mix", 4}, {"mix", 3}, {"split", 3}, {"split", 4}, {"split1", 4}, {"split1", 3}} {
			if err := run(c.name, true, c.width); err != nil {
				return err
			}
		}
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNucContentionValidation(t *testing.T) {
	const topo = "TOPO 0:0:0 2:1:0 3:1:1 1:0:1\n"
	for _, tc := range []struct {
		cmd, reply string
		valid      bool
	}{
		{"/topo", topo, true}, {"/topo", "TOPO 0:0:0 1:0:1 2:1:0 3:1:1\n", false},
		{"/topo", "TOPO 0:0:0 2:1:1 3:1:1 1:0:1\n", false}, {"/topo", "TOPO 0:0:0 2:1:0 2:1:1 1:0:1\n", false},
		{"/clock", "CLOCK 19 20 21 22 20\n", true}, {"/clock", "CLOCK 19 20 0 22 20\n", false},
		{"/contend fold hot same", topo + "CONTEND fold hot same 16384 2:9:10:20 3:8:11:21\n", true},
		{"/contend fold hot apart", topo + "CONTEND fold hot apart 16384 2:9:10:20 3:8:11:21\n", false},
		{"/contend stock hot same", topo + "CONTEND stock hot same 16384 2:9:10:20 3:8:20:30\n", false},
		{"/contend stock hot same", topo + "CONTEND stock hot same 16384 2:11:10:20 3:8:12:22\n", false},
		{"/contend read stream all", topo + "CONTEND read stream all 131072 2:7:11:19 3:8:13:22 1:10:10:21\n", true},
		{"/contend read hot solo", topo + "CONTEND read hot solo 131072 2:9:10:20\n", false},
		{"/contend expanded hot solo", "", false}, {"/contend read hot solo\nPING", "", false},
	} {
		var tx bytes.Buffer
		l := nucLink{in: bufio.NewReader(strings.NewReader(tc.reply)), out: &tx}
		err := (nucRAM{}).command(&l, tc.cmd, io.Discard, io.Discard)
		if (err == nil) != tc.valid || (tc.reply == "" && tx.Len() > 0) {
			t.Fatalf("%+v: %v; tx=%q", tc, err, tx.String())
		}
	}
}

func TestNucContentionVM(t *testing.T) {
	if os.Getenv("NUC_PORT_TEST") != "smt" {
		t.Skip("set NUC_PORT_TEST=smt")
	}
	t.Chdir("../..")
	for _, paired := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
		vm := nucVM{lan: true, config: "ram " + nucGuestTCP, ram: 1536, cpus: 4, usb: true, smtPair: paired}
		err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
			if err := l.exchange("CAPS", "RAM 1"); err != nil {
				return err
			}
			if !paired {
				if err := l.exchange("TOPO", "ERROR topology"); err != nil {
					return err
				}
				if err := l.exchange("CONTEND fold hot same", "ERROR topology"); err != nil {
					return err
				}
				return l.exchange("QUIT", "BYE")
			}
			for _, q := range []string{"/topo", "/clock", "/microcheck"} {
				if err := (nucRAM{}).command(l, q, io.Discard, os.Stdout); err != nil {
					return err
				}
			}
			if err := l.exchange("CONTEND expanded hot same", "ERROR contend"); err != nil {
				return err
			}
			for _, size := range []string{"hot", "stream"} {
				for _, mode := range []string{"stock", "fold", "split", "read"} {
					for _, group := range []string{"solo", "same", "apart", "all"} {
						if err := l.contend(mode+" "+size+" "+group, os.Stdout); err != nil {
							return err
						}
					}
				}
			}
			return l.exchange("QUIT", "BYE")
		})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestNucVectorState(t *testing.T) {
	for _, s := range []string{"VSTATE 1 0 1 0 1 7 4 832", "VSTATE 1 0 1 0 519 743 4 832",
		"VSTATE 1 0 1 0 743 743 228 2688", "VSTATE 1 0 1 1 231 231 228 2688",
		"VSTATE 1 0 1 0 1031 1031 0 0", "VSTATE 0 0 1 0 0 0 0 0"} {
		var tx, out bytes.Buffer
		l := &nucLink{in: bufio.NewReader(strings.NewReader(s + "\n")), out: &tx}
		if err := (nucRAM{}).command(l, "/vstate", io.Discard, &out); err != nil || tx.String() != "VSTATE\n" || !strings.Contains(out.String(), "NUC state hw=") {
			t.Fatalf("%q: %v %q", s, err, out.String())
		}
	}
	for _, s := range []string{"", "ERROR state restore", "VSTATE 1 0 1 0 7 7 228 2688", "VSTATE 1 0 1 0 231 231 4 832",
		"VSTATE 1 0 1 0 231 7 228 2688", "VSTATE 1 0 1 0 7 7 4 831", "VSTATE 1 0 1 0 1 7 0 832",
		"VSTATE 1 8 1 1 7 7 4 832", "VSTATE 1 0 1 0 231 231 228 2688 0"} {
		l := &nucLink{in: bufio.NewReader(strings.NewReader(s + "\n")), out: io.Discard}
		if _, err := l.vectorState(io.Discard); err == nil {
			t.Fatal("accepted", s)
		}
	}
}

func TestNucPortSession(t *testing.T) {
	var tx, out bytes.Buffer
	const kernel = "pi-block-guide-avx2-mp"
	const transcript = "RAM 1\nREUSE 1\nKERNEL " + kernel + "\nPORT mix\nDRAFT 1 80\nMODEL QW41 1929527360 1ef377ed " + kernel + "\n" +
		"ERROR port\nPORT stock\nPORTS mix 9 8 7\n"
	l := &nucLink{in: bufio.NewReader(strings.NewReader(transcript)), out: &tx}
	ram := nucRAM{enabled: true, reuse: true, kernel: kernel, port: "mix", draft: "1:80"}
	if err := ram.start(l, &out); err != nil {
		t.Fatal(err)
	}
	l.previous = []int{1, 2, 3}
	if l.setPort("split") == nil || len(l.previous) != 3 {
		t.Fatal("rejected mode reset the prefix")
	}
	if err := ram.command(l, "/port stock", io.Discard, &out); err != nil || l.previous != nil {
		t.Fatalf("switch did not reset prefix %v", err)
	}
	if err := ram.command(l, "/ports", io.Discard, &out); err != nil {
		t.Fatal(err)
	}
	const want = "CAPS\nREUSE\nKERNEL " + kernel + "\nPORT mix\nDRAFT 1 80\nSTATUS\nPORT split\nPORT stock\nPORTSTATS\n"
	if tx.String() != want || !strings.Contains(out.String(), "NUC panels mix n1=9 n2=8 n4=7") {
		t.Fatalf("tx=%q status=%q", tx.String(), out.String())
	}
}
