package main

import (
	"bytes"
	"context"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Q35 maps [0,2 GiB) directly, leaves a hole up to 4 GiB and resumes
// from offset 2 GiB. Two equal NUMA regions occupy consecutive offsets.
// The EFI application does not know or select a host filename.
func nucBankRead(files [2]*os.File, size int64, addr int64, want int, data []byte) error {
	const gib = 1 << 30
	off := addr
	if addr >= 4*gib {
		off -= 2 * gib
	} else if addr+int64(len(data)) > 2*gib {
		return fmt.Errorf("PCI hole at %#x", addr)
	}
	if addr <= 0 || addr%4096 != 0 || off/size != int64(want) || off%size+int64(len(data)) > size {
		return fmt.Errorf("unexpected bank %d address %#x", want, addr)
	}
	off %= size
	if _, err := files[want].ReadAt(data, off); err != nil {
		return err
	}
	control := make([]byte, len(data))
	if _, err := files[1-want].ReadAt(control, off); err != nil {
		return err
	}
	if bytes.Equal(control, data) {
		return fmt.Errorf("ambiguous bank at offset %#x", off)
	}
	return nil
}

// Invert placement on the host. The two contiguous reference streams are
// formed from the original code and scale planes, not from the guest's map.
func nucBankCheck(data []byte, addr int64, rule string, refs [2][]byte) error {
	var used [2]int
	for i := 0; i < len(data); i += 64 {
		worker := 0
		a := uint64(addr) + uint64(i)
		switch rule {
		case "Linear", "Pair":
			if i >= len(data)/2 {
				worker = 1
			}
		case "Bit6":
			worker = int((a / 64) % 2)
		case "Xor8":
			worker = bits.OnesCount64(a&0x20d00) % 2
		default:
			return fmt.Errorf("unknown placement %s", rule)
		}
		off := used[worker]
		if off+64 > len(refs[worker]) || !bytes.Equal(data[i:i+64], refs[worker][off:off+64]) {
			return fmt.Errorf("%s mismatch at output line %d, worker %d consumed %d bytes", rule, i/64, worker, off)
		}
		used[worker] += 64
	}
	if used[0] != len(refs[0]) || used[1] != len(refs[1]) {
		return fmt.Errorf("incomplete placement %v", used)
	}
	return nil
}

func TestNucBanks(t *testing.T) {
	n := 0
	switch os.Getenv("NUC_BANK_TEST") {
	case "dev":
		n = 1
	case "1":
		n = 3
	default:
		t.Skip("make nuc-banks runs the two-backend test")
	}
	t.Chdir("../..")
	g, b := nucGateBytes(t)
	c := g.Scales - g.Off
	var refs [2][]byte
	for i := range refs {
		refs[i] = append(refs[i], b[i*c/2:(i+1)*c/2]...)
		refs[i] = append(refs[i], b[c+i*(len(b)-c)/2:c+(i+1)*(len(b)-c)/2]...)
	}
	for run := 1; run <= n; run++ {
		t.Run(fmt.Sprintf("boot-%d", run), func(t *testing.T) {
			mib := 32768
			if n == 1 {
				mib = 3072
			}
			vm := nucVM{ram: mib * 2, cpus: 4, config: "banks", model: nucModel}
			dir, err := os.MkdirTemp("build/nuc", "backends-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			size := int64(mib) << 20
			var files [2]*os.File
			for i := range files {
				vm.banks[i] = filepath.Join(dir, fmt.Sprintf("ram%d", i))
				f, err := os.OpenFile(vm.banks[i], os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err := f.Truncate(size); err != nil {
					t.Fatal(err)
				}
				files[i] = f
			}
			var log strings.Builder
			fmt.Fprintf(&log, "two backends %d MiB each\n", mib)
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			data := make([]byte, len(b))
			err = vm.run(ctx, &log, nil, func(l *nucLink) error {
				for i, want := range []string{"Linear", "Bit6", "Xor8", "Linear", "Bit6", "Xor8", "Pair"} {
					s, err := l.read()
					if err != nil {
						return err
					}
					f := strings.Fields(s)
					pair := want == "Pair"
					if (pair && len(f) != 4) || (!pair && len(f) != 3) || f[0] != "SNAP" || f[1] != want {
						return fmt.Errorf("unexpected snapshot %.128q", s)
					}
					addr, err := strconv.ParseInt(f[2], 0, 64)
					if err != nil {
						return err
					}
					if pair {
						other, err := strconv.ParseInt(f[3], 0, 64)
						if err != nil {
							return err
						}
						if err := nucBankRead(files, size, addr, 0, data[:len(data)/2]); err != nil {
							return err
						}
						if err := nucBankRead(files, size, other, 1, data[len(data)/2:]); err != nil {
							return err
						}
					} else if err := nucBankRead(files, size, addr, i/3, data); err != nil {
						return err
					}
					if err := nucBankCheck(data, addr, want, refs); err != nil {
						return err
					}
					fmt.Fprintf(&log, "%s verified=%d lines bytes=%d\n", s, len(data)/64, len(data))
					if err := l.send("NEXT\n"); err != nil {
						return err
					}
				}
				return l.expect("BYE")
			})
			t.Log("\n" + log.String())
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(log.String(), "NUC PASS\n") {
				t.Fatal("no completion")
			}
		})
	}
}
