package main

import (
	"bufio"
	"bytes"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"testing"
	"unsafe"
)

func TestPTY(t *testing.T) {
	master, e := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer unix.Close(master)
	for _, req := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if e = unix.IoctlSetInt(master, req, 0); e != nil {
			t.Fatal(e)
		}
	}
	var name [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(master), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		t.Fatal(errno)
	}
	path := unix.ByteSliceToString(name[:])
	e = withPort(path, func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReader(rw)}
		// Keep the slave open throughout the exchange.
		result := make(chan error, 1)
		var out bytes.Buffer
		go func() {
			mode, err := d.command("", "本:持ち主", []string{"本:持ち主:太郎"})
			if err == nil {
				err = d.stream(mode, &out)
			}
			result <- err
		}()
		peer := serial(master)
		for _, s := range []struct{ req, reply string }{
			{"!", "Pi-LLM ready kin-v1 ja-wm4k seed42\r\n"},
			{":00a00300f01500f00a\n", "pi-llm / ja-wm4k kin-v1\r\n太郎\r\n[done]\r\n"},
		} {
			b := make([]byte, len(s.req))
			if _, err := io.ReadFull(peer, b); err != nil {
				return err
			}
			if string(b) != s.req {
				return fmt.Errorf("got %q", b)
			}
			if _, err := peer.Write([]byte(s.reply)); err != nil {
				return err
			}
		}
		if err := <-result; err != nil {
			return err
		}
		if out.String() != "pi-llm / ja-wm4k kin-v1\r\n太郎\r\n[done]\r\n" {
			return fmt.Errorf("wrong response %q", out.String())
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
}
