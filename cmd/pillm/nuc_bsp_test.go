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
)

// Probe the same EFI before paying for a 3B upload. Failure must leave
// the connection and the synchronous kernel usable.
func TestNucPoolProbeVM(t *testing.T) {
	if os.Getenv("NUC_POOL_TEST") != "probe" {
		t.Skip("set NUC_POOL_TEST=probe")
	}
	t.Chdir("../..")
	for _, tc := range []struct {
		cpus   int
		legacy bool
		want   string
	}{
		{4, false, "POOL OK"}, {3, false, "ERROR pool cpus"}, {4, true, "ERROR pool vector"},
	} {
		t.Run(fmt.Sprintf("cpus%d_legacy%t", tc.cpus, tc.legacy), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			vm := nucVM{lan: true, noAVX2: tc.legacy, config: "ram " + nucGuestTCP, ram: 1536, cpus: tc.cpus, usb: true}
			err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
				for range 3 {
					if err := l.exchange("POOLCHECK", tc.want); err != nil {
						return err
					}
					if err := l.exchange("PING", "PONG"); err != nil {
						return err
					}
				}
				if err := l.exchange("PSTATS", "POOL 0 0 0 0 0 0 0"); err != nil {
					return err
				}
				if err := l.setKernel("pi-block-guide-avx2-mp"); err != nil {
					return err
				}
				return l.exchange("QUIT", "BYE")
			})
			if err != nil {
				t.Fatal(err)
			}
		})
		if t.Failed() {
			break
		}
	}
}

func TestNucPoolCounters(t *testing.T) {
	for _, tc := range []struct {
		msg   string
		valid bool
	}{
		{"POOL 0 0 0 0 0 0 0", true},
		{"POOL 3 64 64 64 0 0 1", true},
		{"POOL 4 64 64 64 64 1 1", true},
		{"POOL 4 64 64 64 0 0 1", false},
		{"POOL 4 64 64 64 64 0 1", false},
		{"POOL 3 64 64 64 64 1 1", false},
		{"POOL 3 64 64 0 0 0 1", false},
		{"POOL 0 64 64 64 0 0 1", false},
		{"POOL 3 064 64 64 0 0 1", false},
		{"POOL 3 64 64 64 0 0 -1", false},
		{"POOL 3 64 64 64 0 0 18446744073709551616", false},
		{"POOL 3 64 64 64 0 0", false},
		{"ERROR frame", false},
	} {
		var tx, status bytes.Buffer
		l := nucLink{in: bufio.NewReader(strings.NewReader(tc.msg + "\n")), out: &tx}
		err := (nucRAM{}).command(&l, "/pool", io.Discard, &status)
		if (err == nil) != tc.valid || tx.String() != "PSTATS\n" || tc.valid != strings.Contains(status.String(), "bsp_rows=") {
			t.Fatalf("%s: %s %v %q", tc.msg, tx.String(), err, status.String())
		}
	}
}

// A refusal is recoverable in the interactive CLI. In particular, a failed
// probe or request must never appear as a successful four-worker run.
func TestNucPoolRefusal(t *testing.T) {
	input := strings.NewReader("/poolcheck\n/kernel pi-block-guide-avx2-pool4\nhello\n/kernel pi-block-guide-avx2-mp\n/pool\n/quit\n")
	var tx, out, status bytes.Buffer
	reply := "PONG\nRAM 1\nMODEL QW41 1929527360 1ef377ed pi-block-guide-avx2-mp\n" +
		"ERROR pool unsupported\nKERNEL pi-block-guide-avx2-pool4\nERROR pool unavailable\n" +
		"KERNEL pi-block-guide-avx2-mp\nPOOL 0 0 0 0 0 0 0\nBYE\n"
	l := nucLink{in: bufio.NewReader(strings.NewReader(reply)), out: &tx}
	ram := nucRAM{enabled: true, timing: true}
	if err := ram.talk(t.Context(), input, &out, &status, "", 4, false, false)(&l); err != nil {
		t.Fatal(err)
	}
	want := "PING\nCAPS\nSTATUS\nPOOLCHECK\nKERNEL pi-block-guide-avx2-pool4\n:4 68656c6c6f\nKERNEL pi-block-guide-avx2-mp\nPSTATS\nQUIT\n"
	if tx.String() != want || !strings.Contains(status.String(), "ERROR pool unsupported") ||
		!strings.Contains(status.String(), "ERROR pool unavailable") || !strings.Contains(status.String(), "workers=0") ||
		strings.Contains(status.String(), "NUC timing") || out.Len() != 0 {
		t.Fatalf("sent=%q out=%q status=%q", tx.String(), out.String(), status.String())
	}
}

