package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// Explicit hardware test. Interrupt the current stream on the same port
// after a known prefix and three generated characters, then reuse the Pi.
func TestW2BoostInterrupt(t *testing.T) {
	if os.Getenv("PIXEL_BOOST_DEVICE_TEST") != "1" {
		t.Skip("requires a connected New-42 with PIXEL_BOOST=1")
	}
	t.Chdir("../..")
	usb, err := exec.Command("/usr/sbin/ioreg", "-a", "-l", "-r", "-n", "Pi-LLM").Output()
	if err != nil {
		t.Fatal(err)
	}
	port, err := portFrom(usb)
	if err != nil {
		t.Fatal(err)
	}
	err = withPiPort(port, func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReaderSize(rw, 16384)}
		if s, e := d.exchange("!"); e != nil || s != w2Ready {
			return fmt.Errorf("expected New-42, got %q (%v)", s, e)
		}
		for _, cpu := range []bool{false, true} {
			request, e := d.commandLength("prompt", "", []string{"雨の降る夜"}, 64)
			if e != nil {
				return e
			}
			if cpu {
				request = ":9001" + request[1:]
			}
			if _, e := io.WriteString(rw, request); e != nil {
				return e
			}
			const start = "pi-llm / pixel-a\r\n雨の降る夜の降り"
			got := make([]byte, len(start))
			if _, e := io.ReadFull(d.reader, got); e != nil || string(got) != start {
				return fmt.Errorf("unexpected start %q (%v)", got, e)
			}
			s, e := d.exchange("G")
			if e != nil || !strings.HasPrefix(s, "pi-llm / qpu\r\n") {
				return fmt.Errorf("interrupt %q (%v)", s, e)
			}
			t.Logf("cpu=%v\n%s", cpu, s)
			v := make(map[string]int)
			for _, item := range strings.Fields(s) {
				if k, str, ok := strings.Cut(item, "="); ok {
					if n, e := strconv.Atoi(str); e == nil {
						v[k] = n
					}
				}
			}
			for key, mhz := range map[string]int{"arm": 700, "core": 250, "v3d": 250, "run_arm": 1000, "end_arm": 1000} {
				if n := v[key]; n < mhz*980000 || n > mhz*1020000 {
					return fmt.Errorf("unexpected %s=%d", key, n)
				}
			}
			for _, key := range []string{"boost_error", "timeout", "error", "retries"} {
				if n, ok := v[key]; !ok || n != 0 {
					return fmt.Errorf("invalid %s", key)
				}
			}
			if n, ok := v["calls"]; !ok || cpu && n != 0 || !cpu && (n < 1 || n >= 1424) {
				return fmt.Errorf("unexpected GPU count %d", n)
			}
			next, e := d.commandLength("prompt", "", []string{"雨の降る夜"}, 16)
			if e != nil {
				return e
			}
			reply, e := d.exchange(next)
			if e != nil || !strings.HasPrefix(reply, "pi-llm / pixel-a\r\n雨の降る夜の降りている夜の降りている。その\r\n[stats tokens=16 us=") {
				return fmt.Errorf("recovery %q (%v)", reply, e)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
