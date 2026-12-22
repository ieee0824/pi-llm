// Exploratory diagnostic only. Compare self-test kernel times at fixed row,
// batch and group sizes. These are not layer times from the inference runs.
package main

import (
	"fmt"
	"os"
	"strings"
)

type probe struct {
	frame, n, m, k, g, us int
}

func (p probe) ns() float64 {
	return float64(p.us) * 1000 / float64(p.m*p.n*p.k)
}

func main() {
	if len(os.Args) != 2 {
		panic("usage: tiles TRANSCRIPT")
	}
	raw, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	var checks []probe
	passed := false
	for _, s := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(s, "PASS cases=28 values=33408 ") {
			passed = true
			break
		}
		if !strings.HasPrefix(s, "CHECK ") {
			continue
		}
		var p probe
		n, err := fmt.Sscanf(s, "CHECK frame=%d n=%d m=%d k=%d g=%d gpu_us=%d", &p.frame, &p.n, &p.m, &p.k, &p.g, &p.us)
		if err != nil || n != 6 || min(p.n, p.m, p.k, p.g, p.us) <= 0 {
			panic(s)
		}
		checks = append(checks, p)
	}
	if !passed || len(checks) != 28 {
		panic("incomplete self-test")
	}
	fmt.Println("rows,batch,group,frame_1280,frame_4096,us_1280,us_4096,ns_per_mac_1280,ns_per_mac_4096,ratio_4096_to_1280")
	for _, a := range checks {
		if a.k != 1280 {
			continue
		}
		for _, b := range checks {
			if b.k == 4096 && a.m == b.m && a.n == b.n && a.g == b.g {
				fmt.Printf("%d,%d,%d,%d,%d,%d,%d,%.6f,%.6f,%.6f\n", a.m, a.n, a.g, a.frame, b.frame, a.us, b.us, a.ns(), b.ns(), b.ns()/a.ns())
			}
		}
	}
}
