package saralog

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"testing"
)

func add(raw []byte, i int, failed bool) {
	b := raw[i*Size : (i+1)*Size]
	clear(b)
	tag, msg := "SQDONE01", ""
	if failed {
		tag = "SQFAIL01"
		msg = "ERROR qpu-init\r\n"
	}
	copy(b, tag)
	le := binary.LittleEndian
	le.PutUint32(b[8:], uint32(i))
	le.PutUint32(b[12:], Model)
	n := copy(b[header:], fmt.Sprintf("SLOT %d usb_stage=2 start_us=100\n%s[done]\n", i, msg))
	le.PutUint32(b[16:], uint32(n))
	le.PutUint32(b[20:], crc32.ChecksumIEEE(append(append([]byte{}, b[:20]...), b[header:]...)))
}

func TestTaggedRecords(t *testing.T) {
	b := Blank()
	if r, e := Read(b); e != nil || len(r) != 0 {
		t.Fatal("blank", e)
	}
	add(b, 0, false)
	add(b, 1, true)
	if r, e := Read(b); e != nil || len(r) != 2 || !r[1].Failed {
		t.Fatal("failure payload", e)
	}
	add(b, 2, false)
	if _, e := Read(b); e == nil {
		t.Fatal("continued after failure")
	}
	add(b, 1, false)
	for _, j := range []int{0, 8, 12, 16, 20, 25, Size - 1, Size*2 + 512, len(b) - 1} {
		b[j] ^= 1
		if _, e := Read(b); e == nil {
			t.Fatal("accepted damage", j)
		}
		b[j] ^= 1
	}
	if _, e := Read(b[:len(b)-512]); e == nil {
		t.Fatal("short file")
	}
	add(b, 4, false)
	if _, e := Read(b); e == nil {
		t.Fatal("gap")
	}
	for i := 3; i < Slots; i++ {
		add(b, i, false)
	}
	if r, e := Read(b); e != nil || len(r) != Slots {
		t.Fatal("complete", e)
	}
}
