package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Expand only the virtual device. Keep its original, small FAT16
// partition, always attach read-only, and never accept a host device path.
func nucSparseDisk(t *testing.T, dir string) string {
	t.Helper()
	name := filepath.Join(dir, "disk.qcow2")
	run := func(args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "qemu-img", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("qemu-img %s: %v %s", args[0], err, out)
		}
		return out
	}
	// The experimental vvfat fat:32: mode in QEMU 11.1.2 produces
	// inconsistent cluster numbers. Use the boot-tested default here.
	run("convert", "-f", "raw", "-O", "qcow2", "fat:"+filepath.Join(dir, "fat"), name)
	run("resize", "-f", "qcow2", name, "1000000000000")
	run("check", "-q", "-f", "qcow2", name)
	var info struct {
		Size   int64  `json:"virtual-size"`
		Actual int64  `json:"actual-size"`
		Format string `json:"format"`
	}
	out := run("info", "--output=json", name)
	if err := json.Unmarshal(out, &info); err != nil || info.Size != 1_000_000_000_000 || info.Format != "qcow2" {
		t.Fatalf("unexpected disk info: %v %s", err, out)
	}
	t.Logf("qemu-img check OK, format=%s virtual=%d allocated=%d bytes", info.Format, info.Size, info.Actual)
	return "if=none,id=esp,file=" + name + ",format=qcow2,readonly=on"
}

// This optional macOS test uses only regular files in a new private
// directory. The ESP is made separately so it can be checked without
// exposing a mounted volume or a /dev path to any of the formatters.
func nucGPTDisk(t *testing.T, dir string) string {
	t.Helper()
	const (
		deviceSize = 1_000_000_000_000
		start      = 2048
		sectors    = 1048576
	)
	run := func(program string, args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), program, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", program, err, out)
		}
		return out
	}
	mtools := os.Getenv("NUC_MTOOLS")
	if mtools == "" {
		mtools = "mtools"
	}
	name := filepath.Join(dir, "disk.raw")
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(deviceSize); err != nil {
		t.Fatal(err)
	}
	nucTestGPT(t, f, deviceSize/512, start, sectors)
	esp := filepath.Join(dir, "esp.fat")
	run(mtools, "-c", "mformat", "-i", esp, "-C", "-T", fmt.Sprint(sectors), "-H", fmt.Sprint(start), "-F", "-v", "PILLM", "::")
	args := []string{"-c", "mcopy", "-s", "-i", esp}
	files, err := os.ReadDir(filepath.Join(dir, "fat"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		args = append(args, filepath.Join(dir, "fat", entry.Name()))
	}
	run(mtools, append(args, "::/")...)
	t.Logf("ESP check\n%s", run("/sbin/fsck_msdos", "-n", esp))
	part, err := os.Open(esp)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	var bpb [512]byte
	if _, err := part.ReadAt(bpb[:], 0); err != nil || string(bpb[82:90]) != "FAT32   " {
		t.Fatalf("FAT32 header: %v %q", err, bpb[82:90])
	}
	if _, err := f.Seek(start*512, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if n, err := io.Copy(f, io.LimitReader(part, sectors*512+1)); err != nil || n != sectors*512 {
		t.Fatalf("copy ESP: %d bytes, %v", n, err)
	}
	t.Logf("GPT disk bytes=%d ESP start=%d sectors=%d FAT32", deviceSize, start, sectors)
	t.Logf("EFI files on disk\n%s", run(mtools, "-c", "mdir", "-i", name+"@@1M", "::/EFI/BOOT/"))
	return "if=none,id=esp,file=" + name + ",format=raw,readonly=on"
}

// UEFI 2.11 §5, single ESP with 512-byte sectors. Write both GPT copies
// into the private fixture, without mounting it or opening any disk device.
func nucTestGPT(t *testing.T, f *os.File, blocks, start, sectors uint64) {
	t.Helper()
	write := func(lba uint64, b []byte) {
		t.Helper()
		if _, err := f.WriteAt(b, int64(lba*512)); err != nil {
			t.Fatal(err)
		}
	}
	le := binary.LittleEndian
	mbr := make([]byte, 512)
	copy(mbr[446:], []byte{0, 0, 2, 0, 0xee, 0xff, 0xff, 0xff})
	le.PutUint32(mbr[454:], 1)
	le.PutUint32(mbr[458:], uint32(blocks-1))
	mbr[510], mbr[511] = 0x55, 0xaa
	write(0, mbr)

	entries := make([]byte, 128*128)
	// EFI System Partition GUID, followed by a fixture-specific GUID.
	copy(entries, []byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b})
	copy(entries[16:], []byte{1, 1, 0, 0, 0, 0, 0, 0x40, 0x80, 0, 0, 0, 0, 0, 0, 1})
	le.PutUint64(entries[32:], start)
	le.PutUint64(entries[40:], start+sectors-1)
	copy(entries[56:], "E\x00S\x00P\x00")
	header := func(lba, other, table uint64) {
		h := make([]byte, 512)
		copy(h, "EFI PART")
		le.PutUint32(h[8:], 0x10000)
		le.PutUint32(h[12:], 92)
		le.PutUint64(h[24:], lba)
		le.PutUint64(h[32:], other)
		le.PutUint64(h[40:], 34)
		le.PutUint64(h[48:], blocks-34)
		copy(h[56:], entries[16:32])
		h[71] = 2 // distinct disk GUID
		le.PutUint64(h[72:], table)
		le.PutUint32(h[80:], 128)
		le.PutUint32(h[84:], 128)
		le.PutUint32(h[88:], crc32.ChecksumIEEE(entries))
		le.PutUint32(h[16:], crc32.ChecksumIEEE(h[:92]))
		write(table, entries)
		write(lba, h)
	}
	header(1, blocks-1, 2)
	header(blocks-1, 1, blocks-33)
}
