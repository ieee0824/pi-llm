// Package boot provides the launch and verification path for the pinned
// Qwen4 joint-dot experiment. Routine generation never calls this package.
package boot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const pageFile = "nuc/src/qwen4/pages.sha256"

type model struct {
	files [3]*os.File
	table []byte
}

func manifest(root string) ([]byte, error) {
	table, err := os.ReadFile(filepath.Join(root, pageFile))
	if err != nil {
		return nil, err
	}
	if len(table) != 32*q4.Pages || q4.Digest(table) != q4.PageSHA {
		return nil, errors.New("different Q4 page manifest")
	}
	return table, nil
}
func cacheDevice() (uint64, error) {
	m, err := os.Lstat("/Volumes/Cache")
	if err != nil {
		return 0, err
	}
	parent, err := os.Stat("/Volumes")
	if err != nil {
		return 0, err
	}
	dev := m.Sys().(*syscall.Stat_t).Dev
	if !m.IsDir() || dev == parent.Sys().(*syscall.Stat_t).Dev {
		return 0, errors.New("Cache is not mounted")
	}
	return uint64(dev), nil
}
func openModel(folder string, table []byte, physical bool) (*model, error) {
	var dev uint64
	if physical {
		var err error
		dev, err = cacheDevice()
		if err != nil {
			return nil, err
		}
	}
	m := &model{table: table}
	for i, shard := range q4.Shards {
		f, err := os.OpenFile(filepath.Join(folder, q4.ShardName(i)), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			m.close()
			return nil, err
		}
		m.files[i] = f
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != shard.Size || physical && uint64(info.Sys().(*syscall.Stat_t).Dev) != dev {
			m.close()
			return nil, fmt.Errorf("wrong Q4 shard %d", i+1)
		}
	}
	return m, nil
}
func (m *model) close() {
	for _, f := range m.files {
		if f != nil {
			f.Close()
		}
	}
}

func length(i int) int {
	if i < 0 || i >= q4.Pages {
		return 0
	}
	return min(q4.PageSize, q4.ModelSize-i*q4.PageSize)
}
func (m *model) page(i int, buf []byte) ([]byte, error) {
	n := length(i)
	if n == 0 || len(buf) < n || len(m.table) != q4.Pages*sha256.Size {
		return nil, errors.New("invalid Q4 page or manifest")
	}
	page := buf[:n]
	left := page
	offset := int64(i * q4.PageSize)
	for j, shard := range q4.Shards {
		if offset >= shard.Size {
			offset -= shard.Size
			continue
		}
		k := min(int64(len(left)), shard.Size-offset)
		if _, err := m.files[j].ReadAt(left[:k], offset); err != nil {
			return nil, fmt.Errorf("read shard %d: %w", j+1, err)
		}
		left = left[k:]
		if len(left) == 0 {
			break
		}
		offset = 0
	}
	digest := sha256.Sum256(page)
	if len(left) != 0 || !bytes.Equal(digest[:], m.table[32*i:32*i+32]) {
		return nil, fmt.Errorf("incorrect data for Q4 page %d", i)
	}
	return page, nil
}

