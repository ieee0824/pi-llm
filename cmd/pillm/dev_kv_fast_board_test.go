package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"testing"
)

// Only operate on an already activated, matching RAM image. This test
// has no firmware upload, SD write or model transfer command.
func TestDevKVFastBoard(t *testing.T) {
	mode := os.Getenv("SARA_KV_FAST_BOARD")
	variant, err := kvStudyVariant(mode)
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "":
		t.Skip("requires an explicitly activated Pi Zero W benchmark image")
	case "check", "stages":
	case "dev", "smoke":
		if variant == "bench" {
			t.Fatal("select a restored trial with SARA_KV_VARIANT")
		}
	case "triple", "triple-smoke":
		variant = "triple/run"
	case "pair", "pair-smoke":
		variant = "pair"
	case "pi-kernel":
		variant = "pi"
	default:
		t.Fatal("unknown board benchmark")
	}
	withCheckedKVBoard(t, "build/sarashina/k8v7-fast/"+variant+"/boot/kernel.img", func(d *device) {
		switch variant {
		case "pi":
			// Exercise the actual deployable kernel with precisely the same
			// requests as the original 2,048-token hardware test.
			checkKVWindow(t, d, "Y", os.Stdout)
		case "pair", "triple/run":
			testKVFastSequence(t, d, mode, "Y", nil)
		default:
			readKVFastBench(t, d, mode)
		}
	})
}

func withCheckedKVBoard(t *testing.T, path string, run func(*device)) {
	t.Helper()
	root(t)
	k, err := openDevImage(path)
	if err != nil {
		t.Fatal(err)
	}
	if k.layout != "q4x16" || k.model != (devID{saraBytes, 0x96b9bf49}) {
		t.Fatal("unexpected local image")
	}
	err = withPiPort(os.Getenv("SARA_KV_FAST_PORT"), func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReaderSize(rw, 16384)}
		verify := func(before bool) error {
			v, err := d.devWait(os.Stdout)
			if err != nil {
				return err
			}
			v.print(os.Stdout)
			if v.source != "ram" || v.phase != "idle" || !v.valid || v.model != k.model ||
				v.window != saraKV2048 || !v.prefix || !v.stream || v.image != k.id.crc {
				return fmt.Errorf("expected the idle K8V7 RAM image %08x", k.id.crc)
			}
			c, err := d.devCapabilities(v)
			if err != nil {
				return err
			}
			if !devWarmPacked(v, c, k) || c.mode != "Y" || c.digest != 0xe6d9b407 {
				return fmt.Errorf("expected packed Y with original weights")
			}
			if !c.checked && before {
				if err = d.saraDiagnostic(false, io.Discard); err != nil {
					return err
				}
				c, err = d.devCapabilities(v)
				if err != nil {
					return err
				}
			}
			c.print(os.Stdout)
			if !c.checked || !devWarmPacked(v, c, k) || c.mode != "Y" || c.digest != 0xe6d9b407 {
				return fmt.Errorf("GPU or packed model verification failed")
			}
			if before {
				fmt.Printf("BOARD ready image=%08x model=%08x layout=%s mode=%s crc=%08x\n", v.image, v.model.crc, c.layout, c.mode, c.digest)
			}
			return nil
		}
		if err := verify(true); err != nil {
			return err
		}
		run(&d)
		return verify(false)
	})
	if err != nil {
		t.Fatal(err)
	}
}
