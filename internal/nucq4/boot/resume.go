package boot

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func resumeVM(ctx context.Context, root, stage string, key ed25519.PrivateKey, efi, sha, console, path string, out io.Writer) error {
	blob, err := candidate(root, efi, sha)
	if err != nil {
		return err
	}
	table, err := manifest(root)
	if err != nil {
		return err
	}
	m, err := openModel(q4.Cache, table, true)
	if err != nil {
		return err
	}
	defer m.close()
	first, err := m.page(0, make([]byte, q4.PageSize))
	if err != nil {
		return err
	}
	log, err := newLog(path)
	if err != nil {
		return err
	}
	defer log.Close()
	err = qemu(ctx, stage, key, console, false, func(ctx context.Context, l *links) error {
		if err := l.load(ctx, key, blob); err != nil {
			return err
		}
		fmt.Fprintln(log, "Q4 EFI", sha, "pages", q4.Pages)
		if err := l.interruptions(ctx, first, io.MultiWriter(log, out)); err != nil {
			return err
		}
		return l.returned(ctx, key)
	})
	if err != nil {
		return err
	}
	if err = unchanged(efi, sha); err != nil {
		return err
	}
	if _, err = fmt.Fprintln(io.MultiWriter(log, out), "Q4_VM_OK", sha); err != nil {
		return err
	}
	return log.Sync()
}

// Leave the connection twice at different boundaries. The firmware may
// expose only complete pages whose manifest entry was verified.
func (l *links) interruptions(ctx context.Context, first []byte, log io.Writer) error {
	var expected q4.Hello
	for step := range 4 {
		q, err := l.connect(ctx, app)
		if err != nil {
			return err
		}
		err = resumeStep(q, step, &expected, first)
		q.Close()
		if err != nil {
			return fmt.Errorf("resume step %d: %w", step+1, err)
		}
		fmt.Fprintln(log, []string{"Q4 interrupted, expecting page 0", "Q4 bad digest rejected, valid first page committed",
			"Q4 disconnected after frame ACK", "Q4 resumed at the last complete page"}[step])
	}
	return nil
}

func resumeStep(q *q4.Channel, step int, expected *q4.Hello, first []byte) error {
	h, err := q.Hello(true, step != 0)
	if err != nil {
		return err
	}
	if step != 0 && *expected != h {
		return errors.New("unexpected resume cursor or CPU state")
	}
	p := probe{ask: q.Ask, state: h.State}
	switch step {
	case 0:
		if h.Pages != 0 || h.Checked != 0 {
			return errors.New("expected fresh guest")
		}
		if _, err = q.Memory(0); err != nil {
			return err
		}
		p.want("STATUS", "MODEL none scalar")
		p.want("Q4 PUT 0", "ERROR Q4 check required")
		p.q("CHECK", fmt.Sprint("80 ", h.Wide))
		p.unchanged()
		p.want("Q4 ASK 1 0 123", incomplete)
		for _, v := range []string{"1", "-1", "64", "18446744073709551616", "00", "0 4"} {
			p.want("Q4 PUT "+v, "ERROR Q4 offset")
		}
		p.want("Q4 PUT 0", fmt.Sprint("Q4 SEND 0 ", q4.PageSize))
		if p.err != nil {
			return p.err
		}
		*expected = h
		expected.Checked = 1
		return q.WriteAll(first[:8192])
	case 1:
		first[len(first)-1] ^= 1
		err = upload(q, 0, first, true)
		first[len(first)-1] ^= 1
		if err != nil {
			return err
		}
		if err = q.CheckState(h, true); err != nil {
			return err
		}
		if err = upload(q, 0, first, false); err != nil {
			return err
		}
		expected.Pages = 1
		if err = q.CheckState(*expected, true); err != nil {
			return err
		}
		return q.Check("DETACH", "DETACHED")
	case 2:
		if _, err = q.Memory(1); err != nil {
			return err
		}
		p.want("Q4 PUT 0", "ERROR Q4 offset")
		p.want("Q4 ASK 1 0 123", incomplete)
		p.want("LOAD 1 00000000", "ERROR Q4 active")
		p.want("IGPU SESSION", "SESSION id=0 max=24 ready=0")
		p.want("Q4 PUT 1", fmt.Sprint("Q4 SEND 1 ", q4.PageSize))
		if p.err != nil {
			return p.err
		}
		if err = q.WriteAll(make([]byte, q4.FrameSize)); err != nil {
			return err
		}
		return q.Expect(fmt.Sprint("Q4 RECEIVED ", q4.PageSize+q4.FrameSize))
	case 3:
		if _, err = q.Memory(1); err != nil {
			return err
		}
		p.unchanged()
		p.want("QUIT", "BYE")
		return p.err
	default:
		return errors.New("invalid resume step")
	}
}
