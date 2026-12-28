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
				// No AVX-512 in the legacy VM. Reject the new path before
				// decoding any EVEX instruction, then retry the AVX2 probes.
				if tc.legacy {
					if err := l.exchange("VNNICHECK", "ERROR vnni unavailable"); err != nil {
						return err
					}
				}
				for _, command := range []string{"SHADOW on", "SHADOW off"} {
					if err := l.exchange(command, "ERROR shadow"); err != nil {
						return err
					}
				}
				if err := l.exchange("SHADOWSTATS", "CHECKED 0"); err != nil {
					return err
				}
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
	glu := os.Getenv("NUC_POOL_TEST") == "swiglu"
	attention := glu || os.Getenv("NUC_POOL_TEST") == "attention"
	steps := attention || os.Getenv("NUC_POOL_TEST") == "steps"
	policies := steps || os.Getenv("NUC_POOL_TEST") == "policies"
	if !policies && os.Getenv("NUC_POOL_TEST") != "3b" {
		t.Skip("set NUC_POOL_TEST=3b, policies, steps, attention or swiglu")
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
		widths := []int{0, 3, 4, 4, 3, 0}
		drafts := []string{"1:100:single", "1:35:head", "1:35:prefer", "1:35:blend", "1:80"}
		if steps {
			// Low extension thresholds deliberately exercise verification
			// and rejection. These are not performance settings.
			drafts = []string{"1:100:single", "1:50:prefer", "2:50:ind-0-1", "3:50:ind-0-1-1", "2:50:dep-0-1", "3:50:dep-0-1-1"}
		}
		if policies {
			widths = make([]int, len(drafts))
			for i := range widths {
				widths[i] = 4
			}
		}
		for i, width := range widths {
			k := "pi-block-guide-avx2-" + map[int]string{0: "mp", 3: "pool3", 4: "pool4"}[width]
			if err := l.setKernel(k); err != nil {
				return err
			}
			if err := l.exchange("STATUS", model+k); err != nil {
				return err
			}
			gate := "ref"
			if glu {
				gate = []string{"ref", "sse", "check-sse", "sse", "check-sse", "check-sse"}[i]
				if err := l.exchange("SWIGLU sse", "ERROR swiglu"); err != nil {
					return err
				}
				if err := l.exchange("GLUSTATS", "GLUSTATS ref 0 0 0 0"); err != nil {
					return err
				}
			}
			attn := "ref"
			if attention {
				attn = []string{"ref", "check-sse", "sse", "check-sse", "sse", "check-sse"}[i]
				if err := l.exchange("ATTENTION sse", "ERROR attention"); err != nil {
					return err
				}
				if err := l.exchange("ATTNSTATS", "ATTNSTATS ref 0 0 0 0 0"); err != nil {
					return err
				}
			}
			draft := "1:80"
			if policies {
				draft = drafts[i]
				if err := l.setPort("mix"); err != nil {
					return err
				}
				if attention {
					for _, bad := range []string{"zmm", "soft", "check-soft", "check-ref", "bogus"} {
						if err := l.exchange("ATTENTION "+bad, "ERROR attention"); err != nil {
							return err
						}
					}
					if err := l.setAttention(attn); err != nil {
						return err
					}
				}
				if glu {
					for _, bad := range []string{"wide", "check-wide", "check-ref", "xyz"} {
						if err := l.exchange("SWIGLU "+bad, "ERROR swiglu"); err != nil {
							return err
						}
					}
					if err := l.setGate(gate); err != nil {
						return err
					}
				}
				invalidDrafts := []string{"DRAFT 1 60 single", "DRAFT 2 35 blend", "DRAFT 1 35 unknown"}
				if steps {
					invalidDrafts = append(invalidDrafts, "DRAFT 2 50 dep-0-0", "DRAFT 3 50 dep-0-40", "DRAFT 2 50 dep-0-1-1")
				}
				for _, bad := range invalidDrafts {
					if err := l.exchange(bad, "ERROR draft"); err != nil {
						return err
					}
				}
			}
			d, err := (nucRAM{kernel: k, draft: draft}).draftCommand()
			if err != nil {
				return err
			}
			if err := l.exchange(d, d); err != nil {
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
			if policies && ((i == 0 && proposed != 0) || (i > 0 && (proposed == 0 || hits == 0))) {
				return fmt.Errorf("invalid draft counts for %s: %s", draft, msg)
			}
			heads := len(a.Tokens) - hits
			batches := (len(a.InputIDs)+15)/16 + heads - 1
			if proposed < hits || hits < 0 || heads < 1 || calls != 4*36*batches+heads || fallback != 0 {
				return fmt.Errorf("invalid jobs %s", msg)
			}
			if steps {
				mode, counts, err := l.portStats()
				if err != nil {
					return err
				}
				// The AVX2 VM decomposes a three-row verify into 2+1.
				// Four-row verification is distinguishable from the eleven
				// groups of four which consumed the 44-token prompt.
				const panels = 10838016
				const head = 1215488
				total := counts[0] + 2*counts[1] + 3*counts[2] + 4*counts[3]
				want := uint64((44+heads-1+proposed)*panels + (heads+proposed)*head)
				if mode != "mix" || counts[2] != 0 || total != want || counts[3] < 11*panels {
					return fmt.Errorf("unexpected verification widths %s %v", draft, counts)
				}
				extra := counts[3] - 11*panels
				visits := counts[0] + counts[1] + counts[3]
				baseVisits := uint64(11*panels + head + (heads-1)*(head+panels))
				if visits < baseVisits || (visits-baseVisits)%(panels+head) != 0 || extra%(panels+head) != 0 {
					return fmt.Errorf("nonintegral pass counts %s %v", draft, counts)
				}
				n3, n4 := (visits-baseVisits)/(panels+head), extra/(panels+head)
				if (strings.HasPrefix(draft, "2:") && (n3 == 0 || n4 != 0)) || (strings.HasPrefix(draft, "3:") && n4 == 0) {
					return fmt.Errorf("new draft did not run: %s %d %d", draft, n3, n4)
				}
				fmt.Printf("DRAFTCHECK %s n3=%d n4=%d\n", draft, n3, n4)
			}
			if glu {
				mode, n, err := l.gateStats()
				if err != nil {
					return err
				}
				want := uint64((44 + heads - 1 + proposed) * 36)
				if gate == "ref" {
					want = 0
				}
				if mode != gate || n[0] != want {
					return fmt.Errorf("SwiGLU %s want %s, rows %d got %v", mode, gate, want, n)
				}
			}
			if attention {
				mode, n, err := l.attentionStats()
				if err != nil {
					return err
				}
				groups := uint64(0)
				if attn != "ref" {
					groups = uint64((44 + heads - 1 + proposed) * 36 * 2)
				}
				if mode != attn || n[0] != groups || n[1]%72 != 0 {
					return fmt.Errorf("attention %s, want %s: groups %d, counters %v", mode, attn, groups, n)
				}
				if err := l.setPort("mix"); err != nil {
					return err
				}
				if err := l.exchange("ATTNSTATS", "ATTNSTATS ref 0 0 0 0 0"); err != nil {
					return err
				}
			}
			if glu {
				if err := l.exchange("GLUSTATS", "GLUSTATS ref 0 0 0 0"); err != nil {
					return err
				}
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
