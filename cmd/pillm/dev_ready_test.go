package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDevPollDelay(t *testing.T) {
	for _, v := range []struct{ delay, age, want int }{
		{-1, 0, 500}, {0, 0, 500}, {49, 0, 500}, {50, 0, 50},
		{100, 3999, 100}, {50, 4000, 500}, {100, 4001, 500},
		{500, 0, 500}, {1000, 0, 500},
	} {
		got := devPollDelay(time.Duration(v.delay)*time.Millisecond, time.Duration(v.age)*time.Millisecond)
		if got != time.Duration(v.want)*time.Millisecond {
			t.Fatal(v, got)
		}
	}
}

func TestDevWarmPacked(t *testing.T) {
	k := devImage{model: devID{1234, 5678}, packed: true, layout: "q4x16"}
	c := devCapabilities{layout: k.layout}
	v := devInfo{valid: true, source: "ram", phase: "idle", model: k.model}
	if !devWarmPacked(v, c, k) {
		t.Fatal("missing warm path")
	}
	for _, change := range []func(*devInfo, *devCapabilities, *devImage){
		func(v *devInfo, _ *devCapabilities, _ *devImage) { v.valid = false },
		func(v *devInfo, _ *devCapabilities, _ *devImage) { v.source = "sd" },
		func(v *devInfo, _ *devCapabilities, _ *devImage) { v.phase = "kernel" },
		func(v *devInfo, _ *devCapabilities, _ *devImage) { v.model.crc++ },
		func(_ *devInfo, c *devCapabilities, _ *devImage) { c.layout = "sfm2" },
		func(_ *devInfo, _ *devCapabilities, k *devImage) { k.packed = false },
	} {
		a, b, r := v, c, k
		change(&a, &b, &r)
		if devWarmPacked(a, b, r) {
			t.Fatal("unexpected fast retry", a, b, r)
		}
	}
}

type devReadyMeter struct {
	io.ReadWriter
	activated time.Time
	pings     int
}

func (m *devReadyMeter) Write(p []byte) (int, error) {
	if bytes.HasPrefix(p, []byte(":dev run ")) {
		m.activated = time.Now()
		m.pings = 0
	} else if !m.activated.IsZero() && len(p) == 1 && p[0] == '!' {
		m.pings++
	}
	return m.ReadWriter.Write(p)
}

// Explicit board experiment only. The image must be the one already
// running in RAM. Never sends a model and never accesses the card.
func TestDevReadyBoard(t *testing.T) {
	if os.Getenv("SARA_DEV_READY_BOARD") != "1" {
		t.Skip("requires an already verified Y in RAM")
	}
	k, err := openDevImage(os.Getenv("SARA_DEV_READY_IMAGE"))
	if err != nil {
		t.Fatal(err)
	}
	if k.layout != "q4x16" || k.model != (devID{saraBytes, 0x96b9bf49}) {
		t.Fatal("unexpected image or model")
	}
	err = withPiPort("", func(rw io.ReadWriter) error {
		m := &devReadyMeter{ReadWriter: rw}
		d := device{m, bufio.NewReaderSize(m, 16384)}
		status := func(checked bool) (devCapabilities, error) {
			v, e := d.devWait(io.Discard)
			if e != nil {
				return devCapabilities{}, e
			}
			if !v.prefix || v.image != k.id.crc {
				return devCapabilities{}, fmt.Errorf("unexpected firmware %+v", v)
			}
			c, e := d.devCapabilities(v)
			if e != nil {
				return c, e
			}
			if !devWarmPacked(v, c, k) || c.mode != "Y" || c.checked != checked || c.digest != 0xe6d9b407 || c.packUS != 0 {
				return c, fmt.Errorf("unexpected state %+v %+v", v, c)
			}
			return c, nil
		}
		if _, e := status(true); e != nil {
			return e
		}
		fmt.Println("COLUMNS trial condition interval_us update_us activation_us pings verify_us")
		for i, label := range "ABCBCACABCBA" {
			delay := []time.Duration{500, 100, 50}[label-'A'] * time.Millisecond
			var trace bytes.Buffer
			m.activated = time.Time{}
			start := time.Now()
			e := d.devRunInterval(&trace, k, "", false, delay)
			end := time.Now()
			fmt.Print(trace.String())
			if e != nil {
				return e
			}
			activated, pings := m.activated, m.pings
			if activated.IsZero() || pings < 1 || !strings.Contains(trace.String(), "model reused, 0 bytes sent") {
				return fmt.Errorf("invalid sample")
			}
			c, e := status(false)
			if e != nil {
				return e
			}
			fmt.Printf("MEASURE %d %c %d %d %d %d %d\n", i+1, label, delay.Microseconds(), end.Sub(start).Microseconds(), end.Sub(activated).Microseconds(), pings, c.verifyUS)
		}
		if e := d.saraDiagnostic(true, os.Stdout); e != nil {
			return e
		}
		if e := d.saraDiagnostic(false, os.Stdout); e != nil {
			return e
		}
		if _, e := status(true); e != nil {
			return e
		}
		r := prefixRequest(t, &d, "Y", 6, "", "日本の首都はどこですか。")
		fmt.Print(r.raw)
		r.clocks(t)
		if len(r.ids) != 6 || r.text != "日本の首都は東京です。" {
			return fmt.Errorf("unexpected prediction")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
