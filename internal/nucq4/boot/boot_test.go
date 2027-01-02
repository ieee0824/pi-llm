package boot

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func pair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, key
}
func TestSignerRejectsUnsafeFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pub, key := pair(t)
	private := filepath.Join(dir, "private")
	public := filepath.Join(dir, "public")
	if err := q4.WriteNew(private, key.Seed()); err != nil {
		t.Fatal(err)
	}
	if err := q4.WriteNew(public, pub); err != nil {
		t.Fatal(err)
	}
	if got, err := signer(dir); err != nil || !got.Equal(key) {
		t.Fatal("could not open safe key", err)
	}
	reject := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = signer(dir); err == nil {
			t.Fatal("accepted unsafe or mismatched key")
		}
	}
	reject(os.Chmod(dir, 0755))
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	reject(os.Chmod(private, 0644))
	if err := os.Chmod(private, 0600); err != nil {
		t.Fatal(err)
	}
	pub[0] ^= 1
	reject(os.WriteFile(public, pub, 0600))
	pub[0] ^= 1
	if err := os.WriteFile(public, pub, 0600); err != nil {
		t.Fatal(err)
	}
	copyPath := filepath.Join(dir, "seed")
	reject(os.Link(private, copyPath))
	if err := os.Remove(private); err != nil {
		t.Fatal(err)
	}
	reject(os.Symlink(copyPath, private))
}
func connection(t *testing.T, peer func(net.Conn) error) *q4.Channel {
	t.Helper()
	a, b := net.Pipe()
	q := q4.NewChannel(a)
	q.Timeout = 3 * time.Second
	done := make(chan error, 1)
	go func() {
		defer b.Close()
		b.SetDeadline(time.Now().Add(5 * time.Second))
		done <- peer(b)
	}()
	t.Cleanup(func() {
		q.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return q
}
func TestSignedOffer(t *testing.T) {
	pub, key := pair(t)
	nonce := make([]byte, 32)
	rand.Read(nonce)
	app := []byte("public test firmware")
	digest := sha256.Sum256(app)
	q := connection(t, func(c net.Conn) error {
		if _, err := fmt.Fprintf(c, "READY pillm-lanboot/1 %x %x\n", nonce, pub); err != nil {
			return err
		}
		head := make([]byte, 100)
		if _, err := io.ReadFull(c, head); err != nil {
			return err
		}
		if int(binary.LittleEndian.Uint32(head)) != len(app) || !bytes.Equal(head[4:36], digest[:]) ||
			!ed25519.Verify(pub, bytes.Join([][]byte{[]byte(domain), nonce, head[:36]}, nil), head[36:]) {
			return errors.New("wrong signed header")
		}
		if _, err := fmt.Fprintln(c, "SEND efi", len(app)); err != nil {
			return err
		}
		data := make([]byte, len(app))
		if _, err := io.ReadFull(c, data); err != nil {
			return err
		}
		if !bytes.Equal(data, app) {
			return errors.New("changed image")
		}
		if _, err := fmt.Fprintf(c, "VERIFIED %x\n", digest); err != nil {
			return err
		}
		return noMore(c)
	})
	if err := sendEFI(q, key, app); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		fmt.Sprintf("READY pillm-lanboot/1 %064d %x", 0, pub),
		fmt.Sprintf("READY pillm-lanboot/1 %x %064d", nonce, 0),
		fmt.Sprintf("READY pillm-lanboot/2 %x %x", nonce, pub),
		"READY pillm-nuc/1",
	} {
		bad := connection(t, func(c net.Conn) error {
			if _, err := fmt.Fprintln(c, line); err != nil {
				return err
			}
			return noMore(c)
		})
		if err := sendEFI(bad, key, app); err == nil {
			t.Fatal("accepted wrong launcher")
		}
	}
}
func noMore(r io.Reader) error {
	var b [1]byte
	n, err := r.Read(b[:])
	if n == 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe)) {
		return nil
	}
	return fmt.Errorf("unexpected continuation %d %v", n, err)
}
func TestImageAndVMMarkers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "BOOTX64.EFI")
	app := make([]byte, 65536)
	copy(app, "MZ")
	const pe = 128
	binary.LittleEndian.PutUint32(app[60:], pe)
	copy(app[pe:], "PE\x00\x00\x64\x86")
	copy(app[pe+24:], "\x0b\x02")
	copy(app[pe+92:], "\x0a\x00")
	copy(app[1024:], "READY pillm-nuc/1\x00NUC RAM waiting for model")
	if err := q4.WriteNew(path, app); err != nil {
		t.Fatal(err)
	}
	sha := q4.Digest(app)
	if _, err := application(path, sha); err != nil {
		t.Fatal(err)
	}
	if _, err := candidate("../../..", path, sha); err == nil {
		t.Fatal("missing experiment manifest")
	}
	if _, err := application(path, q4.DotEFI); err == nil {
		t.Fatal("wrong digest")
	}
	app[pe+92] = 1
	if err := os.WriteFile(path, app, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := application(path, q4.Digest(app)); err == nil {
		t.Fatal("wrong PE subsystem")
	}
	if err := q4.WriteNew(filepath.Join(dir, "vm.log"), []byte("Q4_DOT_VM_OK qemu "+sha+"\nQ4_DOT_VM_OK both "+sha+"0\n")); err != nil {
		t.Fatal(err)
	}
	if err := launchBoard(context.Background(), dir, path, sha, filepath.Join(dir, "board.log"), false); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing VM not rejected: %v", err)
	}
}
func TestIdlePredecessorGate(t *testing.T) {
	// This sequence stops before QUIT on any capability or session mismatch.
	for _, vm := range []bool{true, false} {
		for _, bad := range []string{"", "Q4 SESSION LAST", "Q4 GUIDE", "Q4 INDEX", "Q4 DOT", "Q4 BATCH", "VSTATE"} {
			q := connection(t, func(c net.Conn) error {
				if _, err := fmt.Fprintln(c, "READY pillm-nuc/1"); err != nil {
					return err
				}
				reply := map[string]string{
					"PING": "PONG", "CAPS": "RAM 1", "VSTATE": q4.State, "Q4 STATUS": "Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0",
					"Q4 MEMORY": "Q4 MEMORY 491 32897839104 1 11908812800 10696806400", "Q4 CHECK": "Q4 CHECK 80 1",
					"Q4 LIMITS": "Q4 LIMITS 32768 1024", "Q4 SMP": "Q4 SMP 2", "Q4 SESSION": "Q4 SESSION 1 2", "Q4 SESSION LAST": q4.NoSession, "Q4 QSA": "Q4 QSA 7",
					"Q4 OPT": "Q4 OPT 2 770000", "Q4 SPEC": "Q4 SPEC 0", "Q4 DRAFT": "Q4 DRAFT 1 3", "Q4 BATCH": "Q4 BATCH 16 127",
					"Q4 GUIDE": "Q4 GUIDE 1 256 1", "Q4 INDEX": "Q4 INDEX 1 2051", "Q4 DOT": q4.Missing, "QUIT": "BYE",
				}
				for _, name := range features {
					reply["Q4 "+name] = "Q4 " + name + " 1"
				}
				if vm {
					reply["Q4 STATUS"] = "Q4 STATUS 1 0 0 491 0 32897838496 1 0"
					reply["Q4 MEMORY"] = "Q4 MEMORY 0 0 0 4096 4096"
					reply["Q4 CHECK"] = "Q4 CHECK 80 0"
					reply["Q4 OPT"] = "Q4 OPT 2 0"
					reply["Q4 BATCH"] = "Q4 BATCH 4 0"
					reply["Q4 GUIDE"] = "Q4 GUIDE 1 256 0"
				}
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return err
					}
					cmd := strings.TrimSuffix(line, "\n")
					got, ok := reply[cmd]
					if !ok {
						return fmt.Errorf("unrecognized command %q", cmd)
					}
					if cmd == "QUIT" && bad != "" {
						return fmt.Errorf("attempted exit after %s", bad)
					}
					if cmd == bad {
						got = map[string]string{"Q4 SESSION LAST": "Q4 SESSION LAST 48 48 48 32 0 hit", "Q4 DOT": "Q4 DOT 0", "Q4 INDEX": q4.Missing, "Q4 BATCH": "Q4 BATCH 8 1", "Q4 GUIDE": q4.Missing, "VSTATE": "changed"}[cmd]
					}
					if _, err = fmt.Fprintln(c, got); err != nil {
						return err
					}
					if cmd == "QUIT" || cmd == bad {
						return noMore(r)
					}
				}
			})
			_, err := leaveOld(q, vm)
			q.Close()
			if (err != nil) != (bad != "") {
				t.Errorf("vm=%v bad=%s: %v", vm, bad, err)
			}
		}
	}
}
func TestSerialMatrixAndGuards(t *testing.T) {
	// Keep the complete compatibility matrix, including the distinct fallback
	// replies. A truncated embedded file would otherwise silently drop probes.
	var rows, tiger, skylake int
	for _, line := range strings.Split(compatibility, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "\t")
		if (len(p) != 2 && len(p) != 3) || p[0] == "" || p[1] == "" || p[len(p)-1] == "" {
			t.Fatalf("invalid probe row: %q", line)
		}
		rows++
		if p[1] != "-" {
			tiger++
		}
		if p[len(p)-1] != "-" {
			skylake++
		}
	}
	if rows != 309 || tiger != 290 || skylake != 282 {
		t.Fatal(rows, tiger, skylake)
	}
	const cmd = "Q4 TEST x-tvfast 4 dot-lite"
	const reply = cmd + " 992 ids=[0,1,2,3] jobs=5 work=[31,31,31,31] entered=[10,10,10,6] restored=[10,10,10,6] ticks=[0,97574,0,0,0,0,0] total=97604 shape=[4611,5945,16255,24677,46086] prep=8633 dot=[0,0,0]"
	const want = "$test 992 5 31,31,31,31 1111 0100000 1 11111 1 [0,0,0]"
	if got := signature(cmd, reply, false); got != want {
		t.Fatal(got)
	}
	for _, change := range [][2]string{
		{"0,1,2,3", "0,1,2,2"}, {"restored=[10", "restored=[9"},
		{"ticks=[0,97574", "ticks=[0,0"}, {"work=[31", "work=[32"},
		{"prep=8633", "prep=0"}, {"dot=[0,0,0]", "dot=[1,0,0]"},
		{"992", "991"}, {"total=97604", "total=0"},
	} {
		if signature(cmd, strings.Replace(reply, change[0], change[1], 1), false) == want {
			t.Errorf("accepted %v", change)
		}
	}
}
