package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Wait for one physical power cycle. The first command checks the USB
// descriptor via pillm auto-detection and verifies the W2 capability line.
func (d *device) reconnect() error {
	deadline := time.Now().Add(20 * time.Minute)
	gone := false
	for time.Now().Before(deadline) {
		matches, err := filepath.Glob("/dev/cu.usbmodemPILLM1*")
		if err != nil {
			return err
		}
		if len(matches) > 1 {
			return fmt.Errorf("ambiguous Pi Zero ports")
		}
		if len(matches) == 0 && !gone {
			gone = true
			fmt.Fprintln(os.Stderr, "USB detached", time.Now().Format(time.RFC3339Nano))
		} else if gone && len(matches) == 1 {
			d.start = time.Now()
			fmt.Fprintln(os.Stderr, "USB attached", d.start.Format(time.RFC3339Nano))
			time.Sleep(500 * time.Millisecond)
			if e := d.ping(); e != nil {
				return e
			}
			d.port = matches[0]
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("USB reconnect timeout")
}
func (d *device) cold() error {
	if e := d.reconnect(); e != nil {
		return e
	}
	for i, sec := range []int{6, 16, 28, 40, 48, 53, 59, 66, 74, 84, 97} {
		time.Sleep(time.Until(d.start.Add(time.Duration(sec) * time.Second)))
		phase := "early"
		if sec >= 53 {
			phase = "transition"
		}
		if sec >= 66 {
			phase = "steady"
		}
		if err := d.pair(phase, i%2 == 0); err != nil {
			return err
		}
	}
	return nil
}
