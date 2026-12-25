// Verify that a device trace came from the intended kernel. For the
// experimental programs also match the raw assembled code to the image.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func file(name string) []byte {
	b, e := os.ReadFile(name)
	if e != nil {
		panic(e)
	}
	return b
}
func code(name string) []byte {
	src := file(filepath.Join("ja/sarashina", "gemv4qwen"+name+".inc"))
	var b []byte
	for _, v := range strings.Fields(string(src)) {
		n, err := strconv.ParseUint(strings.TrimSuffix(v, ","), 0, 32)
		if err != nil {
			panic(err)
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(n))
	}
	if len(b) == 0 || len(b)%8 != 0 {
		panic("bad program")
	}
	return b
}
func main() {
	if len(os.Args) < 2 {
		panic("usage: image kernel.img [program ...]")
	}
	b := file(os.Args[1])
	for _, name := range os.Args[2:] {
		p := code(name)
		i := bytes.Index(b, p)
		if i < 0 || i%8 != 0 || bytes.Count(b, p) != 1 {
			panic("missing, unaligned or duplicate program " + name)
		}
		fmt.Fprintf(os.Stderr, "%s offset=%d bytes=%d\n", name, i, len(p))
	}
	fmt.Fprintf(os.Stderr, "kernel_bytes=%d sha256=%x\n", len(b), sha256.Sum256(b))
	fmt.Printf("%08x\n", crc32.ChecksumIEEE(b))
}
