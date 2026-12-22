//go:build ignore

// Sample the *host log*, never the serial port. Start before request 3.
// The timestamps include device output, USB, tee and host scheduling delays.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	start := time.Now()
	var base time.Time
	seen := 0
	for time.Since(start) < 12*time.Minute {
		data, e := os.ReadFile(os.Args[1])
		if e != nil {
			panic(e)
		}
		now := time.Now()
		lines := strings.Split(string(data), "\n")
		for ; seen < len(lines)-1; seen++ {
			s := lines[seen]
			if strings.HasPrefix(s, "REQUEST 3 ") {
				if now.Equal(start) || now.Sub(start) < time.Millisecond {
					panic("request 3 already started")
				}
				base = now
				fmt.Println("host_us,event,a,b")
			}
			if base.IsZero() {
				continue
			}
			f := strings.Fields(s)
			if len(f) >= 3 && (f[0] == "LAYER" || f[0] == "TOKEN") {
				fmt.Printf("%d,%s,%s,%s\n", now.Sub(base).Microseconds(), f[0], f[1], f[2])
			}
			if strings.HasPrefix(s, "OVERALL ") {
				return
			}
			if strings.HasPrefix(s, "ERROR ") {
				panic(s)
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	panic("timeout")
}
