package boot

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func TestResumeDownload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "first.gguf")
	if err := q4.WriteNew(path+".partial", []byte("abc")); err != nil {
		t.Fatal(err)
	}
	want := q4.Digest([]byte("abcdef"))
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Range") != "bytes=3-" || req.Header.Get("Accept-Encoding") != "identity" {
			t.Fatalf("bad request %v", req.Header)
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {"bytes 3-5/6"}}, ContentLength: 3, Body: io.NopCloser(strings.NewReader("def"))}, nil
	})}
	if err := download(context.Background(), client, path, source+"test", 6, want, ^uint64(0)); err == nil || !strings.Contains(err.Error(), "insufficient space") {
		t.Fatal("missing Cache free space guard", err)
	}
	if err := download(context.Background(), client, path, source+"test", 6, want, 0); err != nil {
		t.Fatal(err)
	}
	if err := unchanged(path, want); err != nil {
		t.Fatal(err)
	}
	if err := q4.WriteNew(path+".partial", []byte("123456")); err != nil {
		t.Fatal(err)
	}
	if err := download(context.Background(), client, path, source+"test", 6, q4.Digest([]byte("123456")), 0); err == nil {
		t.Fatal("replaced a complete file")
	}
	if err := unchanged(path, want); err != nil {
		t.Fatal(err)
	}
}
func TestDownloadRange(t *testing.T) {
	for _, v := range []struct {
		start    int64
		status   int
		cr, body string
		ok       bool
	}{
		{0, 200, "", "abcdef", true}, {0, 200, "", "abc", false}, {0, 200, "", "abcdefg", false},
		{3, 206, "bytes 3-5/6", "def", true}, {3, 206, "bytes 3-5/9", "def", false},
		{3, 200, "", "abcdef", false}, {3, 403, "", "", false}, {3, 206, "bytes 3-5/6", "defg", false},
	} {
		client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: v.status, Header: http.Header{"Content-Range": {v.cr}}, ContentLength: -1, Body: io.NopCloser(strings.NewReader(v.body))}, nil
		})}
		var b bytes.Buffer
		err := receive(context.Background(), client, source+"test", &b, v.start, 6)
		if (err == nil) != v.ok || b.Len() > int(6-v.start) {
			t.Errorf("%+v: n=%d, %v", v, b.Len(), err)
		}
	}
}
func status(n int) string {
	return fmt.Sprintf("Q4 STATUS 1 1 %d %d %d %d 1 0", n, q4.Pages, min(n*q4.PageSize, q4.ModelSize), q4.ModelSize)
}
func TestReceipts(t *testing.T) {
	var log strings.Builder
	fmt.Fprintln(&log, status(0))
	for n := range q4.Pages {
		fmt.Fprintln(&log, "Q4 SEND", n, length(n))
		for at := 0; at < length(n); at += q4.FrameSize {
			fmt.Fprintln(&log, "Q4 RECEIVED", n*q4.PageSize+min(at+q4.FrameSize, length(n)))
		}
		if n == 7 {
			fmt.Fprintln(&log, status(8)) // STORED response lost, RAM cursor confirmed
		} else {
			fmt.Fprintln(&log, "Q4 STORED", n, n*q4.PageSize+length(n))
		}
	}
	fmt.Fprintln(&log, status(q4.Pages))
	txt := log.String()
	dir := t.TempDir()
	for i, s := range []string{txt,
		strings.Replace(txt, "Q4 RECEIVED 4194304", "Q4 RECEIVED 4194305", 1),
		strings.Replace(txt, "Q4 STORED 0 67108864", "ERROR Q4 checksum", 1),
		strings.Replace(txt, "Q4 SEND 0", "Q4 SEND 1", 1),
		strings.Replace(txt, status(8), status(9), 1),
		strings.TrimSuffix(txt, status(q4.Pages)+"\n"),
		status(q4.Pages) + "\n",
	} {
		path := filepath.Join(dir, fmt.Sprint(i))
		if err := q4.WriteNew(path, []byte(s)); err != nil {
			t.Fatal(err)
		}
		if err := Receipt([]string{path}, io.Discard); (err == nil) != (i == 0) {
			t.Errorf("receipt %d: %v", i, err)
		}
	}
}
func TestRetransmitFinalPage(t *testing.T) {
	n := q4.Pages - 1
	size := length(n)
	var opens, reads int
	board := &q4.Board{Open: func(context.Context, time.Duration) (*q4.Channel, error) {
		opens++
		attempt := opens
		return connection(t, func(c net.Conn) error {
			r := bufio.NewReader(c)
			run := func(cmd, reply string) error {
				line, err := r.ReadString('\n')
				if err != nil {
					return err
				}
				if line != cmd+"\n" {
					return fmt.Errorf("expected %s, received %q", cmd, line)
				}
				_, err = fmt.Fprintln(c, reply)
				return err
			}
			if _, err := fmt.Fprintln(c, "READY pillm-nuc/1"); err != nil {
				return err
			}
			for _, pair := range [][2]string{
				{"PING", "PONG"}, {"CAPS", "RAM 1"}, {"VSTATE", q4.State}, {"Q4 STATUS", status(n)}, {"Q4 CHECK", "Q4 CHECK 80 1"}, {"VSTATE", q4.State}, {"Q4 STATUS", status(n)},
				{"Q4 MEMORY", fmt.Sprintf("Q4 MEMORY %d %d 0 4096 4096", n, n*q4.PageSize)},
				{fmt.Sprint("Q4 PUT ", n), fmt.Sprint("Q4 SEND ", n, " ", size)},
			} {
				if err := run(pair[0], pair[1]); err != nil {
					return err
				}
			}
			for at := 0; at < size; at += q4.FrameSize {
				k := min(size-at, q4.FrameSize)
				if _, err := io.CopyN(io.Discard, r, int64(k)); err != nil {
					return err
				}
				if attempt == 1 {
					return nil
				}
				if _, err := fmt.Fprintln(c, "Q4 RECEIVED", n*q4.PageSize+at+k); err != nil {
					return err
				}
			}
			if _, err := fmt.Fprintln(c, "Q4 STORED", n, q4.ModelSize); err != nil {
				return err
			}
			for _, pair := range [][2]string{
				{"VSTATE", q4.State}, {"Q4 STATUS", status(q4.Pages)}, {"Q4 MEMORY", "Q4 MEMORY 491 32897839104 0 4096 4096"}, {"DETACH", "DETACHED"},
			} {
				if err := run(pair[0], pair[1]); err != nil {
					return err
				}
			}
			return noMore(r)
		}), nil
	}}
	read := func(index int, b []byte) ([]byte, error) {
		reads++
		if index != n {
			return nil, fmt.Errorf("unexpected page %d", index)
		}
		return b[:size], nil
	}
	if err := transferPages(context.Background(), board, read, io.Discard); err != nil {
		t.Fatal(err)
	}
	if opens != 2 || reads != 2 {
		t.Fatalf("opens=%d reads=%d", opens, reads)
	}
}
func TestDigestTableAndCatalogue(t *testing.T) {
	m, err := manifest("../../..")
	if err != nil || len(m) != q4.Pages*32 || length(0) != q4.PageSize || length(-1) != 0 || length(q4.Pages) != 0 || length(q4.Pages-1) != q4.ModelSize-(q4.Pages-1)*q4.PageSize {
		t.Fatal("bad page table", err)
	}
	for _, in := range [][]byte{nil, []byte("GGUF"), []byte("GGUF\x03\x00\x00\x00"), bytes.Repeat([]byte{255}, 32)} {
		if _, err := tensors(in, uint64(len(in))); err == nil {
			t.Fatal("accepted truncated GGUF")
		}
	}
	c := catalogue{}
	a := tensor{name: "blk.31.x", dims: [3]uint64{2048, 512, 1}, kind: 8}
	if err := c.add(a, 1024); err != nil {
		t.Fatal(err)
	}
	if err := c.add(a, 2048); err == nil {
		t.Fatal("double assignment")
	}
	a.name = "blk.32.x"
	a.kind = 12
	if err := c.add(a, 2048); err == nil {
		t.Fatal("inconsistent matrix")
	}
	if !bytes.Contains(c.source(), []byte(`"x" => (Kind::Q8, 2048, 512, 1`)) {
		t.Fatal("inconsistent catalogue")
	}
	if _, err := os.Stat("../../../nuc/src/qwen4/catalogue.rs"); err != nil {
		t.Fatal(err)
	}
}
