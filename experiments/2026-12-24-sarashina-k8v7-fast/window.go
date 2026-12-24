package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// The original checkKVWindow predates the per-trial tags. Match its six
// requests including the rejection and compare the two shipping images.
// Apply the same measured-frequency tolerance as the paired Pi trials.
func readWindow(path string) (string, []string, []row) {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	var records []string
	var stats []row
	var image string
	var done, stamps, gpu, packed, requests, results, rejected, summaries, tokens, profiles int
	var last, first, att, attFirst, attRest, input, prefix int64
	var passed bool
	for _, line := range strings.Split(string(data), "\n") {
		w := strings.Fields(line)
		if len(w) == 0 {
			continue
		}
		switch w[0] {
		case "source=ram":
			crc := strings.TrimPrefix(w[1], "image_crc=")
			check(len(crc) == 8 && (image == "" || image == crc) && strings.HasSuffix(line, "model_bytes=290107570 model_crc=96b9bf49 valid=true phase=idle kernel_at=0 model_at=0"), "changed RAM image or model")
			image = crc
			stamps++
		case "mode=Y":
			check(line == "mode=Y gpu_checked=true arm_mib=448 layout=q4x16", "wrong GPU configuration")
			gpu++
		case "context=2048":
			check(line == "context=2048 kv=K8V7 input_bytes=16384", "wrong context")
			records = append(records, line)
		case "TRIAL":
			check(requests == summaries && requests < 6 && stamps == 1 && gpu == 1 && packed == 1 && strings.HasPrefix(line, "TRIAL mode=Y "), "wrong request")
			requests++
			tokens, profiles, last = 0, 0, 0
			first, attFirst, attRest, input, prefix = 0, 0, 0, 0, 0
			records = append(records, line)
		case "INPUT":
			check(input == 0 && requests != 2, "duplicate or rejected input")
			input = int64(len(w) - 1)
			prefix = -1
			records = append(records, line)
		case "PREFIX":
			check(prefix == -1, "missing input or repeated prefix")
			prefix = number(w[1])
			records = append(records, line)
		case "TEXT":
			records = append(records, line)
		case "PROFILE":
			p := fields(w[3:])
			batches := int64(1)
			if profiles == 0 {
				batches = (input - prefix + 15) / 16
			}
			check(w[1] == "Y" && number(w[2]) == int64(tokens+1) && p.get("cpu") == 0 &&
				p.get("calls") == p.get("frames") && p["frames"] == 240*batches+25 &&
				nominal(p.get("v3d"), 300000000) && profiles == tokens, "GPU fallback or clock")
			att = p.get("attention")
			profiles++
		case "TOKEN":
			tokens++
			check(len(w) == 7 && number(w[1]) == int64(tokens) && tokens == profiles && att > 0 && number(w[6])-last > att, "token count or clock")
			last = number(w[6])
			if tokens == 1 {
				first, attFirst = last, att
			} else {
				attRest += att
			}
			records = append(records, strings.Join(w[:6], " "))
		case "STATS":
			s := fields(w[1:])
			check(requests != 2 && nominal(s.get("run_arm"), 1000000000) && nominal(s.get("end_arm"), 1000000000) && nominal(s.get("idle_arm"), 700000000) && s.get("boost_error") == 0 && s.get("flags")&15 == 0, "board clock")
			check(s.get("tokens") == int64(tokens) && s.get("total_us") == last && s.get("first_us") == first && first+s.get("decode_us") == last, "timers disagree")
			s["first_attention"], s["decode_attention"] = attFirst, attRest
			stats = append(stats, s)
		case "RESULT":
			_, text, ok := strings.Cut(line, " text=")
			check(ok && text != "", "no result text")
			records = append(records, text)
			results++
		case "ERROR":
			check(line == "ERROR context" && requests == 2 && tokens == 0, "unexpected rejection")
			records = append(records, line)
			rejected++
		case "[done]":
			done++
		case "SUMMARY":
			s := fields(w[1:])
			check(requests == summaries+1 && done == requests && s.get("wall_us") > 0 && tokens == profiles &&
				s.get("input") == input && s.get("reused") == prefix &&
				s.get("input") == []int64{7, 0, 2047, 2047, 2041, 7}[summaries] &&
				s.get("reused") == []int64{0, 0, 0, 2046, 2035, 0}[summaries] &&
				s.get("outputs") == []int64{6, 0, 1, 1, 7, 6}[summaries] && s["outputs"] == int64(tokens), "wrong window or continuation")
			summaries++
		case "FAIL":
			panic("failed test")
		case "PASS":
			passed = true
		default:
			if strings.HasPrefix(line, "pack_us=") {
				check(strings.HasSuffix(line, "packed_crc=e6d9b407"), "wrong packed weights")
				packed++
			}
		}
	}
	check(passed && stamps == 2 && gpu == 2 && packed == 2 && requests == 6 && summaries == 6 && done == 6 && results == 5 && rejected == 1 && len(stats) == 5, "incomplete window log")
	return image, records, stats
}

var windowTags = []string{"short", "2047+1", "repeat", "edit", "short_return"}

func reportWindowProfile(paths []string) {
	fmt.Println("image request phase count mean_s attention_s outside_s attention_pct arm_Hz end_Hz idle_Hz temp_mC")
	for _, path := range paths {
		id, _, rows := readWindow(path)
		for i, r := range rows {
			for _, phase := range []string{"first", "decode"} {
				n := int64(1)
				if phase == "decode" {
					n = r["tokens"] - 1
				}
				if n == 0 {
					continue
				}
				elapsed := float64(r[phase+"_us"]) / 1e6 / float64(n)
				attention := float64(r[phase+"_attention"]) / 1e6 / float64(n)
				fmt.Printf("%s %s %s %d %.6f %.6f %.6f %.3f %d %d %d %d\n",
					id, windowTags[i], phase, n, elapsed, attention, elapsed-attention, 100*attention/elapsed,
					r["run_arm"], r["end_arm"], r["idle_arm"], r.get("temp_mc"))
			}
		}
	}
}

func reportWindow(old, fast string) {
	ref, a, x := readWindow(old)
	img, b, y := readWindow(fast)
	check(ref != img && slices.Equal(a, b), "same build or different requests, scores or text")
	fmt.Printf("Pi Y %s -> %s. Matched inputs, prefix reuse, 21 predictions (selected and runner-up IDs and score bits), text and 2047+2 rejection. Separate boots, one sequence per image.\n", ref, img)
	fmt.Println("request first_old_s first_new_s first_x following decode_old_s decode_new_s old_tok_s new_tok_s decode_x")
	for i, tag := range windowTags {
		first, now := float64(x[i]["first_us"])/1e6, float64(y[i]["first_us"])/1e6
		n := x[i]["tokens"] - 1
		fmt.Printf("%s %.6f %.6f %.5f %d", tag, first, now, first/now, n)
		if n == 0 {
			fmt.Println(" - - - - -")
			continue
		}
		prev, next := float64(x[i]["decode_us"])/1e6, float64(y[i]["decode_us"])/1e6
		fmt.Printf(" %.6f %.6f %.6f %.6f %.5f\n", prev, next, float64(n)/prev, float64(n)/next, prev/next)
	}
}
