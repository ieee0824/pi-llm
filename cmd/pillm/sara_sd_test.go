package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ieee0824/pi-llm/internal/saralog"
)

// The guest must find the real SFM through the SD controller. Never pass a
// loader device, model bytes on serial, or a physical disk to this test.
func TestSaraSD(t *testing.T) {
	if os.Getenv("SARA_SD_TEST") != "1" {
		t.Skip("make test-sarashina-usb")
	}
	root(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	boot := "build/sarashina/usb/boot/"
	qpu := os.Getenv("SARA_QPU_TEST") == "1"
	if qpu {
		boot = "build/sarashina/qpu/boot/"
	}
	record := os.Getenv("SARA_RECORD_TEST") == "1"
	damaged := os.Getenv("SARA_RECORD_DAMAGED") == "1"
	resume := os.Getenv("SARA_RECORD_RESUME") == "1"
	if (resume || damaged) && !record || resume && damaged {
		t.Fatal("select only one record test scenario with SARA_RECORD_TEST=1")
	}
	if record || os.Getenv("SARA_RECORD_CONSOLE") == "1" {
		boot = "build/sarashina/qpu-sd/boot/"
	}
	sd := newSaraTestDisk(t, boot+"model.sfm", record, resume, damaged)
	disk, img, blank := sd.disk, sd.disk.Name(), sd.blank
	first, logCluster, beforeLog := sd.first, sd.logCluster, sd.beforeLog
	run := func(bad bool) {
		var hash string
		drive := "file=" + img + ",format=raw,if=sd,snapshot=on"
		if record && !bad {
			hash = beforeLog()
			// img is always a new, sparse file in t.TempDir().
			drive = "file=" + img + ",format=raw,if=sd,cache=writethrough"
		}
		must(disk.Sync())
		ctx, cancel := context.WithTimeout(context.Background(), 16*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "qemu-system-arm", "-M", "raspi0", "-display", "none", "-monitor", "none", "-serial", "stdio", "-nic", "none", "-bios", boot+"kernel.img", "-drive", drive)
		cmd.Stderr = os.Stderr
		in, e := cmd.StdinPipe()
		must(e)
		out, e := cmd.StdoutPipe()
		must(e)
		must(cmd.Start())
		defer func() { cancel(); cmd.Wait() }()
		scan := bufio.NewScanner(out)
		read := func() string {
			t.Helper()
			if !scan.Scan() {
				t.Fatalf("guest stopped: %v %v", scan.Err(), ctx.Err())
			}
			fmt.Println(scan.Text())
			return scan.Text()
		}
		send := func(s string) { _, e := io.WriteString(in, s); must(e) }
		if read() != "SARA SD 1" {
			t.Fatal("missing boot marker")
		}
		send("!")
		for {
			s := read()
			if bad && s == "SARA ERROR fat" {
				return
			}
			if strings.HasPrefix(s, "SARA ERROR") {
				t.Fatal(s)
			}
			if strings.HasPrefix(s, "SARA MODEL ready crc=96b9bf49 ") {
				if bad {
					t.Fatal("accepted different FATs")
				}
				break
			}
		}
		if record {
			if resume {
				if read() != "SARA REC start 3" || read() != "SARA REC failed qpu-init" {
					t.Fatal("bad resume gate")
				}
			} else if damaged {
				if read() != "SARA REC disarmed record-invalid" {
					t.Fatal("accepted incomplete tag")
				}
			} else {
				for _, line := range []string{"SARA REC start 0", "SARA REC 0 saved", "SARA REC 1 saved", "SARA REC failed qpu-init"} {
					if read() != line {
						t.Fatalf("expected %s", line)
					}
				}
			}
			if beforeLog() != hash {
				t.Fatal("modified data outside log")
			}
			raw := make([]byte, len(blank))
			for i := 0; i < saralog.Slots; i++ {
				_, e := disk.ReadAt(raw[i*saralog.Size:(i+1)*saralog.Size], int64(first+16*(logCluster(i)-2))*512)
				must(e)
			}
			if damaged || resume {
				if !bytes.Equal(raw, blank) {
					t.Fatal("wrote a disarmed file")
				}
			} else {
				rows, e := saralog.Read(raw)
				must(e)
				if len(rows) != 2 || rows[0].Failed || !rows[1].Failed ||
					!strings.Contains(rows[0].Text, "AUDIT 339 339\n") ||
					!strings.Contains(rows[1].Text, "ERROR qpu-init\n") {
					t.Fatal("wrong records")
				}
				fmt.Print(rows[0].Text, rows[1].Text)
			}
			send("!")
			if read() != "Pi-LLM ready sara-v1 ready 96b9bf49" {
				t.Fatal("failed to return to console")
			}
			return
		}
		// The record build checks for an armed journal after printing
		// the model CRC. Like the USB client, wait for the console itself.
		for attempt := 0; ; attempt++ {
			send("!")
			s := read()
			if s == saraReady {
				break
			}
			if attempt >= 10 || os.Getenv("SARA_RECORD_CONSOLE") != "1" ||
				s != "Pi-LLM ready sara-v1 checking 114ab0b2" {
				t.Fatal("bad ping", s)
			}
			time.Sleep(50 * time.Millisecond)
		}
		send(":0 猫\n")
		if read() != "pi-llm / sarashina2.2 290MB" || read() != "ERROR context" || read() != "[done]" {
			t.Fatal("limit not rejected")
		}
		if qpu {
			// Without an emulated VC4, GPU commands must explicitly fail.
			send(":T\n")
			if read() != "pi-llm / sarashina2.2 290MB" || !strings.HasPrefix(read(), "FAULT code=1 ") || read() != "ERROR qpu-init" || read() != "[done]" {
				t.Fatal("missing QPU refusal")
			}
			send(":C1 例\n")
			if read() != "pi-llm / sarashina2.2 290MB" || read() != "ERROR qpu-test-required" || read() != "[done]" {
				t.Fatal("unvalidated GPU mode")
			}
			send(":R\n")
			if read() != "pi-llm / sarashina2.2 290MB" {
				t.Fatal("missing audit header")
			}
			for i := 16; i < 339; i += 16 {
				if read() != fmt.Sprintf("AUDIT %d 339", i) {
					t.Fatal("wrong tile count", i)
				}
			}
			if read() != "AUDIT 339 339" || read() != "[done]" {
				t.Fatal("rANS audit failed")
			}
			send(":A1 日本の首都はどこですか。\n")
			var orig strings.Builder
			for {
				row := read()
				if row == "[done]" {
					break
				}
				orig.WriteString(row + "\n")
			}
			if !strings.Contains(orig.String(), "PROFILE A 1 frames=265 ") || !strings.Contains(orig.String(), "TOKEN 1 1791 4180e579 11410 4145284d ") {
				t.Fatal("CPU baseline")
			}
			send(":D6 日本の首都はどこですか。\n")
		} else {
			send(":6 日本の首都はどこですか。\n")
		}
		var transcript strings.Builder
		for {
			line := read()
			transcript.WriteString(line + "\n")
			if line == "[done]" {
				break
			}
			if strings.HasPrefix(line, "ERROR") {
				t.Fatal(line)
			}
		}
		s := transcript.String()
		if qpu && strings.Count(s, "PROFILE D ") != 6 {
			t.Fatal("fast CPU profile")
		}
		for _, want := range []string{"INPUT 9 1791 31072 91101 278 2 8\n", "TEXT 日本の首都は東京です。\n", "STATS tokens=6 eos=0 first_us="} {
			if !strings.Contains(s, want) {
				t.Fatalf("missing %q", want)
			}
		}
		for i, id := range []int{1791, 31072, 302, 1077, 355, 278} {
			if !strings.Contains(s, fmt.Sprintf("TOKEN %d %d ", i+1, id)) {
				t.Fatal("wrong ID", i+1)
			}
		}
		if qpu {
			send(":F2 日本の首都はどこですか。\n")
			var wide strings.Builder
			for {
				row := read()
				if row == "[done]" {
					break
				}
				wide.WriteString(row + "\n")
			}
			for _, want := range []string{"PROFILE F 2 frames=265 ", "TOKEN 1 1791 4180e579 11410 4145284d ", "TOKEN 2 31072 4194eeec 2855 414de022 "} {
				if !strings.Contains(wide.String(), want) {
					t.Fatalf("unrolled dot missing %q", want)
				}
			}
		}
		send("!")
		if read() != "Pi-LLM ready sara-v1 ready 96b9bf49" {
			t.Fatal("no second request")
		}
	}
	sd.setCorrupt(true)
	run(true)
	sd.setCorrupt(false)
	run(false)
}

type saraTestDisk struct {
	disk       *os.File
	blank      []byte
	first      int
	logCluster func(int) int
	beforeLog  func() string
	setCorrupt func(bool)
}

// All writes, including deliberate FAT damage, go to a new sparse file.
func newSaraTestDisk(t *testing.T, model string, record, resume, damaged bool) saraTestDisk {
	t.Helper()
	return newSaraSizedTestDisk(t, model, saraBytes, record, resume, damaged)
}

func newSaraSizedTestDisk(t *testing.T, model string, size int64, record, resume, damaged bool) saraTestDisk {
	t.Helper()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	src, e := os.Open(model)
	must(e)
	defer src.Close()
	st, e := src.Stat()
	must(e)
	if size < 8192 || size > devModelLimit || st.Size() != size {
		t.Fatal("model size")
	}
	img := filepath.Join(t.TempDir(), "fat32.img")
	disk, e := os.OpenFile(img, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(e)
	t.Cleanup(func() { disk.Close() })
	const base = 2048
	const total = 1 << 23
	const fat = base + 32
	const sectors = 4096
	const first = fat + 2*sectors
	must(disk.Truncate(total * 512))
	put := func(lba int, p []byte) { _, e := disk.WriteAt(p, int64(lba)*512); must(e) }
	le := binary.LittleEndian
	b := make([]byte, 512)
	b[510], b[511], b[450] = 0x55, 0xaa, 12
	le.PutUint32(b[454:], base)
	le.PutUint32(b[458:], total-base)
	put(0, b)
	clear(b)
	b[510], b[511] = 0x55, 0xaa
	le.PutUint16(b[11:], 512)
	b[13], b[14], b[16] = 16, 32, 2
	le.PutUint32(b[32:], total-base)
	le.PutUint32(b[36:], sectors)
	le.PutUint32(b[44:], 2)
	put(base, b)
	// Cluster 4 belongs to a different file. The first link jumps from 3 to 5.
	table := make([]byte, sectors*512)
	const end = 0x0fffffff
	for i, c := range []uint32{0x0ffffff8, end, end, 5, end} {
		le.PutUint32(table[4*i:], c)
	}
	last := int((st.Size()+8191)/8192) + 3
	for j := 5; j < last; j++ {
		le.PutUint32(table[j*4:], uint32(j+1))
	}
	le.PutUint32(table[last*4:], end)
	// An out-of-order chain detects assumptions about contiguous LBAs.
	logCluster := func(i int) int { return last + 1 + (7*i)%saralog.Slots }
	if record {
		for i := 0; i < saralog.Slots; i++ {
			next := uint32(end)
			if i+1 < saralog.Slots {
				next = uint32(logCluster(i + 1))
			}
			le.PutUint32(table[4*logCluster(i):], next)
		}
	}
	put(fat, table)
	put(fat+sectors, table)
	clear(b)
	copy(b, "OTHER   BIN")
	b[11], b[26] = 32, 4
	le.PutUint32(b[28:], 8192)
	copy(b[32:], "MODEL   SFM")
	b[43], b[58] = 32, 3
	le.PutUint32(b[60:], uint32(st.Size()))
	blank := saralog.Blank()
	if record {
		copy(b[64:], "SARAQPU LOG")
		b[75] = 32
		le.PutUint16(b[90:], uint16(logCluster(0)))
		le.PutUint32(b[92:], uint32(len(blank)))
		if resume {
			// QEMU must re-run the self-test before continuing and leave
			// all three existing records alone on test failure.
			fixture, err := os.ReadFile("experiments/2026-12-22-sarashina-qpu/testdata/partial.sqlog.gz")
			must(err)
			r, err := gzip.NewReader(bytes.NewReader(fixture))
			must(err)
			blank, err = io.ReadAll(io.LimitReader(r, int64(len(blank)+1)))
			must(err)
			must(r.Close())
			rows, err := saralog.Read(blank)
			must(err)
			if len(rows) != 3 || rows[2].Failed || !strings.Contains(rows[2].Text, "TRIAL 1 A ") {
				t.Fatal("bad resume fixture")
			}
		}
		if damaged {
			blank[len(blank)-1] = 1
		}
		for i := 0; i < saralog.Slots; i++ {
			put(first+16*(logCluster(i)-2), blank[i*saralog.Size:(i+1)*saralog.Size])
		}
	}
	put(first, b)
	_, e = disk.Seek((first+16)*512, 0)
	must(e)
	_, e = io.CopyN(disk, src, 8192)
	must(e)
	_, e = disk.Seek((first+48)*512, 0)
	must(e)
	_, e = io.CopyN(disk, src, st.Size()-8192)
	must(e)

	beforeLog := func() string {
		h := sha256.New()
		_, e := io.Copy(h, io.NewSectionReader(disk, 0, int64(first+16*(last-1))*512))
		must(e)
		return fmt.Sprintf("%x", h.Sum(nil))
	}

	return saraTestDisk{disk, blank, first, logCluster, beforeLog, func(bad bool) {
		if bad {
			put(fat+sectors, []byte{0})
		} else {
			put(fat+sectors, table[:512])
		}
	}}
}
