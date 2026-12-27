package qwen

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
)

func TestReadShard(t *testing.T) {
	// The layout, header and physical tensor orders may all differ.
	const header = `{"a":{"dtype":"BF16","shape":[2],"data_offsets":[4,8]},"b":{"dtype":"BF16","shape":[1,2],"data_offsets":[0,4]},"__metadata__":{"format":"pt"}}`
	blob := LE.AppendUint64(nil, uint64(len(header)))
	blob = append(blob, header...)
	blob = append(blob, 0, 0x40, 0, 0xbf, 0x80, 0x3f, 0x80, 0xbf)
	tensors := []Tensor{{Key: "a", Rows: 2}, {Key: "b", Rows: 1, Cols: 2}}
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	m := make(Model)
	if err := readShard(bytes.NewReader(blob), hash(blob), tensors, m); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(m["a"], []float32{1, -1}) || !slices.Equal(m["b"], []float32{2, -0.5}) {
		t.Fatal(m)
	}
	for _, tc := range []struct{ from, to string }{
		{"BF16", "FP16"}, {"[4,8]", "[2,6]"}, {"[4,8]", "[6,9]"}, {"[4,8]", "[5,9]"},
		{"[1,2]", "[2,1]"}, {`"a"`, `"c"`},
	} {
		altered := bytes.Replace(blob, []byte(tc.from), []byte(tc.to), 1)
		if err := readShard(bytes.NewReader(altered), hash(altered), tensors, make(Model)); err == nil {
			t.Fatal("accepted", tc)
		}
	}
	for _, b := range [][]byte{blob[:3], blob[:18], blob[:len(blob)-1], append(slices.Clone(blob), 0), LE.AppendUint64(nil, 1<<33)} {
		if err := readShard(bytes.NewReader(b), hash(b), tensors, make(Model)); err == nil {
			t.Fatal("accepted malformed shard")
		}
	}
	if err := readShard(bytes.NewReader(blob), hash(blob), tensors[:1], make(Model)); err == nil {
		t.Fatal("accepted extra tensor")
	}
	if err := readShard(bytes.NewReader(blob), Source3BSHA, tensors, make(Model)); err == nil {
		t.Fatal("accepted hash mismatch")
	}
}
