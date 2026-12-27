package qwen

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// The 3B snapshot splits its BF16 weights across two shards. Index entries
// are checked against these names and never used to construct paths.
const (
	Index3SHA   = "7b85f79fd7612df2e5d7f03d7f92d65c8967f790a331146ca7f45658823060d3"
	Shard3A     = "model-00001-of-00002.safetensors"
	Shard3B     = "model-00002-of-00002.safetensors"
	Source3ASHA = "5b684409377e037e5ed75d680a070126e841dab17e8cb9a818868deadf01ab39"
	Source3BSHA = "8bc5227aae6174eaf0b589fd4fbeb0de046a1fc951a67f2d2538acad811e1068"
)

func (p Profile) Original(dir string) (Model, error) {
	layout := p.Layout()
	files := []string{"model.safetensors"}
	hashes := []string{SourceSHA}
	var index struct {
		Metadata struct {
			Size int64 `json:"total_size"`
		} `json:"metadata"`
		Map map[string]string `json:"weight_map"`
	}
	if p == Coder15 {
		hashes[0] = Source15SHA
	} else if p == Coder3 {
		files = []string{Shard3A, Shard3B}
		hashes = []string{Source3ASHA, Source3BSHA}
		data, err := CheckFile(filepath.Join(dir, "model.safetensors.index.json"), Index3SHA)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &index); err != nil {
			return nil, err
		}
		var total int64
		for _, t := range layout {
			total += 2 * int64(t.Rows) * int64(max(1, t.Cols))
			if !slices.Contains(files, index.Map[t.Key]) {
				return nil, fmt.Errorf("unknown shard for %s", t.Key)
			}
		}
		if index.Metadata.Size != total || len(index.Map) != len(layout) {
			return nil, errors.New("wrong 3B weight index")
		}
	}
	m := make(Model, len(layout))
	for i, name := range files {
		var tensors []Tensor
		for _, t := range layout {
			if index.Map == nil || index.Map[t.Key] == name {
				tensors = append(tensors, t)
			}
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		err = readShard(f, hashes[i], tensors, m)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return m, nil
}

// Stream in file order so the dense reference doesn't also retain several
// GiB of input bytes. Only fixed profile dimensions control allocations.
// Offsets in the first 3B shard extend beyond 4 GiB.
func readShard(src io.Reader, sha string, tensors []Tensor, m Model) error {
	h := sha256.New()
	r := io.TeeReader(src, h)
	var size [8]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return err
	}
	n := LE.Uint64(size[:])
	if n == 0 || n > 1<<20 {
		return errors.New("invalid safetensors header size")
	}
	header := make([]byte, n)
	if _, err := io.ReadFull(r, header); err != nil {
		return err
	}
	var ts map[string]json.RawMessage
	if err := json.Unmarshal(header, &ts); err != nil {
		return err
	}
	delete(ts, "__metadata__")
	if len(ts) != len(tensors) {
		return errors.New("unexpected tensor count")
	}
	type span struct {
		key        string
		start, end int64
	}
	var spans []span
	for _, t := range tensors {
		var info struct {
			Dtype   string
			Shape   []int
			Offsets [2]int64 `json:"data_offsets"`
		}
		if err := json.Unmarshal(ts[t.Key], &info); err != nil {
			return fmt.Errorf("%s: %w", t.Key, err)
		}
		shape := []int{t.Rows}
		if t.Cols > 0 {
			shape = append(shape, t.Cols)
		}
		start, end := info.Offsets[0], info.Offsets[1]
		if info.Dtype != "BF16" || !slices.Equal(info.Shape, shape) || start < 0 || end <= start || end-start != 2*int64(t.Rows)*int64(max(1, t.Cols)) {
			return fmt.Errorf("wrong tensor %s", t.Key)
		}
		spans = append(spans, span{t.Key, start, end})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var off int64
	buf := make([]byte, 1<<20)
	for _, s := range spans {
		if s.start != off {
			return fmt.Errorf("noncontiguous tensor %s", s.key)
		}
		x := make([]float32, (s.end-s.start)/2)
		for chunk := range slices.Chunk(x, len(buf)/2) {
			raw := buf[:len(chunk)*2]
			if _, err := io.ReadFull(r, raw); err != nil {
				return err
			}
			for j := range chunk {
				chunk[j] = math.Float32frombits(uint32(LE.Uint16(raw[2*j:])) << 16)
			}
		}
		m[s.key] = x
		off = s.end
	}
	if _, err := io.ReadFull(r, buf[:1]); err != io.EOF {
		return errors.New("unexpected trailing data or read error")
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != sha {
		return errors.New("unexpected SHA256")
	}
	return nil
}
