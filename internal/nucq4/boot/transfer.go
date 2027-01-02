package boot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func upload(q *q4.Channel, index int, b []byte, rejected bool) error {
	if length(index) == 0 || len(b) != length(index) {
		return errors.New("wrong Q4 page length")
	}
	if err := q.Check(fmt.Sprint("Q4 PUT ", index), fmt.Sprintf("Q4 SEND %d %d", index, len(b))); err != nil {
		return err
	}
	start := index * q4.PageSize
	for at := 0; at < len(b); at += q4.FrameSize {
		end := min(at+q4.FrameSize, len(b))
		if err := q.WriteAll(b[at:end]); err != nil {
			return err
		}
		if err := q.Expect(fmt.Sprint("Q4 RECEIVED ", start+end)); err != nil {
			return err
		}
	}
	if rejected {
		return q.Expect("ERROR Q4 checksum")
	}
	return q.Expect(fmt.Sprintf("Q4 STORED %d %d", index, start+len(b)))
}
func transfer(ctx context.Context, root, path string, out io.Writer) error {
	table, err := manifest(root)
	if err != nil {
		return err
	}
	m, err := openModel(q4.Cache, table, true)
	if err != nil {
		return err
	}
	defer m.close()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	b := q4.Board{Timeout: 90 * time.Second, Open: func(ctx context.Context, timeout time.Duration) (*q4.Channel, error) {
		q, e := q4.Accept(ctx, timeout)
		if e == nil {
			q.Log = file
		}
		return q, e
	}}
	return transferPages(ctx, &b, m.page, out)
}

type pageReader func(int, []byte) ([]byte, error)

func transferPages(ctx context.Context, b *q4.Board, read pageReader, out io.Writer) error {
	start := time.Now()
	next := 0
	// One page can have been committed if its final acknowledgement was lost.
	// A greater jump would mix two transfers from different clients.
	highest := q4.Pages
	buf := make([]byte, q4.PageSize)
	for attempt := 1; attempt <= 4; attempt++ {
		var diskErr error
		err := b.With(ctx, func(q *q4.Channel, h q4.Hello) error {
			if h.Pages < next || h.Pages > highest {
				return errors.New("unexpected change in verified RAM pages")
			}
			next, highest = h.Pages, h.Pages
			before, err := q.Memory(next)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "memory before %+v\nstarting at page %d/%d\n", before, next, q4.Pages)
			for i := next; i < q4.Pages; i++ {
				if err = ctx.Err(); err != nil {
					return err
				}
				var raw []byte
				raw, diskErr = read(i, buf)
				if diskErr != nil {
					return diskErr
				}
				highest = i + 1
				if err = upload(q, i, raw, false); err != nil {
					return err
				}
				next = i + 1
				if next%10 == 0 || next == q4.Pages || i == h.Pages {
					fmt.Fprintf(out, "stored %d/%d %d/%d bytes in %.3fs\n", next, q4.Pages, min(next*q4.PageSize, q4.ModelSize), q4.ModelSize, time.Since(start).Seconds())
				}
			}
			h.Pages = q4.Pages
			if err = q.CheckState(h, false); err != nil {
				return err
			}
			after, err := q.Memory(q4.Pages)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "memory after %+v\n", after)
			return nil
		})
		if err == nil || attempt == 4 || diskErr != nil || ctx.Err() != nil || !q4.TransportError(err) {
			return err
		}
		fmt.Fprintf(out, "disconnected at page %d, verifying resume point\n", next)
	}
	return errors.New("Q4 transfer failed")
}

type receipt struct {
	Count    int `json:"verified_chunks"`
	Sends    int `json:"send_requests"`
	Bytes    int `json:"bytes"`
	at, last int
}

