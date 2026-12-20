package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type metrics struct {
	N      int     `json:"n"`
	Mean   float64 `json:"mean_ms"`
	Median float64 `json:"median_ms"`
	P95    float64 `json:"p95_ms"`
	Max    float64 `json:"max_ms"`
	QPS    float64 `json:"qps"`
}

func measure(v []float64) metrics {
	sort.Float64s(v)
	n := len(v)
	var mean float64
	for _, x := range v {
		mean += x
	}
	mean /= float64(n)
	return metrics{n, mean, (v[n/2] + v[(n-1)/2]) / 2, v[(95*n+99)/100-1], v[n-1], 1000 / mean}
}
func kinBench(d *device) error { return runBench(d, "build/kinpi") }
func runBench(d *device, dirRoot string) error {
	rows, e := cases()
	if e != nil {
		return e
	}
	ping, e := d.exchange("!")
	if e != nil {
		return e
	}
	if ping != "Pi-LLM ready kin-v1 ja-wm4k seed42\r\n" {
		return fmt.Errorf("unexpected device %q", ping)
	}
	if e = os.MkdirAll(dirRoot, 0755); e != nil {
		return e
	}
	dir, e := os.MkdirTemp(dirRoot, "usb-"+time.Now().Format("20060102-150405-"))
	if e != nil {
		return e
	}
	fmt.Println(dir)
	f, e := os.Create(dir + "/measurements.csv")
	if e != nil {
		return e
	}
	defer f.Close()
	csvw := csv.NewWriter(f)
	defer csvw.Flush()
	if e = csvw.Write(strings.Fields("phase index task hops bytes_out expected answer ms")); e != nil {
		return e
	}
	results := map[string]any{"device": strings.TrimSpace(ping)}
	sample, e := kinPrompt([]string{"鍵:持ち主:花子", "鍵:持ち主:翔", "翔:親:太郎", "太郎:場所:台所", "花子:親:葵", "葵:場所:玄関"}, "鍵:持ち主:親:場所")
	if e != nil {
		return e
	}
	for _, phase := range []string{"ping", "short", "first", "repeat"} {
		count := len(rows)
		if phase == "ping" {
			count = 50
		} else if phase == "short" {
			count = 101
		}
		var times []float64
		per := map[string][]float64{}
		correct := 0
		for i := range count {
			req, expected, task, hops := "!", strings.TrimSpace(ping), "", 0
			if phase == "short" {
				req, expected, task, hops = sample, "台所", "鍵の持ち主の親の場所", 3
			} else if phase != "ping" {
				r := rows[i]
				req, e = kinFrame(r.Facts, r.Question)
				if e != nil {
					return e
				}
				expected, task, hops = r.Answer, r.Task, len(r.Question)-1
			}
			start := time.Now()
			reply, e := d.exchange(req)
			ms := float64(time.Since(start)) / 1e6
			if e != nil {
				return e
			}
			answer := strings.TrimSpace(reply)
			if phase != "ping" {
				parts := strings.Split(answer, "\r\n")
				if len(parts) != 3 || parts[0] != "pi-llm / ja-wm4k kin-v1" || parts[2] != "[done]" {
					return fmt.Errorf("invalid reply %q", reply)
				}
				answer = parts[1]
			}
			if e = csvw.Write([]string{phase, strconv.Itoa(i), task, strconv.Itoa(hops), strconv.Itoa(len(req)), expected, answer, fmt.Sprint(ms)}); e != nil {
				return e
			}
			if answer == expected {
				correct++
			} else if phase == "ping" || phase == "short" {
				return fmt.Errorf("unexpected answer: %s", answer)
			}
			times = append(times, ms)
			per[task] = append(per[task], ms)
		}
		csvw.Flush()
		if e = csvw.Error(); e != nil {
			return e
		}
		switch phase {
		case "short":
			results["first_short_ms"] = times[0]
			results["repeat_short"] = measure(times[1:])
		case "ping":
			results["ping"] = measure(times)
		default:
			byTask := map[string]metrics{}
			for k, t := range per {
				byTask[k] = measure(t)
			}
			results[phase] = struct {
				metrics
				Correct int                `json:"correct"`
				Per     map[string]metrics `json:"per_task"`
			}{measure(times), correct, byTask}
		}
		fmt.Printf("%s %d/%d %.3f ms\n", phase, correct, count, measure(times).Mean)
		data, e := json.MarshalIndent(results, "", "  ")
		if e != nil {
			return e
		}
		if e = os.WriteFile(dir+"/summary.json", data, 0644); e != nil {
			return e
		}
	}
	return nil
}