// All three paths share a boot, weights, guide and panel representation.
// Reset the KV prefix even when repeating the same kernel at the turn.
func TestNucPool3BVM(t *testing.T) {
	if os.Getenv("NUC_POOL_TEST") != "3b" {
		t.Skip("set NUC_POOL_TEST=3b")
	}
	t.Chdir("../..")
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Minute)
	defer cancel()
	vm := nucVM{lan: true, usb: true, config: "ram " + nucGuestTCP, ram: 9216, cpus: 4}
	const prompt = "Write Python function inc(x) that returns x+1. Code only."
	const model = "MODEL QW41 1929527360 1ef377ed "
	const body = 36 * (2560 + 2048 + 2*11008 + 2048)
	err := vm.run(ctx, os.Stdout, os.Stdout, func(l *nucLink) error {
		for _, p := range [][2]string{{"CAPS", "RAM 1"}, {"REUSE", "REUSE 1"}, {"POOLCHECK", "POOL OK"}} {
			if err := l.exchange(p[0], p[1]); err != nil {
				return err
			}
		}
		l.session = chatSession()
		l.timing = os.Stdout
		if err := l.loadModel("build/nuc/qwen-3b/boot/model.sfm", os.Stdout); err != nil {
			return err
		}
		var base nucAnswer
		var ref string
		for i, width := range []int{0, 3, 4, 4, 3, 0} {
			k := "pi-block-guide-avx2-" + map[int]string{0: "mp", 3: "pool3", 4: "pool4"}[width]
			if err := l.setKernel(k); err != nil {
				return err
			}
			if err := l.exchange("STATUS", model+k); err != nil {
				return err
			}
			if err := l.exchange("DRAFT 1 80", "DRAFT 1 80"); err != nil {
				return err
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
			if i == 0 {
				base, ref = a, raw.String()
			} else if err := sameNucTrace(base, a); err != nil {
				return err
			} else if raw.String() != ref {
				return fmt.Errorf("different wire trace for %s", k)
			}
			if err := l.send("STATS\n"); err != nil {
				return err
			}
			msg, err := l.read()
			if err != nil {
				return err
			}
			var proposed, hits, calls, fallback int
			if _, err := fmt.Sscanf(msg, "STATS %d %d %d %d", &proposed, &hits, &calls, &fallback); err != nil {
				return err
			}
			heads := len(a.Tokens) - hits
			batches := (len(a.InputIDs)+15)/16 + heads - 1
			if proposed < hits || hits < 0 || heads < 1 || calls != 4*36*batches+heads || fallback != 0 {
				return fmt.Errorf("invalid jobs %s", msg)
			}
			rows := uint64(body*batches + 151936*heads)
			v, err := l.vectorStats()
			if err != nil {
				return err
			}
			p, err := l.poolStats()
			if err != nil {
				return err
			}
			if p[0] != uint64(width) || p[6] > uint64(calls) ||
				(width != 0 && (p[6] == 0 || p[1]+p[2]+p[3]+p[4] != rows)) ||
				(width == 4 && p[5] < uint64(calls)) || v[0] != uint64(3*calls)+p[5] || v[3] != 0 || v[4] != rows {
				return fmt.Errorf("%s vectors=%v pool=%v jobs=%d rows=%d", k, v, p, calls, rows)
			}
			for lane := 1; lane <= width; lane++ {
				if p[lane] < 64*uint64(calls) {
					return fmt.Errorf("worker %d missed reserved work", lane)
				}
			}
			fmt.Printf("round=%d mode=%s predictions=%d exact=ok rows=%d overlap=%d/%d\n", i/3+1, k, len(a.Tokens), rows, p[6], calls)
		}
		return l.exchange("QUIT", "BYE")
	})
	if err != nil {
		t.Fatal(err)
	}
}
