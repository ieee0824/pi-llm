//go:build sarafm

package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

func zeroRejectBoot(variant, want string) {
	model := ""
	if variant == "corrupt" {
		// Modify a throwaway copy. QEMU reset can restore a ROM loader's
		// contents over a second, overlapping loader device.
		src, err := os.Open(zeroBoot + "/model.sfm")
		check(err)
		defer src.Close()
		dst, err := os.CreateTemp(zeroDir, "corrupt-*.sfm")
		check(err)
		model = dst.Name()
		defer os.Remove(model)
		defer dst.Close()
		n, err := io.Copy(dst, src)
		check(err)
		var b [1]byte
		_, err = dst.ReadAt(b[:], n-1)
		check(err)
		b[0] ^= 1
		_, err = dst.WriteAt(b[:], n-1)
		check(err)
		check(dst.Sync())
	}
	vm := zeroStart(model, 2*time.Minute)
	defer vm.close()
	require(strings.HasPrefix(vm.line(), "SARA ZERO "), "no boot")
	line := vm.line()
	require(strings.HasPrefix(line, "ERROR ") && strings.Contains(line, want), "unexpected error %s", line)
	fmt.Printf("PASS boot_%s\n", variant)
}

func zeroVerify(args []string) {
	require(len(args) == 0, "zero-negative takes no arguments")
	zeroRejectBoot("missing", "model header")
	zeroRejectBoot("corrupt", "model crc32")
	v := zeroStart(zeroBoot+"/model.sfm", 5*time.Minute)
	defer v.close()
	v.ready()
	for _, sample := range []struct{ wire, want string }{
		{"bad", "format"},
		{"1 ", "prompt"},
		{"1 \xff", "utf8"},
		{"1 ▁", "prompt"},
		{"1024 猫", "context"},
		{"1 " + strings.Repeat("a", 4102), "line length"},
	} {
		v.send(sample.wire)
		require(v.line() == "REJECT "+sample.want && v.line() == "READY", "did not recover from %s", sample.want)
	}
	tok := newTextModel()
	for _, ending := range []string{"\r", "\r\n", "\n"} {
		_, e := io.WriteString(v.in, "0 改行"+ending)
		check(e)
		require(slices.Equal(zeroInput(v.line()), promptIDs(tok, "改行")), "line ending %q", ending)
		require(v.line() == "DONE" && v.line() == "READY", "framing")
	}
	fmt.Println("PASS line_endings=3")
	for _, p := range []string{"  東京  A 🍣 ", "𠮷野家\t🌙", "テスト\U0010FFFF", "x\\y", "１分で読む本。"} {
		v.send("0 " + p)
		require(slices.Equal(zeroInput(v.line()), promptIDs(tok, p)), "tokenizer mismatch %q", p)
		require(v.line() == "DONE" && v.line() == "READY", "guest not responsive")
	}
	fmt.Println("PASS invalid_requests=6 tokenizers=5")
	v.send("!")
	for _, i := range []int{50, 100, 150, 200, 250, 300, 339} {
		require(v.line() == fmt.Sprintf("AUDIT %d", i), "archive audit")
	}
	require(v.line() == "DONE" && v.line() == "READY", "audit incomplete")
	fmt.Println("PASS decoded_frames=339/339")
}

func init() { actions["zero-negative"] = zeroVerify }