func (r *receipt) line(s string) error {
	switch {
	case strings.HasPrefix(s, "ERROR"):
		return errors.New("guest error")
	case strings.HasPrefix(s, "Q4 STATUS"):
		status, err := q4.Numbers(s, "Q4 STATUS", 8)
		if err != nil {
			return err
		}
		n, pos := status[2], status[4]
		if status[0] != 1 || status[1] != 1 || status[3] != q4.Pages || status[5] != q4.ModelSize || status[6] > 1 || status[7] != 0 ||
			n > q4.Pages || pos != min(n*q4.PageSize, q4.ModelSize) {
			return errors.New("bad guest status")
		}
		// A lost final frame acknowledgement is allowed only when STATUS
		// confirms exactly the next page on the reconnected socket.
		prev := max(r.Count*q4.PageSize, (pos-1)/q4.FrameSize*q4.FrameSize)
		if n != r.Count && !(n == r.Count+1 && (r.at == pos || r.at == prev)) {
			return errors.New("unexplained RAM cursor")
		}
		r.Count, r.last, r.at = n, n, -1
	case strings.HasPrefix(s, "Q4 SEND"):
		if r.at >= 0 || r.last < 0 || r.Count >= q4.Pages || s != fmt.Sprintf("Q4 SEND %d %d", r.Count, length(r.Count)) {
			return errors.New("bad page start")
		}
		r.at = r.Count * q4.PageSize
		r.Sends++
	case strings.HasPrefix(s, "Q4 RECEIVED"):
		if r.at < 0 || r.at >= min(q4.ModelSize, (r.Count+1)*q4.PageSize) {
			return errors.New("unexpected frame")
		}
		r.at = min(r.at+q4.FrameSize, q4.ModelSize)
		if s != fmt.Sprint("Q4 RECEIVED ", r.at) {
			return errors.New("bad frame ACK")
		}
	case strings.HasPrefix(s, "Q4 STORED"):
		if r.Count >= q4.Pages || r.at != min((r.Count+1)*q4.PageSize, q4.ModelSize) || s != fmt.Sprintf("Q4 STORED %d %d", r.Count, r.at) {
			return errors.New("bad page confirmation")
		}
		r.Count++
		r.at = -1
	}
	return nil
}
func (r *receipt) read(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if err = r.line(sc.Text()); err != nil {
			return err
		}
	}
	return sc.Err()
}
func Receipt(paths []string, out io.Writer) error {
	r := receipt{at: -1, last: -1, Bytes: q4.ModelSize}
	for _, path := range paths {
		if err := r.read(path); err != nil {
			return err
		}
	}
	if r.Count != q4.Pages || r.last != q4.Pages || r.Sends < q4.Pages {
		return errors.New("incomplete transfer")
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

func resident(ctx context.Context, out io.Writer) error {
	b := q4.Board{Timeout: 30 * time.Second}
	return b.With(ctx, func(q *q4.Channel, h q4.Hello) error {
		if h.Pages != q4.Pages {
			return errors.New("resident model required")
		}
		for _, p := range [][2]string{
			{"Q4 SESSION LAST", q4.NoSession}, {"Q4 BATCH", "Q4 BATCH 4 0"},
			{"Q4 QSA", "Q4 QSA 7"}, {"Q4 SPEC", "Q4 SPEC 0"},
			{"Q4 DRAFT", "Q4 DRAFT 1 3"}, {"Q4 DOT", "Q4 DOT 0"},
		} {
			if err := q.Check(p[0], p[1]); err != nil {
				return err
			}
		}
		mem, err := q.Memory(q4.Pages)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "before %+v\n", mem)
		m, method, err := q.Configure(q4.Options{Q8: q4.Fast, Prefill: "mix4"})
		if err != nil {
			return err
		}
		if m.SMP != 2 || method != "mix4" {
			return errors.New("unexpected layout")
		}
		if err = q.PreferProjections(); err != nil {
			return err
		}
		if _, err = q.Prefix("ON"); err != nil {
			return err
		}
		if _, err = q.Prefill(method); err != nil {
			return err
		}
		if err = q.Check("Q4 OPT", "Q4 OPT 2 770000"); err != nil {
			return err
		}
		if err = q.Check("Q4 MODE", "Q4 MODE "+q4.Fast+" 4 0"); err != nil {
			return err
		}
		if err = q.CheckState(h, false); err != nil {
			return err
		}
		if mem, err = q.Memory(q4.Pages); err != nil {
			return err
		}
		fmt.Fprintf(out, "after %+v\n", mem)
		return nil
	})
}
