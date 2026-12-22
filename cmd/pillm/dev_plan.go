package main

import (
	"fmt"
	"io"
)

// Estimate the same spans selected by devTransfer. Partial table copies are
// impossible, whereas an SD reference can restart inside its byte range.
func devPlanReuse(spans []devSpan, start, size uint32, partial bool) (uint32, error) {
	var bytes, end uint32
	if start > size {
		return 0, fmt.Errorf("resume offset %d exceeds size %d", start, size)
	}
	for _, p := range spans {
		if p.n == 0 || p.off < end || p.off > size || p.n > size-p.off {
			return 0, fmt.Errorf("invalid transfer plan range")
		}
		end = p.off + p.n
		if p.off >= start {
			bytes += p.n
		} else if partial && end > start {
			bytes += end - start
		}
	}
	return bytes, nil
}

// The plan intentionally has no device handle. No begin, data, seed, sd or
// run command is sent. The firmware may reject an unmatched table at upload
// time, so report both the estimate and the upper bound for the kernel.
func (k devImage) preview(w io.Writer, v devInfo, startOver, need, sd bool, tables, seeds []devSpan) error {
	from, at := v.k, v.m
	if startOver {
		from, at = 0, 0
	}
	copied, err := devPlanReuse(tables, from, k.id.size, false)
	if err != nil {
		return err
	}
	source := "ram"
	var read, send uint32
	switch {
	case !need:
		if at != 0 {
			return fmt.Errorf("unexpected model resume offset")
		}
	case !startOver && v.phase == "ready":
		if at != k.model.size {
			return fmt.Errorf("incomplete staged model")
		}
		source = "staged"
	case sd:
		source = "sd"
		at, read = 0, k.model.size
	default:
		source = "usb"
		read, err = devPlanReuse(seeds, at, k.model.size, true)
		if err != nil {
			return err
		}
		send = k.model.size - at - read
		if read != 0 {
			source = "sd+usb"
		}
	}
	kernel := k.id.size - from - copied
	fmt.Fprintf(w, "plan only target_image=%08x target_model=%08x target_layout=%s resume=%t\n", k.id.crc, k.model.crc, k.layout, !startOver)
	fmt.Fprintf(w, "kernel bytes=%d resume=%d copy_estimate=%d usb_estimate=%d usb_max=%d\n", k.id.size, from, copied, kernel, k.id.size-from)
	fmt.Fprintf(w, "model bytes=%d source=%s resume=%d sd=%d usb=%d\n", k.model.size, source, at, read, send)
	fmt.Fprintf(w, "payload_usb_estimate=%d payload_usb_max=%d before_framing=true\n", kernel+send, k.id.size-from+send)
	return nil
}
