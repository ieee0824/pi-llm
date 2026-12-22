// Package saralog handles a fixed preallocated SARAQPU.LOG. It has no
// filesystem or USB access. Each row maps to one verified FAT32 cluster.
package saralog

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"
)

const (
	Slots  = 20
	Size   = 8192
	Model  = 0x96b9bf49
	header = 24
)

func Blank() []byte {
	b := make([]byte, Slots*Size)
	for i := 0; i < len(b); i += 512 {
		copy(b[i:], "SQARM001")
		binary.LittleEndian.PutUint32(b[i+8:], uint32(i/512))
		binary.LittleEndian.PutUint32(b[i+12:], Model)
	}
	return b
}

type Record struct {
	Text   string
	Failed bool
}

// Read rejects torn writes, gaps and extra data following a failure.
// A genuine failed self-test is returned with its diagnostic payload.
func Read(raw []byte) ([]Record, error) {
	blank := Blank()
	if len(raw) != len(blank) {
		return nil, fmt.Errorf("journal size %d", len(raw))
	}
	var out []Record
	le := binary.LittleEndian
	for i := 0; i < Slots; i++ {
		b := raw[i*Size : (i+1)*Size]
		if bytes.Equal(b, blank[i*Size:(i+1)*Size]) {
			continue
		}
		failed := string(b[:8]) == "SQFAIL01"
		length := le.Uint32(b[16:])
		sum := crc32.Update(crc32.ChecksumIEEE(b[:20]), crc32.IEEETable, b[header:])
		if i != len(out) || (i > 0 && out[i-1].Failed) || (!failed && string(b[:8]) != "SQDONE01") ||
			le.Uint32(b[8:]) != uint32(i) || le.Uint32(b[12:]) != Model ||
			length == 0 || length > Size-header || le.Uint32(b[20:]) != sum ||
			!bytes.Equal(b[header+length:], make([]byte, Size-header-length)) {
			return nil, fmt.Errorf("invalid log slot %d", i)
		}
		text := strings.ReplaceAll(string(b[header:header+length]), "\r\n", "\n")
		if !strings.HasPrefix(text, fmt.Sprintf("SLOT %d ", i)) || !strings.HasSuffix(text, "[done]\n") ||
			strings.Contains(text, "\nERROR ") != failed {
			return nil, fmt.Errorf("invalid transcript in slot %d", i)
		}
		out = append(out, Record{text, failed})
	}
	return out, nil
}
