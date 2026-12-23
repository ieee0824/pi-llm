package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

func testPTYPair(t *testing.T) (int, string) {
	t.Helper()
	master, path, _ := testPTYWithHangup(t)
	return master, path
}

func testPTYWithHangup(t *testing.T) (int, string, func()) {
	t.Helper()
	master, e := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if e != nil {
		t.Fatal(e)
	}
	hangup := sync.OnceFunc(func() { unix.Close(master) })
	t.Cleanup(hangup)
	for _, req := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if e = unix.IoctlSetInt(master, req, 0); e != nil {
			t.Fatal(e)
		}
	}
	var name [128]byte
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(master), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); errno != 0 {
		t.Fatal(errno)
	}
	return master, unix.ByteSliceToString(name[:]), hangup
}

func TestChatPTYHangup(t *testing.T) {
	_, first, hangup := testPTYWithHangup(t)
	peer, next := testPTYPair(t)
	var out bytes.Buffer
	count := 0
	open := func(run func(*device) error) error {
		count++
		if count > 2 {
			t.Fatalf("opened %d ports", count)
		}
		path := first
		if count == 2 {
			path = next
		}
		return withPort(path, func(rw io.ReadWriter) error {
			d := &device{rw, bufio.NewReader(rw)}
			if count == 1 {
				hangup()
				return run(d)
			}
			// Stage the second device's reply after setting raw mode.
			const ready = "Pi-LLM ready sara-dev3 ready 96b9bf49\n" + devTestInfo + "\nDEV caps H 1 1c000000 sfm2\n"
			if _, err := serial(peer).Write([]byte(ready + fmt.Sprintf(devTestCatResponse, "H"))); err != nil {
				return err
			}
			if err := run(d); err != nil {
				return err
			}
			const want = "!:dev info\n:dev caps\n:H1 猫\n"
			var got [len(want)]byte
			if _, err := io.ReadFull(serial(peer), got[:]); err != nil || string(got[:]) != want {
				t.Fatalf("next connection: got %q (%v)", got[:], err)
			}
			return nil
		})
	}
	input := strings.NewReader("/length 1\n犬\n猫\n/quit\n")
	err := devTalk([]string{"chat", "--keep-open"}, input, &out, reconnectChat(open, &out))
	if err != nil || count != 2 || !strings.Contains(out.String(), "猫\nfirst") {
		t.Fatalf("after PTY hangup: opens=%d err=%v output=%q", count, err, out.String())
	}
}

func TestPTYDeadline(t *testing.T) {
	master, path := testPTYPair(t)
	if err := withPort(path, func(rw io.ReadWriter) error {
		p := serial(master)
		if n, err := p.Read(nil); n != 0 || err != nil {
			t.Fatalf("zero length read: %d, %v", n, err)
		}
		deadline := time.Now().Add(15 * time.Millisecond)
		if err := p.waitUntil(unix.POLLIN, deadline); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("silent PTY: %v", err)
		}
		if _, err := rw.Write([]byte("x")); err != nil {
			return err
		}
		if err := p.waitUntil(unix.POLLIN, time.Now().Add(-time.Millisecond)); !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("expired wait on readable PTY: %v", err)
		}
		return p.waitUntil(unix.POLLIN, time.Now().Add(time.Second))
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPTY(t *testing.T) {
	master, path := testPTYPair(t)
	e := withPort(path, func(rw io.ReadWriter) error {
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