func benchTimes(data string) ([4]int, error) {
	var times [4]int
	lines := strings.Split(data, "\r\n")
	if len(lines) != 7 || lines[0] != "pi-llm / bench-v1" || lines[5] != "[done]" || lines[6] != "" {
		return times, fmt.Errorf("invalid bench")
	}
	for i, s := range lines[1:5] {
		var mode, flags, us, errors int
		_, e := fmt.Sscanf(s, "mode %x %x %x %x", &mode, &flags, &us, &errors)
		mask := 0
		if i >= 2 {
			mask = 0x1005
		}
		if e != nil || mode != i || flags&0x1005 != mask || errors != 0 || us <= 0 {
			return times, fmt.Errorf("invalid mode: %s", s)
		}
		times[i] = us
	}
	return times, nil
}
func armBench(d *device) error {
	ping, e := d.exchange("!")
	if e != nil {
		return e
	}
	if !strings.Contains(ping, " ja-wm bench-v1") {
		return fmt.Errorf("bench-v1 required")
	}
	var samples [4][]float64
	for i := range 3 {
		data, e := d.exchange("B")
		if e != nil {
			return e
		}
		row, e := benchTimes(data)
		if e != nil {
			return e
		}
		fmt.Printf("run %d, 48 tokens, us %v\n", i+1, row)
		for j, v := range row {
			samples[j] = append(samples[j], float64(v))
		}
	}
	base := measure(samples[0]).Median
	for i, name := range []string{"baseline", "dual", "cache", "cache+dual"} {
		us := measure(samples[i]).Median
		fmt.Printf("%-12s %.2f tok/s %.2fx\n", name, 48e6/us, base/us)
	}
	total, elapsed := 0, 0.0
	for _, p := range []string{"ある日、黒猫は", "昔々、あるところに、宇宙飛行士がいました。ある日、"} {
		req, e := promptFrame("wm", p)
		if e != nil {
			return e
		}
		start := time.Now()
		if _, e = io.WriteString(d, req); e != nil {
			return e
		}
		prefix := "pi-llm / ja-wm\r\n" + p
		b := make([]byte, len(prefix))
		if _, e = io.ReadFull(d.reader, b); e != nil {
			return e
		}
		if string(b) != prefix {
			return fmt.Errorf("unexpected benchmark reply")
		}
		var text strings.Builder
		var first, last time.Time
		n := 0
		for {
			c, _, e := d.reader.ReadRune()
			if e != nil {
				return e
			}
			if c == '\r' {
				break
			}
			last = time.Now()
			if n == 0 {
				first = last
			}
			n++
			text.WriteRune(c)
			if n > 512 {
				return fmt.Errorf("response too long")
			}
		}
		end, e := d.reader.ReadString('\n')
		if e != nil {
			return e
		}
		done, e := d.reader.ReadString('\n')
		if e != nil {
			return e
		}
		if end != "\n" || done != "[done]\r\n" || n < 2 {
			return fmt.Errorf("incomplete output")
		}
		dt := last.Sub(first).Seconds()
		total += n - 1
		elapsed += dt
		fmt.Printf("%s%s\nUSB %d new characters, first %.3fs, %.2f tok/s\n", p, text.String(), n, first.Sub(start).Seconds(), float64(n-1)/dt)
	}
	fmt.Printf("USB combined %.2f tok/s\n", float64(total)/elapsed)
	return nil
}
