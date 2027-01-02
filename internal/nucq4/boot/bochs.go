package boot

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"golang.org/x/sys/unix"
)

const bochsConfig = `config_interface: textconfig
display_library: nogui
memory: guest=768, host=512
cpu: model=%s, count=1:2:2, ips=100000000, reset_on_triple_fault=0, ignore_bad_msrs=1
romimage: file=%s/bios/OVMF/RELEASEX64_OVMF.fd, address=0xffc00000
vgaromimage: file=%s/bios/VGABIOS-lgpl/VGABIOS-lgpl-latest.bin
fw_cfg: enabled=1
ata0-master: type=disk, mode=vvfat, path=media, journal=disk.redolog
boot: disk
com1: enabled=1, mode=term, dev=%s
log: boot.log
panic: action=fatal
error: action=report
info: action=report
debug: action=ignore
`

func bochs(ctx context.Context, bx, dir, cpu string, blob []byte, out io.Writer) error {
	bx, err := filepath.Abs(bx)
	if err != nil {
		return err
	}
	if strings.ContainsAny(bx, "\r\n,") {
		return errors.New("invalid Bochs folder")
	}
	if err = q4.NewDir(dir); err != nil {
		return err
	}
	media := filepath.Join(dir, "media")
	if err = os.MkdirAll(filepath.Join(media, "EFI/BOOT"), 0700); err != nil {
		return err
	}
	img := filepath.Join(media, bootFile)
	if err = q4.WriteNew(img, blob); err != nil {
		return err
	}
	if err = q4.WriteNew(filepath.Join(media, "nuc.cfg"), []byte("ram serial\n")); err != nil {
		return err
	}
	master, err := unix.Open("/dev/ptmx", unix.O_NOCTTY|unix.O_NONBLOCK|unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(master)
	name, err := slaveName(master)
	if err != nil {
		return err
	}
	slave, err := unix.Open(name, unix.O_NOCTTY|unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(slave)
	t, err := unix.IoctlGetTermios(slave, getTerm)
	if err != nil {
		return err
	}
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cflag = t.Cflag&^(unix.CSIZE|unix.PARENB) | unix.CS8
	t.Cc[unix.VMIN], t.Cc[unix.VTIME] = 1, 0
	if err = unix.IoctlSetTermios(slave, setTerm, t); err != nil {
		return err
	}
	cfg := fmt.Sprintf(bochsConfig, cpu, bx, bx, name)
	if err = q4.WriteNew(filepath.Join(dir, "vm.cfg"), []byte(cfg)); err != nil {
		return err
	}
	trace, err := newLog(filepath.Join(dir, "serial.log"))
	if err != nil {
		return err
	}
	defer trace.Close()
	cmd := exec.Command(filepath.Join(bx, "bochs"), "-q", "-f", "vm.cfg")
	cmd.Dir = dir
	sha := q4.Digest(blob)
	fmt.Fprintln(out, "CPU", cpu, "EFI", sha)
	err = emulate(ctx, cmd, filepath.Join(dir, "out.log"), func(child context.Context) error {
		s := &serialPort{child, master}
		return serialSuite(bufio.NewReaderSize(io.TeeReader(s, trace), 8192), s, cpu == "tigerlake", out)
	})
	if err != nil {
		return err
	}
	return unchanged(img, sha)
}

type serialPort struct {
	ctx context.Context
	fd  int
}

func (s *serialPort) io(b []byte, event int16, operation func(int, []byte) (int, error)) (int, error) {
	deadline := time.Now().Add(15 * time.Minute)
	fds := []unix.PollFd{{Fd: int32(s.fd), Events: event}}
	for time.Now().Before(deadline) {
		if err := s.ctx.Err(); err != nil {
			return 0, err
		}
		n, err := unix.Poll(fds, 250)
		if err == unix.EINTR || err == nil && n == 0 {
			continue
		}
		if err != nil {
			return 0, err
		}
		if fds[0].Revents&event == 0 {
			return 0, io.ErrUnexpectedEOF
		}
		n, err = operation(s.fd, b)
		if err == unix.EAGAIN || err == unix.EINTR {
			continue
		}
		if n == 0 && err == nil {
			return 0, io.ErrNoProgress
		}
		return max(n, 0), err
	}
	return 0, os.ErrDeadlineExceeded
}
func (s *serialPort) Read(b []byte) (int, error)  { return s.io(b, unix.POLLIN, unix.Read) }
func (s *serialPort) Write(b []byte) (int, error) { return s.io(b, unix.POLLOUT, unix.Write) }
func serialSuite(r *bufio.Reader, w io.Writer, wide bool, out io.Writer) error {
	line := func() (string, error) {
		b, err := r.ReadSlice('\n')
		if err != nil {
			return "", err
		}
		return strings.TrimSuffix(string(b[:len(b)-1]), "\r"), nil
	}
	var mp, ready bool
	for range 60 {
		s, err := line()
		if err != nil {
			return err
		}
		if strings.HasPrefix(s, "NUC ") {
			fmt.Fprintln(out, s)
		}
		if strings.HasPrefix(s, "NUC FAIL ") {
			return errors.New(s)
		}
		if s == "NUC MP total=4 enabled=4" {
			mp = true
		}
		if s == "READY pillm-nuc/1" {
			ready = true
			break
		}
	}
	if !mp || !ready {
		return errors.New("expected UEFI guest with four enabled CPUs")
	}
	ask := func(cmd string) (string, error) {
		if n, err := io.WriteString(w, cmd+"\n"); err != nil {
			return "", err
		} else if n != len(cmd)+1 {
			return "", io.ErrShortWrite
		}
		s, err := line()
		if err == nil {
			_, err = fmt.Fprintln(out, cmd, "->", s)
		}
		return s, err
	}
	p := probe{ask: ask, wide: wide}
	p.want("PING", "PONG")
	p.want("CAPS", "RAM 1")
	p.state = p.get("VSTATE")
	if p.err != nil {
		return p.err
	}
	if _, err := q4.Numbers(p.state, "VSTATE", 8); err != nil || !strings.HasPrefix(p.state, "VSTATE 1 0 1 ") {
		return errors.New("unexpected VSTATE")
	}
	p.want("POOLCHECK", "POOL OK")
	if wide {
		p.want("VNNICHECK", "VNNICHECK 72 61824")
	} else {
		p.want("VNNICHECK", "ERROR vnni unavailable")
	}
	p.serial()
	p.unchanged()
	if wide {
		for _, pair := range []string{"yword 2", "ybyte 2", "zword 2", "zbyte 2", "zwordpf 2", "zbytepf 2", "zwordpf 3", "zword3 3", "zswap 1", "zswap 2", "zswap 3", "zswap 4"} {
			cmd := "MICRO " + pair + " hot"
			metrics, err := q4.Numbers(p.get(cmd), cmd, 3)
			n := 4096
			if pair[0] == 'y' {
				n = 2048
			}
			if p.err == nil && (err != nil || metrics[0] <= 0 || metrics[1] != n || metrics[2] != 33) {
				p.err = fmt.Errorf("invalid %s result", cmd)
			}
		}
	} else {
		p.want("MICRO zword 1 hot", "ERROR micro vector")
	}
	p.want("MICROCHECK", "MICROCHECK 80 27440 90")
	p.unchanged()
	p.want("QUIT", "BYE")
	if p.err != nil {
		return p.err
	}
	last, err := line()
	if err != nil {
		return err
	}
	if last != "NUC PASS" {
		return fmt.Errorf("unexpected exit %q", last)
	}
	_, err = fmt.Fprintln(out, "PASS")
	return err
}
