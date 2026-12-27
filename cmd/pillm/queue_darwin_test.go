package main

import (
	"bufio"
	"io"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

// Disconnect a real Darwin PTY after the first prompt. No new command may
// be sent after a lost answer. This never touches the physical device.
func TestQueuePTYLostAnswer(t *testing.T) {
	master, path, disconnect := testPTYWithHangup(t)
	err := withPort(path, func(rw io.ReadWriter) error {
		m := fixtureMeasurement(t, &device{rw, bufio.NewReaderSize(rw, 16384)})
		done := make(chan error, 1)
		go func() { done <- m.execute() }()
		peer := serial(master)
		for range 5 {
			for _, exchange := range [][2]string{
				{"!", "Pi-LLM ready qwen-dev3 ready be34a60c\n"},
				{":dev info\n", "DEV info ram 4ef3c76c 126b2640 be34a60c 1 idle 00000000 00000000 00000000 00000000\n"},
				{":dev caps\n", "DEV caps Y 1 1c000000 qw41\n"},
			} {
				b := make([]byte, len(exchange[0]))
				if _, e := io.ReadFull(peer, b); e != nil || string(b) != exchange[0] {
					t.Fatal(e, string(b))
				}
				if _, e := io.WriteString(peer, exchange[1]); e != nil {
					t.Fatal(e)
				}
			}
		}
		const ask = ":~Y6 31\n"
		b := make([]byte, len(ask))
		if _, e := io.ReadFull(peer, b); e != nil || string(b) != ask {
			t.Fatal(e, string(b))
		}
		disconnect()
		select {
		case e := <-done:
			if !piqueue.MustStop(e) {
				t.Fatal(e)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not stop after PTY hangup")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
