package main

import (
	"encoding/binary"
	"testing"
)

func TestLayoutLimits(t *testing.T) {
	good := layout{7194332, 85800, 73959616, 81287168}
	if err := good.validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []layout{
		{27, 1, 2, 0x100000}, {payloadEnd - staging + 1, 8, 8, model - (2 << 20)},
		{4096, 256, 32, model - (1 << 20)}, {4096, 128, 256, start + 4096 + 383},
		{4096, ^uint64(0), 64, start + 4096 + 256}, {4096, 64, ^uint64(0), start + 4096 + 256},
		{4096, 64, 64, start - 4}, {4096, 64, 0, start + 4096 + 64},
	} {
		if bad.validate() == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	edge := layout{payloadEnd - staging, 1, 1, model - (1 << 20) - 1}
	if err := edge.validate(); err != nil {
		t.Fatal(err)
	}
}

func TestHeader(t *testing.T) {
	a := make([]byte, 28)
	copy(a[4:], "PILLMDEV")
	binary.LittleEndian.PutUint32(a[12:], modelBytes)
	binary.LittleEndian.PutUint32(a[16:], modelCRC)
	copy(a[24:], "QW41")
	if !header(a) {
		t.Fatal("good header")
	}
	for i := range a {
		if header(a[:i]) {
			t.Fatalf("short at %d", i)
		}
		if i < 4 || (i >= 20 && i < 24) {
			continue
		}
		a[i] ^= 0x80
		if header(a) {
			t.Fatalf("mismatch at %d", i)
		}
		a[i] ^= 0x80
	}
}