// The complete header digests pin metadata, vocabulary and every tensor
// name/type/shape. Recompute page crossings independently from the GGUF v3
// descriptors, without materializing the tokenizer strings.
var headers = []struct {
	n   int
	sha string
}{
	{10948032, q4.Shards[0].SHA},
	{8768, "8997b125ab7eebbbb664f99274176314c90dca06279f2e851c4c6a39edb38eb4"},
	{48032, "728d32bd36b902bee3faf72e39c0a6eedaa6566372dd6336dde6015ed840395b"},
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) take(n uint64) []byte {
	if r.err != nil || n > uint64(len(r.b)) {
		r.err = io.ErrUnexpectedEOF
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}
func (r *reader) u32() uint32 {
	v := r.take(4)
	if r.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint32(v)
}
func (r *reader) u64() uint64 {
	v := r.take(8)
	if r.err != nil {
		return 0
	}
	return binary.LittleEndian.Uint64(v)
}
func (r *reader) skipValue() {
	kind, n := r.u32(), uint64(1)
	if kind == 9 {
		kind, n = r.u32(), r.u64()
	}
	sizes := [...]uint64{1, 1, 2, 2, 4, 4, 4, 1, 0, 0, 8, 8, 8}
	switch {
	case n > 1_000_000 || kind >= uint32(len(sizes)) || kind == 9:
		r.err = errors.New("unsupported GGUF metadata")
	case kind == 8:
		for i := uint64(0); i < n && r.err == nil; i++ {
			r.take(r.u64())
		}
	default:
		r.take(n * sizes[kind])
	}
}

type tensor struct {
	start, size, row uint64
	kind             uint32
	name             string
	dims             [3]uint64
}

func tensors(raw []byte, size uint64) ([]tensor, error) {
	r := reader{b: raw}
	if string(r.take(4)) != "GGUF" || r.u32() != 3 {
		return nil, errors.New("expected GGUF v3")
	}
	nt, nk := r.u64(), r.u64()
	if nt > 882 || nk > 128 {
		return nil, errors.New("unexpected GGUF counts")
	}
	for range nk {
		r.take(r.u64())
		r.skipValue()
	}
	layout := map[uint32][2]uint64{0: {1, 4}, 8: {32, 34}, 12: {256, 144}, 20: {32, 18}, 30: {1, 2}}
	var ts []tensor
	for range nt {
		name := string(r.take(r.u64()))
		rank := r.u32()
		if rank < 1 || rank > 3 {
			return nil, errors.New("wrong tensor rank")
		}
		dim := [3]uint64{1, 1, 1}
		for i := range rank {
			dim[i] = r.u64()
		}
		k, off := r.u32(), r.u64()
		fmtInfo, ok := layout[k]
		if !ok || name == "" || dim[0] > size || off > size || off%32 != 0 || slices.Min(dim[:]) == 0 || dim[0]%fmtInfo[0] != 0 {
			return nil, errors.New("wrong tensor descriptor")
		}
		row := dim[0] / fmtInfo[0] * fmtInfo[1]
		if row == 0 || row > size/dim[1]/dim[2] {
			return nil, errors.New("invalid tensor size")
		}
		ts = append(ts, tensor{uint64(len(raw)) + off, row * dim[1] * dim[2], row, k, name, dim})
	}
	if r.err != nil || len(r.b) > 31 || !bytes.Equal(r.b, make([]byte, len(r.b))) {
		return nil, errors.New("GGUF header length")
	}
	slices.SortFunc(ts, func(a, b tensor) int { return int(a.start) - int(b.start) })
	cursor := uint64(len(raw))
	for _, t := range ts {
		if t.start != cursor || cursor > size || t.size > size-cursor {
			return nil, errors.New("tensor gap, overlap, or overflow")
		}
		cursor += (t.size + 31) &^ 31
	}
	if cursor != size {
		return nil, errors.New("GGUF tensor end")
	}
	return ts, nil
}
func (m *model) layout(out io.Writer) error { return m.inspect(out, nil) }
func (m *model) inspect(out io.Writer, cat catalogue) error {
	var offset uint64
	counts := map[uint32]int{}
	nt := 0
	for i, h := range headers {
		raw := make([]byte, h.n)
		if _, err := m.files[i].ReadAt(raw, 0); err != nil {
			return err
		}
		if q4.Digest(raw) != h.sha {
			return fmt.Errorf("different GGUF header %d", i+1)
		}
		size := uint64(q4.Shards[i].Size)
		ts, err := tensors(raw, size)
		if err != nil {
			return err
		}
		nt += len(ts)
		for _, t := range ts {
			start := offset + t.start
			if cat != nil {
				if err := cat.add(t, start); err != nil {
					return err
				}
			}
			for page := (start/q4.PageSize + 1) * q4.PageSize; page < start+t.size; page += q4.PageSize {
				if (page-start)%t.row != 0 {
					counts[t.kind]++
				}
			}
		}
		offset += size
	}
	if nt != 882 || offset != q4.ModelSize || len(counts) != 4 || counts[12] != 242 || counts[20] != 153 || counts[8] != 43 || counts[30] != 5 {
		return errors.New("GGUF page boundary mismatch")
	}
	fmt.Fprintf(out, "443 rows crossing EFI pages [('BF16', %d), ('IQ4_NL', %d), ('Q4_K', %d), ('Q8_0', %d)]\n", counts[30], counts[20], counts[12], counts[8])
	return nil
}

func checkPages(ctx context.Context, folder, path string, create bool, out io.Writer) error {
	m, err := openModel(folder, nil, false)
	if err != nil {
		return err
	}
	defer m.close()
	if err = m.layout(out); err != nil {
		return err
	}
	buf := make([]byte, q4.PageSize)
	page := sha256.New()
	left := q4.PageSize
	for i, shard := range q4.Shards {
		full := sha256.New()
		both := io.MultiWriter(page, full)
		for size := int(shard.Size); size > 0; {
			if err = ctx.Err(); err != nil {
				return err
			}
			n := min(q4.FrameSize, left, size)
			if _, err = io.ReadFull(m.files[i], buf[:n]); err != nil {
				return err
			}
			if _, err = both.Write(buf[:n]); err != nil {
				return err
			}
			size -= n
			left -= n
			if left == 0 {
				m.table = page.Sum(m.table)
				page.Reset()
				left = q4.PageSize
			}
		}
		if n, e := m.files[i].Read(buf[:1]); n != 0 || e != io.EOF || fmt.Sprintf("%x", full.Sum(nil)) != shard.SHA {
			return fmt.Errorf("invalid %s", q4.ShardName(i))
		}
		fmt.Fprintln(out, "file verified", q4.ShardName(i), shard.SHA)
	}
	if left != q4.PageSize {
		m.table = page.Sum(m.table)
	}
	if len(m.table) != q4.Pages*32 || q4.Digest(m.table) != q4.PageSHA {
		return errors.New("unexpected page digests")
	}
	for _, i := range []int{0, 64, int((q4.Shards[0].Size + q4.Shards[1].Size) / q4.PageSize), q4.Pages - 1} {
		if _, err = m.page(i, buf); err != nil {
			return err
		}
	}
	if create {
		if err = q4.WriteNew(path, m.table); err != nil {
			return err
		}
	} else {
		saved, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(m.table, saved) {
			return errors.New("wrong page manifest")
		}
	}
	_, err = fmt.Fprintln(out, q4.Pages, "pages", q4.ModelSize, "bytes", q4.PageSHA)
	return err
}
