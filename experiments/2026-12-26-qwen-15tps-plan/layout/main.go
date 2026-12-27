// Report each RAM image's actual firmware footprint, including linker
// alignment and NOLOAD sections. This is static accounting, not a stack
// high-water measurement. The 8 MiB dev staging area is not a second model.
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
)

const (
	start      = 0x8000     // link.ld and start.S
	model      = 0x05000000 // __model_start, initial stack pointer
	staging    = 0x17800000 // ja/sarashina/src/dev.rs
	payloadEnd = 384 << 20
	modelBytes = 309012032
	modelCRC   = 0xbe34a60c
)

type layout struct {
	image, bss, work, end uint64
}

func (m layout) validate() error {
	// Check bounds before subtracting unsigned addresses.
	switch {
	case m.image < 28 || m.image > payloadEnd-staging:
		return fmt.Errorf("image outside RAM transfer window")
	case m.end < start+m.image || m.end >= model-(1<<20):
		return fmt.Errorf("invalid low memory or insufficient reserved stack")
	case m.bss == 0 || m.work == 0 || m.bss > m.end-start-m.image || m.work > m.end-start-m.image-m.bss:
		return fmt.Errorf("overlapping or missing NOLOAD regions")
	}
	return nil
}

func header(img []byte) bool {
	return len(img) >= 28 && string(img[4:12]) == "PILLMDEV" &&
		binary.LittleEndian.Uint32(img[12:16]) == modelBytes &&
		binary.LittleEndian.Uint32(img[16:20]) == modelCRC &&
		string(img[24:28]) == "QW41"
}

// Check every allocated section. The last initialized byte and any gaps
// have to agree with the actual file independently of the symbol table.
func inspect(img []byte, f *elf.File) (layout, error) {
	if !header(img) || f.Machine != elf.EM_ARM || f.Entry != start || f.Class != elf.ELFCLASS32 || f.Data != elf.ELFDATA2LSB {
		return layout{}, fmt.Errorf("not a QW41 ARM dev image")
	}
	syms, err := f.Symbols()
	if err != nil {
		return layout{}, err
	}
	addresses := map[string]uint64{}
	for _, s := range syms {
		switch s.Name {
		case "_start", "__bss_start", "__bss_end", "__runtime_end", "__model_start":
			addresses[s.Name] = s.Value
		}
	}
	if addresses["_start"] != start || addresses["__model_start"] != model {
		return layout{}, fmt.Errorf("unexpected load addresses")
	}
	m := layout{image: uint64(len(img)), end: addresses["__runtime_end"]}
	if m.image > payloadEnd-staging {
		return layout{}, fmt.Errorf("image overflow")
	}
	expect := make([]byte, len(img))
	var loaded, hi uint64
	for _, s := range f.Sections {
		if s.Flags&elf.SHF_ALLOC == 0 || s.Size == 0 {
			continue
		}
		if s.Addr < start || s.Addr < hi || s.Addr >= model || s.Size > model-s.Addr {
			return layout{}, fmt.Errorf("unexpected address for %s", s.Name)
		}
		hi = s.Addr + s.Size
		if s.Type == elf.SHT_NOBITS {
			switch s.Name {
			case ".bss":
				if s.Addr != addresses["__bss_start"] || hi != addresses["__bss_end"] || s.Addr < start+m.image {
					return layout{}, fmt.Errorf("bad bss addresses")
				}
				m.bss = s.Size
			case ".sara_work":
				if m.bss == 0 || hi != m.end {
					return layout{}, fmt.Errorf("bad work area")
				}
				m.work = s.Size
			default:
				return layout{}, fmt.Errorf("unknown NOLOAD section %s", s.Name)
			}
			continue
		}
		if hi-start > m.image || s.Type != elf.SHT_PROGBITS {
			return layout{}, fmt.Errorf("bad section %s", s.Name)
		}
		data, err := s.Data()
		if err != nil {
			return layout{}, err
		}
		copy(expect[s.Addr-start:hi-start], data)
		loaded = hi - start
	}
	if loaded != m.image || !bytes.Equal(img, expect) {
		return layout{}, fmt.Errorf("kernel.img does not match ELF")
	}
	return m, m.validate()
}

func report(dir string) error {
	img, err := os.ReadFile(filepath.Join(dir, "boot", "kernel.img"))
	if err != nil {
		return err
	}
	f, err := elf.Open(filepath.Join(dir, "kernel.elf"))
	if err != nil {
		return err
	}
	defer f.Close()
	m, err := inspect(img, f)
	if err != nil {
		return err
	}
	text := f.Section(".text")
	if text == nil || text.Addr != start || text.Size == 0 || text.Size > m.image || text.Flags&elf.SHF_EXECINSTR == 0 {
		return fmt.Errorf("missing executable .text at start of image")
	}
	extra := "unknown"
	if data, err := os.ReadFile(filepath.Join(dir, "features.txt")); err == nil {
		name, tail, ok := strings.Cut(strings.TrimSpace(string(data)), ",qwen-penalty")
		if !ok || !strings.HasPrefix(name, "qwen-") || strings.ContainsAny(tail, "\t \r\n") || (tail != "" && !strings.HasPrefix(tail, ",qwen-")) {
			return fmt.Errorf("unexpected QW41 feature list")
		}
		extra = strings.TrimPrefix(tail, ",")
		if extra == "" {
			extra = "-"
		}
	} else if !os.IsNotExist(err) {
		return err
	} else if filepath.Base(dir) == "old" && crc32.ChecksumIEEE(img) == 0x616d01b8 {
		extra = "-"
	}
	fmt.Printf("%s\t%08x\t%x\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%x\t%s\n",
		filepath.Base(dir), crc32.ChecksumIEEE(img), sha256.Sum256(img), m.image, m.bss, m.work,
		m.end-start-m.image-m.bss-m.work, m.end-start, m.end, model-m.end, modelBytes, staging-model-modelBytes, payloadEnd-staging-m.image,
		text.Size, sha256.Sum256(img[:text.Size]), extra)
	return nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: layout image-directory ...")
		os.Exit(2)
	}
	fmt.Println("variant\tcrc\tsha256\timage_B\tbss_B\twork_B\tpadding_B\tlow_B\tend_address\tstack_gap_B\tmodel_B\tmodel_gap_B\tstaging_gap_B\ttext_B\ttext_sha256\tfeatures_after_penalty")
	for _, dir := range os.Args[1:] {
		if err := report(dir); err != nil {
			fmt.Fprintln(os.Stderr, dir, err)
			os.Exit(1)
		}
	}
}
