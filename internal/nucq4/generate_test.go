package nucq4

import (
	"fmt"
	"strings"
	"testing"
)

func query(cmd, fields string) exchange {
	return exchange{cmd, cmd + " " + fields}
}

func echo(cmd string) exchange { return exchange{cmd, cmd} }

var (
	fastMode = query("Q4 MODE", Fast+" 4 0")
	packed   = query("Q4 PACK", "2585591808 415")
	stream   = query("Q4 STREAM INFO", "41943040 18622709760")
	dense    = query("Q4 DENSE INFO", "351797248")
	tuned    = query("Q4 OPT", "2 770000")
	batch16  = query("Q4 BATCH", "16 127")
)

func fastSteps() []exchange {
	steps := []exchange{query("Q4 SMP", "2"), fastMode}
	for _, key := range strings.Fields("Q8 JOINT BLOCK4 EXPERT MIXER DECODE STREAM DENSE LINE") {
		steps = append(steps, query("Q4 "+key, "1"))
	}
	return steps
}

func TestGenerateRestoresSpec(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(fmt.Sprintf("reject=%v", reject), func(t *testing.T) {
			steps := append([]exchange{query("Q4 SPEC", "0")}, fastSteps()...)
			steps = append(steps, stream, dense, packed, stream, dense, tuned, batch16,
				exchange{"Q4 PREFIX ON", "Q4 PREFIX 1 0 0 0"},
				query("Q4 PREFILL mix4", "0 0"), echo("Q4 SPEC 2"))
			const ask = "Q4 ASK 1 0 2 3 4 5 6 7 8"
			if reject {
				steps = append(steps, exchange{ask, "ERROR Q4 invalid"}, echo("Q4 SPEC 0"))
			} else {
				var frames strings.Builder
				frames.WriteString("Q4 START 7 1\n")
				for i := range 6 {
					fmt.Fprintln(&frames, "Q4 INPUT", i)
				}
				frames.WriteString("Q4 TOKEN 6 2 0 40000000 3f800000\nQ4 END 1 0 7\nQ4 DONE")
				steps = append(steps, exchange{ask, frames.String()}, echo("Q4 SPEC 0"),
					query("Q4 PREFIX", "1 0 0 0"), query("Q4 PREFILL", "mix4 1 1"))
			}
			q := scripted(t, steps...)
			r, err := q.Generate(Request{IDs: []int{2, 3, 4, 5, 6, 7, 8}, Limit: 1}, Options{Spec: "auto"})
			if reject {
				if err == nil || r != nil {
					t.Fatal("unexpectedly accepted rejected generation")
				}
			} else if err != nil || !r.Prefix.Enabled || len(r.Tokens) != 1 || r.Tokens[0].ID != 2 {
				t.Fatalf("result %+v, error %v", r, err)
			}
		})
	}
}

func TestConfigureViews(t *testing.T) {
	t.Run("automatic without prepared views", func(t *testing.T) {
		missing := query("Q4 STREAM INFO", "0 0")
		q := scripted(t, append(fastSteps(), missing, missing, packed, echo("Q4 MODE x-tvfast 4 0"))...)
		mode, prefill, err := q.Configure(Options{})
		if err != nil || mode != (Mode{2, "x-tvfast", 4, 0}) || prefill != "mix4" {
			t.Fatalf("%v %q %v", mode, prefill, err)
		}
	})
	t.Run("explicitly prepare views", func(t *testing.T) {
		q := scripted(t, append(fastSteps(), packed, query("Q4 STREAM ROUTERS", "41943040 0"),
			query("Q4 STREAM EXPERTS", "41943040 18622709760"), query("Q4 DENSE PACK", "351797248"))...)
		mode, prefill, err := q.Configure(Options{Q8: Fast})
		if err != nil || mode.Name != Fast || prefill != "mix4" {
			t.Fatalf("%v %q %v", mode, prefill, err)
		}
	})
	t.Run("unexpected sizes", func(t *testing.T) {
		q := scripted(t, append(fastSteps(), query("Q4 STREAM INFO", "41943040 1"))...)
		if _, _, err := q.Configure(Options{}); err == nil {
			t.Fatal("accepted partial expert view")
		}
	})
}

func TestTuneLeavesExistingSessionAlone(t *testing.T) {
	for _, hasSession := range []bool{false, true} {
		t.Run(fmt.Sprintf("hasSession=%v", hasSession), func(t *testing.T) {
			session := exchange{"Q4 SESSION LAST", NoSession}
			if hasSession {
				session[1] = "Q4 SESSION LAST 33 32 32 0 123 hit"
			}
			qsa := query("Q4 QSA", "7")
			steps := []exchange{query("Q4 OPT", "2 0"), qsa, session}
			if !hasSession {
				steps = append(steps, echo(tuned[1]), tuned)
			}
			steps = append(steps, query("Q4 BATCH", "4 0"), tuned, qsa, session)
			if !hasSession {
				steps = append(steps, query("Q4 GUIDE", "1 256 0"), echo(batch16[1]), batch16)
			}
			q := scripted(t, steps...)
			if err := q.PreferProjections(); err != nil {
				t.Fatal(err)
			}
			if err := q.PreferBatch(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSummaryReadOnly(t *testing.T) {
	q := scripted(t, query("Q4 LIMITS", "32768 1024"), query("Q4 SMP", "2"), fastMode,
		query("Q4 MEMORY", "491 32897839104 1 11908812800 10696806400"), query("Q4 PACKED", "2585591808 415"),
		stream, dense, query("Q4 PREFIX", "1 1 0 66813952"), query("Q4 PREFILL", "mix4 1 4"),
		query("Q4 SPEC", "0"), query("Q4 SPEC LAST", "1 1 4 3"), batch16, query("Q4 GUIDE", "1 256 1"),
		query("Q4 INDEX", "1 2051"), query("Q4 BATCH LAST", "0 1 2 0 0 0"), tuned,
		query("Q4 EXPERT LAST", "160 960 3"), query("Q4 MIXER LAST", "560 1920 560 1920"))
	s, err := q.Summary(Hello{Status: Status{Pages, 1, 1}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"491/491", "32,768位置", "1,024トークン", "CPU 4スレッド", "16位置×1組", "保存済み", "候補4個中3個採択", "770000"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %q", want, s)
		}
	}
}
