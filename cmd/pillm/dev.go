package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/qwen"
)

// The dev build is opt-in. The original sara-v1 firmware must never receive
// binary data; a new connection first verifies the advertised protocol.
const (
	devQwenKernelPath      = "build/qwen/boot/kernel.img"
	devQwenPenaltyPath     = "build/qwen-trio-penalty/boot/kernel.img"
	devQwenTunedPath       = "build/qwen-trio-tuned/boot/kernel.img"
	devQwenModelPath       = "build/qwen/boot/model.sfm"
	devKernelPath          = "build/sarashina/dev/boot/kernel.img"
	devKVKernelPath        = "build/sarashina/dev-kv2048/boot/kernel.img"
	devKVFastSimKernelPath = "build/sarashina/k8v7-fast/run/boot/kernel.img"
	devKVFastPiKernelPath  = "build/sarashina/k8v7-fast/pi/boot/kernel.img"
	devModelPath           = "build/sarashina/mixed/iso-direct-vocab.sfm"
	devKernelLimit         = 8 << 20
	devModelLimit          = 296 << 20
	devChunk               = 32768
)

func qwenProtocol(id string) bool {
	return id == "qwen-dev1" || id == "qwen-dev2" || id == "qwen-dev3"
}

func devProtocol(id string) bool {
	if qwenProtocol(id) {
		return true
	}
	version, ok := strings.CutPrefix(id, "sara-dev")
	return ok && len(version) == 1 && version[0] >= '1' && version[0] <= '9'
}

type devID struct{ size, crc uint32 }
type devImage struct {
	data                 []byte
	id, model            devID
	assets               string
	full, sdModel, delta bool
	planOnly, ifChanged  bool
	requireIdle          bool
	packed               bool
	layout               string
}

// Match bytes in the target image. The device independently checks its
// read-only table's size and CRC and finally checks the whole staged image.
type devSpan struct{ off, id, n, crc uint32 }

func (k devImage) spans(extra bool) []devSpan {
	var spans []devSpan
	for id, name := range []string{"names", "offsets", "scores", "hashes", "rope"} {
		path := filepath.Join(k.assets, name+".bin")
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > int64(len(k.data)) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || int64(len(data)) != info.Size() {
			continue
		}
		off := bytes.Index(k.data, data)
		if off < 0 {
			continue
		}
		spans = append(spans, devSpan{uint32(off), uint32(id), uint32(len(data)), crc32.ChecksumIEEE(data)})
	}
	if extra {
		// Match the 16-byte repr(C) headers emitted by DevTable. A
		// missing or ambiguous marker just makes that table literal.
		for i, tag := range []string{"PiDevScale7\x00", "PiDevIndex7\x00"} {
			at := bytes.Index(k.data, []byte(tag))
			if at < 32 || at+16 > len(k.data) || bytes.LastIndex(k.data, []byte(tag)) != at {
				continue
			}
			n := binary.LittleEndian.Uint32(k.data[at+12:])
			if n != [2]uint32{65536 * 4, 25 * 3 * (4 + 256*8)}[i] || int(n) > len(k.data)-at-16 {
				continue
			}
			off := at + 16
			spans = append(spans, devSpan{uint32(off), 5 + uint32(i), n, crc32.ChecksumIEEE(k.data[off : off+int(n)])})
		}
	}
	slices.SortFunc(spans, func(a, b devSpan) int { return int(a.off) - int(b.off) })
	for i := 1; i < len(spans); i++ {
		if spans[i-1].off+spans[i-1].n > spans[i].off {
			return nil
		}
	}
	return spans
}

func openDevImage(path string) (devImage, error) {
	var k devImage
	f, err := os.Open(path)
	if err != nil {
		return k, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return k, err
	}
	if !info.Mode().IsRegular() || info.Size() < 32 || info.Size() > devKernelLimit {
		return k, fmt.Errorf("invalid RAM kernel size %d", info.Size())
	}
	b := make([]byte, info.Size())
	if _, err = io.ReadFull(f, b); err != nil {
		return k, err
	}
	le := binary.LittleEndian
	if le.Uint32(b) != 0xea000003 || string(b[4:12]) != "PILLMDEV" {
		return k, fmt.Errorf("%s is not a Pi-LLM developer kernel (make sarashina-dev)", path)
	}
	k.model = devID{le.Uint32(b[12:]), le.Uint32(b[16:])}
	if k.model.size < 5 || k.model.size > devModelLimit {
		return k, fmt.Errorf("model exceeds RAM layout or header is invalid")
	}
	k.layout = "sfm2"
	if le.Uint32(b[20:]) == 0xea000000 {
		switch string(b[24:28]) {
		case "QW41":
			if k.model.size != qwen.Size {
				return k, fmt.Errorf("invalid QW41 model length")
			}
			k.layout = "qw41"
		case "P4V1":
			k.layout = "q4"
		case "P4V2":
			k.layout = "q4x16"
		case "P4V3":
			k.layout = "q4bits"
		default:
			return k, fmt.Errorf("unsupported packed model layout")
		}
		k.packed = k.layout != "qw41"
	}
	k.data = b
	k.assets = filepath.Join(filepath.Dir(path), "..", "assets")
	local := filepath.Clean(path)
	if filepath.IsAbs(path) {
		if cwd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(cwd, path); err == nil {
				local = rel
			}
		}
	}
	if local == devKVFastSimKernelPath || local == devKVFastPiKernelPath {
		// This build shares the 2048-row RoPE table with the original
		// K8V7 kernel. Never plan a shorter copy from 1024-row assets.
		k.assets = filepath.Join(filepath.Dir(devKVKernelPath), "..", "assets")
	} else if _, err := os.Stat(k.assets); os.IsNotExist(err) {
		k.assets = filepath.Join(filepath.Dir(devKernelPath), "..", "assets")
	}
	k.id = devID{uint32(len(b)), crc32.ChecksumIEEE(b)}
	return k, nil
}

func openDevModel(path string, id devID) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	checked := false
	defer func() {
		if !checked {
			f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != int64(id.size) {
		return nil, fmt.Errorf("wrong model length: need %d bytes", id.size)
	}
	var header [5]byte
	if _, err = f.ReadAt(header[:], 0); err != nil {
		return nil, err
	}
	if string(header[:]) != "SFM2\x64" {
		return nil, fmt.Errorf("expected an SFM2 RAM loader envelope")
	}
	h := crc32.NewIEEE()
	if _, err = io.CopyN(h, f, int64(id.size)); err != nil {
		return nil, err
	}
	if h.Sum32() != id.crc {
		return nil, fmt.Errorf("model CRC %08x differs from kernel %08x", h.Sum32(), id.crc)
	}
	checked = true
	return f, nil
}

// The old RAM loader checks the envelope and CRC. Bind the model to the
// more specific QW41 layout before sending even a kernel byte.
func (k devImage) openModel(path string) (*os.File, error) {
	f, err := openDevModel(path, k.model)
	if err != nil || k.layout != "qw41" {
		return f, err
	}
	var b [qwen.Header]byte
	if _, err = f.ReadAt(b[:], 0); err == nil && !bytes.Equal(b[:], qwen.ArchiveHeader()) {
		err = fmt.Errorf("Qwen kernel requires QW41")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

type devInfo struct {
	sample, penalty                                         bool
	window                                                  saraWindow
	source, phase                                           string
	image                                                   uint32
	model, pending                                          devID
	valid, fast, caps, delta, stream, quoted, extra, prefix bool
	k, m                                                    uint32
}

func parseDevInfo(s string) (devInfo, error) {
	f := strings.Fields(s)
	var v devInfo
	bad := fmt.Errorf("invalid developer reply %q", s)
	if len(f) != 12 || f[0] != "DEV" || f[1] != "info" || (f[2] != "sd" && f[2] != "ram") || (f[6] != "1" && f[6] != "0") {
		return v, bad
	}
	v.source, v.valid, v.phase = f[2], f[6] == "1", f[7]
	for i, p := range map[int]*uint32{3: &v.image, 4: &v.model.size, 5: &v.model.crc, 8: &v.pending.size, 9: &v.pending.crc, 10: &v.k, 11: &v.m} {
		n, e := strconv.ParseUint(f[i], 16, 32)
		if len(f[i]) != 8 || e != nil {
			return v, bad
		}
		*p = uint32(n)
	}
	if v.model.size < 5 || v.model.size > devModelLimit || v.pending.size > devKernelLimit || v.k > v.pending.size || v.m > devModelLimit {
		return v, bad
	}
	switch v.phase {
	case "idle":
		if v.pending != (devID{}) || v.k != 0 || v.m != 0 {
			return v, bad
		}
	case "kernel":
		if v.k >= v.pending.size || v.m != 0 {
			return v, bad
		}
	case "ready", "model":
		if v.k != v.pending.size || v.k < 32 {
			return v, bad
		}
	case "error":
	default:
		return v, bad
	}
	return v, nil
}
func (v devInfo) print(w io.Writer) {
	fmt.Fprintf(w, "source=%s image_crc=%08x model_bytes=%d model_crc=%08x valid=%t phase=%s kernel_at=%d model_at=%d\n", v.source, v.image, v.model.size, v.model.crc, v.valid, v.phase, v.k, v.m)
	if v.prefix {
		fmt.Fprintln(w, "prefix_cache=true")
	}
	if v.window == qwen4096 {
		if v.sample {
			fmt.Fprintln(w, "sampling=true")
		}
		if v.penalty {
			fmt.Fprintln(w, "greedy_penalty=true")
		}
		fmt.Fprintln(w, "model=Qwen2.5-Coder-0.5B-Instruct context=4096 kv=BF16 input_bytes=16384")
	}
	if v.window == saraKV2048 {
		fmt.Fprintln(w, "context=2048 kv=K8V7 input_bytes=16384")
	}
	if v.extra {
		fmt.Fprintln(w, "extra_tables=true")
	}
	if v.quoted {
		fmt.Fprintln(w, "quoted=true")
	}
	if v.stream {
		fmt.Fprintln(w, "stream=true")
	}
	if v.delta {
		fmt.Fprintln(w, "sd_delta=true")
	}
}

type devRejected string

func (e devRejected) Error() string { return string(e) }

// A retry is legal only at the exact boundary of the rejected message.
// The first offset in a stream can be thousands of chunks behind it.
type devChunkError struct {
	phase  string
	offset uint32
	cause  error
}

func (e *devChunkError) Error() string {
	return fmt.Sprintf("%s at %d: %v", e.phase, e.offset, e.cause)
}
func (e *devChunkError) Unwrap() error { return e.cause }

func (d *device) devLine() (string, error) {
	b, err := d.reader.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if s == "DEV error interrupted" || s == "DEV error chunk-crc" {
		return "", devRejected(s)
	}
	if !strings.HasPrefix(s, "DEV ") || strings.HasPrefix(s, "DEV error ") {
		return "", fmt.Errorf("device replied %q", s)
	}
	return s, nil
}
func (d *device) devSend(command string) (string, error) {
	request := ":dev " + command + "\n"
	if n, err := io.WriteString(d, request); err != nil {
		return "", err
	} else if n != len(request) {
		return "", io.ErrShortWrite
	}
	return d.devLine()
}
func (d *device) devQuery(s string) (devInfo, error) {
	line, err := d.devSend(s)
	if err != nil {
		return devInfo{}, err
	}
	return parseDevInfo(line)
}
func (d *device) devWait(w io.Writer) (devInfo, error) {
	return d.devWaitInterval(w, 0)
}

// A warm receiver normally spends a couple of seconds verifying RAM.
// Only retry after a complete response, and back off on a longer load.
func devPollDelay(interval, elapsed time.Duration) time.Duration {
	if interval >= 50*time.Millisecond && interval < 500*time.Millisecond && elapsed < 4*time.Second {
		return interval
	}
	return 500 * time.Millisecond
}

func (d *device) devWaitInterval(w io.Writer, interval time.Duration) (devInfo, error) {
	start := time.Now()
	until := start.Add(6 * time.Minute)
	last := ""
	for time.Now().Before(until) {
		line, err := d.exchange("!")
		if err != nil {
			return devInfo{}, err
		}
		f := strings.Fields(line)
		if len(f) != 5 || f[0] != "Pi-LLM" || f[1] != "ready" || !devProtocol(f[2]) {
			return devInfo{}, fmt.Errorf("Pi-LLM RAM loader required, received %q", strings.TrimSpace(line))
		}
		val, err := strconv.ParseUint(f[4], 16, 32)
		if err != nil || len(f[4]) != 8 {
			return devInfo{}, fmt.Errorf("invalid loader status")
		}
		switch f[3] {
		case "ready", "recovery":
			v, err := d.devQuery("info")
			if err != nil {
				return devInfo{}, err
			}
			if v.valid != (f[3] == "ready") || v.valid && v.model.crc != uint32(val) {
				return v, fmt.Errorf("status and RAM model disagree")
			}
			if qwenProtocol(f[2]) {
				v.sample = f[2] != "qwen-dev1"
				v.penalty = f[2] == "qwen-dev3"
				v.window = qwen4096
				v.prefix, v.caps, v.quoted, v.stream, v.fast = true, true, true, true, true
				return v, nil
			}
			if f[2] == "sara-dev9" {
				v.window = saraKV2048
			}
			v.prefix = f[2] == "sara-dev8" || v.window == saraKV2048
			v.extra = f[2] == "sara-dev7" || v.prefix
			v.quoted = f[2] == "sara-dev6" || v.extra
			v.stream = f[2] == "sara-dev5" || v.quoted
			v.delta = f[2] == "sara-dev4" || v.stream
			v.caps = f[2] == "sara-dev3" || v.delta
			v.fast = f[2] == "sara-dev2" || v.caps
			return v, nil
		case "boot", "loading", "checking", "packing":
			if last != f[3] {
				fmt.Fprintf(w, "waiting for %s\n", f[3])
				last = f[3]
			}
		default:
			return devInfo{}, fmt.Errorf("loader unavailable: %s", strings.TrimSpace(line))
		}
		time.Sleep(devPollDelay(interval, time.Since(start)))
	}
	return devInfo{}, fmt.Errorf("timeout waiting for loader")
}

// A delayed binary suffix is otherwise indistinguishable from a ping
// or a new command after a guest timeout. Quote only the two command
// starters and the escape byte itself. Offsets and CRCs are logical.
type devWire struct {
	*device
	quoted  bool
	scratch []byte
}

func (d *device) wire(quoted bool) *devWire {
	return &devWire{device: d, quoted: quoted}
}

func devQuote(dst, block []byte) []byte {
	for _, c := range block {
		switch c {
		case '!', ':', 0x7d:
			dst = append(dst, 0x7d, c^0x20)
		default:
			dst = append(dst, c)
		}
	}
	return dst
}

func (d *devWire) devLiteral(off uint32, block []byte) (string, error) {
	verb, body := "data", block
	if d.quoted {
		verb = "quoted"
		if d.scratch == nil {
			d.scratch = make([]byte, 0, 2*devChunk)
		}
		d.scratch = devQuote(d.scratch[:0], block)
		body = d.scratch
	}
	ack, err := d.devSend(fmt.Sprintf("%s %08x %08x %08x", verb, off, len(block), crc32.ChecksumIEEE(block)))
	if err != nil {
		return "", err
	}
	if ack != fmt.Sprintf("DEV send %08x", off) {
		return "", fmt.Errorf("unexpected transfer ack %q", ack)
	}
	n, err := d.Write(body)
	if err != nil {
		return "", err
	}
	if n != len(body) {
		return "", io.ErrShortWrite
	}
	return d.devLine()
}

func (d *devWire) devTransfer(w io.Writer, phase string, source io.ReaderAt, off, size uint32, spans ...devSpan) (string, error) {
	if off >= size {
		return "", fmt.Errorf("invalid %s offset %d/%d", phase, off, size)
	}
	b := make([]byte, devChunk)
	start, begin := time.Now(), off
	last := start
	var reused uint32
	fmt.Fprintf(w, "%s bytes=%d resume=%d\n", phase, size, off)
	for off < size {
		// A previous upload can end inside a span. Tables are atomic,
		// but an SD reference can resume at any confirmed byte.
		for len(spans) > 0 && spans[0].off < off {
			p := spans[0]
			skip := off - p.off
			if phase == "model" && skip < p.n && p.n <= devSeedLimit && p.id <= saraBytes && p.n <= saraBytes-p.id {
				p.n -= skip
				p.id += skip
				p.off = off
				h := crc32.NewIEEE()
				if _, e := io.CopyN(h, io.NewSectionReader(source, int64(off), int64(p.n)), int64(p.n)); e != nil {
					return "", e
				}
				p.crc = h.Sum32()
				// Preserve the original plan for devStream retries.
				spans = append([]devSpan{p}, spans[1:]...)
				break
			}
			spans = spans[1:]
		}
		n := min(devChunk, size-off)
		var receipt string
		var err error
		if len(spans) > 0 && spans[0].off == off {
			p := spans[0]
			spans = spans[1:]
			verb := "copy"
			if phase == "model" {
				verb = "seed"
			}
			if p.n == 0 || p.n > size-off || (phase == "kernel" && p.id > 6) ||
				(phase == "model" && (p.n > devSeedLimit || p.id > saraBytes || p.n > saraBytes-p.id)) ||
				(phase != "kernel" && phase != "model") {
				return "", fmt.Errorf("invalid copy range")
			}
			receipt, err = d.devSend(fmt.Sprintf("%s %08x %08x %08x %08x", verb, off, p.id, p.n, p.crc))
			if verb == "copy" && err == nil && receipt == fmt.Sprintf("DEV miss %08x", off) {
				continue
			}
			n = p.n
			reused += n
		} else {
			if len(spans) > 0 {
				n = min(n, spans[0].off-off)
			}
			block := b[:n]
			if _, err = source.ReadAt(block, int64(off)); err != nil {
				return "", err
			}
			receipt, err = d.devLiteral(off, block)
		}
		if err != nil {
			return "", &devChunkError{phase, off, err}
		}
		off += n
		prefix := fmt.Sprintf("DEV ok %08x ", off)
		next, ok := strings.CutPrefix(receipt, prefix)
		if !ok || (off < size && next != phase) || (off == size && next != "ready" && !(phase == "kernel" && next == "model")) {
			return "", fmt.Errorf("unexpected transfer receipt %q", receipt)
		}
		if off == size || time.Since(last) >= 10*time.Second {
			last = time.Now()
			elapsed := last.Sub(start).Seconds()
			fmt.Fprintf(w, "%s %d/%d %.2f%% elapsed=%.3fs %.3f MB/s sent=%d reused=%d\n", phase, off, size, 100*float64(off)/float64(size), elapsed, float64(off-begin-reused)/elapsed/1e6, off-begin-reused, reused)
		}
		if off == size {
			return next, nil
		}
	}
	return "", fmt.Errorf("empty transfer")
}

// A negative acknowledgment means the receiver walked away from that
// chunk. Re-read its state before retrying. A lost acknowledgment, failed
// write, new transfer or different image requires explicit resumption.
func (d *devWire) devStream(w io.Writer, pending devID, phase string, src io.ReaderAt, off, size uint32, spans ...devSpan) (string, error) {
	for retries := 0; ; retries++ {
		next, err := d.devTransfer(w, phase, src, off, size, spans...)
		var rejection devRejected
		var atChunk *devChunkError
		if !errors.As(err, &rejection) || !errors.As(err, &atChunk) || retries >= 3 {
			return next, err
		}
		v, queryErr := d.devQuery("info")
		if queryErr != nil {
			return "", fmt.Errorf("%w, cannot confirm resume point: %v", err, queryErr)
		}
		at := v.k
		if phase == "model" {
			at = v.m
		}
		if v.phase != phase || v.pending != pending || at != atChunk.offset || at < off || at >= size {
			return "", fmt.Errorf("%w, receiver state changed", err)
		}
		fmt.Fprintf(w, "%s retry=%d at=%d reason=%q\n", phase, retries+1, at, rejection)
		off = at
	}
}

func (d *device) devRun(w io.Writer, k devImage, modelPath string, fresh bool) error {
	return d.devRunInterval(w, k, modelPath, fresh, 100*time.Millisecond)
}

func devWarmPacked(v devInfo, c devCapabilities, k devImage) bool {
	return v.valid && v.source == "ram" && v.phase == "idle" && v.model == k.model &&
		k.packed && c.layout == k.layout
}

func (d *device) devRunInterval(w io.Writer, k devImage, modelPath string, fresh bool, warmPoll time.Duration) error {
	v, err := d.devWait(w)
	if err != nil {
		return err
	}
	v.print(w)
	if k.requireIdle && (!v.valid || v.phase != "idle") {
		return fmt.Errorf("refusing queued update: valid=%t phase=%s", v.valid, v.phase)
	}
	need := !v.valid || v.model != k.model
	sd := k.sdModel
	// For an opt-in refresh, return from an alternate model using the
	// original on the card. Never change a partial upload's data source.
	if k.ifChanged && need && !k.full && !k.delta && v.fast && v.valid &&
		v.phase == "idle" && k.model == (devID{saraBytes, 0x96b9bf49}) {
		sd = true
	}
	warm := false
	// Re-entering a running image would invalidate its successful QPU
	// self-test. Only the explicit --if-changed path can skip the jump.
	keep := k.ifChanged && !fresh && !need && v.source == "ram" && v.phase == "idle" && v.image == k.id.crc
	if k.ifChanged && v.phase != "idle" && v.pending != k.id {
		return fmt.Errorf("another update is pending, use dev status and resume it or select dev run explicitly")
	}
	if !need && v.caps {
		c, e := d.devCapabilities(v)
		if e != nil {
			return e
		}
		keep = keep && c.layout == k.layout
		warm = devWarmPacked(v, c, k)
		if c.layout != "sfm2" && c.layout != k.layout {
			// A buffer transformed in RAM cannot be passed as raw SFM2.
			// The original archive is already available on the read-only SD.
			need = true
			if k.model == (devID{saraBytes, 0x96b9bf49}) {
				// A default build also passes a local model path. Verify
				// that file below, but do not send its bytes over USB.
				sd = true
			}
		}
	}
	fast := v.fast
	if k.sdModel && (modelPath != "" || k.model != (devID{saraBytes, 0x96b9bf49}) || need && !fast) {
		return fmt.Errorf("--sd-model needs a sara-dev2 or later receiver and the original 290 MB kernel, with no model path")
	}
	// Verify the model before replacing even the first byte, including
	// when resuming a transfer. An explicitly provided file must match.
	var model *os.File
	if (need && !sd) || modelPath != "" {
		if modelPath == "" {
			return fmt.Errorf("different model, supply the matching .sfm file (%d bytes, CRC %08x)", k.model.size, k.model.crc)
		}
		model, err = k.openModel(modelPath)
		if err != nil {
			if v.valid && v.phase == "idle" {
				return devBuildError{err}
			}
			return err
		}
		defer model.Close()
	}
	// Check any supplied local file even when keeping an active image.
	if keep {
		if k.planOnly {
			fmt.Fprintln(w, "plan only action=keep payload_usb_estimate=0 payload_usb_max=0")
		} else {
			fmt.Fprintln(w, "RAM unchanged, 0 bytes sent")
		}
		return nil
	}
	var seeds []devSpan
	if k.delta && need && !sd {
		if !v.delta {
			return fmt.Errorf("--delta needs a sara-dev4 or newer receiver; activate the current developer firmware with the original model first")
		}
		seeds, err = devDelta(w, model, k.model.size)
		if err != nil {
			return err
		}
	}
	startOver := fresh || v.pending != k.id || v.phase == "error" || v.phase == "idle"
	var spans []devSpan
	if fast && v.window != qwen4096 && k.layout != "qw41" && !k.full && (startOver || v.phase == "kernel") {
		spans = k.spans(v.extra)
		// Table 4 is one complete RoPE table. An image with a different
		// window cannot copy it, even when the first 1024 rows match.
		// Exclude it from both the estimate and the transfer plan.
		spans = slices.DeleteFunc(spans, func(p devSpan) bool {
			return p.id == 4 && p.n != uint32(v.window.tokens()*80*4)
		})
	}
	if k.planOnly {
		return k.preview(w, v, startOver, need, sd, spans, seeds)
	}
	link := d.wire(v.quoted)
	if startOver {
		v, err = d.devQuery(fmt.Sprintf("begin %08x %08x", k.id.size, k.id.crc))
		if err != nil {
			return err
		}
		if v.phase != "kernel" || v.pending != k.id || v.k != 0 {
			return fmt.Errorf("wrong image acknowledged")
		}
	}
	phase := v.phase
	if phase == "kernel" {
		phase, err = link.devStream(w, k.id, phase, bytes.NewReader(k.data), v.k, k.id.size, spans...)
		if err != nil {
			return err
		}
	}
	if phase == "model" && need && sd {
		start := time.Now()
		line, err := d.devSend("sd")
		if err != nil {
			return err
		}
		if line != "DEV reading" {
			return fmt.Errorf("unexpected SD reply %q", line)
		}
		result, err := d.devWait(w)
		if err != nil {
			return err
		}
		if result.valid || result.phase != "ready" || result.pending != k.id || result.m != k.model.size {
			return fmt.Errorf("SD read failed, retry with the matching model file")
		}
		phase = result.phase
		fmt.Fprintf(w, "SD model verified, 0 bytes sent, elapsed=%.3fs\n", time.Since(start).Seconds())
	} else if phase == "model" {
		if model == nil || !need {
			return fmt.Errorf("unexpected model request")
		}
		phase, err = link.devStream(w, k.id, phase, model, v.m, k.model.size, seeds...)
		if err != nil {
			return err
		}
	} else if !need {
		fmt.Fprintln(w, "model reused, 0 bytes sent")
	}
	if phase != "ready" {
		return fmt.Errorf("unexpected final phase %q", phase)
	}
	v, err = d.devQuery("info")
	if err != nil {
		return err
	}
	if v.phase != "ready" || v.pending != k.id || v.k != k.id.size || (need && v.m != k.model.size) || (!need && v.m != 0) {
		return fmt.Errorf("unverified firmware/model pair")
	}
	line, err := d.devSend(fmt.Sprintf("run %08x", k.id.crc))
	if err != nil {
		return err
	}
	if line != fmt.Sprintf("DEV go %08x", k.id.crc) {
		return fmt.Errorf("unexpected activation %q", line)
	}
	// The ARM switches images without disconnecting CDC. Wait for the
	// receiver to restore its preexisting endpoint before querying it.
	time.Sleep(350 * time.Millisecond)
	if !warm {
		warmPoll = 0
	}
	v, err = d.devWaitInterval(w, warmPoll)
	if err != nil {
		return fmt.Errorf("activation sent; verify with pillm dev status: %w", err)
	}
	v.print(w)
	if v.source != "ram" || v.image != k.id.crc || !v.valid || v.model != k.model || v.phase != "idle" {
		return fmt.Errorf("RAM activation did not match the requested image and model")
	}
	if v.caps {
		c, e := d.devCapabilities(v)
		if e != nil {
			return e
		}
		c.print(w)
		if k.packed && c.layout == "sfm2" {
			fmt.Fprintln(w, "4ビット配置の条件を満たさないため、圧縮したまま動作しています")
		} else if c.layout != k.layout {
			return fmt.Errorf("unexpected model layout after activation")
		}
	}
	fmt.Fprintln(w, "RAM ready")
	return nil
}

func devCommand(args []string, w io.Writer) error {
	const usage = "usage: pillm dev sim [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--prepack] [--length N] [--reuse | [--] PROMPT] | [--port DEVICE] status | ask [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--ram] [--length N] [--] PROMPT | chat [--kv2048 | --kv-fast | --qwen | --qwen-tuned] [--keep-open] [--ram [--delta]] [--reuse] [--length N] | stride [PAD] | rans audit|0|1|2|3 | run|plan [--fresh | --if-changed] [--full | --delta | --sd-model] [--qwen | --qwen-tuned | KERNEL.IMG [MODEL.SFM]]"
	if len(args) > 0 && args[0] == "sim" {
		return devSim(args[1:], os.Stdin, w)
	}
	var port string
	if len(args) > 1 && args[0] == "--port" {
		port, args = args[1], args[2:]
		if port == "" {
			return fmt.Errorf("%s", usage)
		}
	}
	var direct directPi
	defer direct.close()
	var open devAccess = func(fn func(*device) error) error {
		return direct.open(port, func(rw io.ReadWriter) error {
			return fn(&device{rw, bufio.NewReaderSize(rw, 16384)})
		})
	}
	if len(args) > 0 && (args[0] == "chat" || args[0] == "ask") {
		// Only automatic discovery can check the USB identity on each open.
		if port == "" && args[0] == "chat" && slices.Contains(args[1:], "--keep-open") {
			open = reconnectChat(open, w)
		}
		return devTalk(args, os.Stdin, w, open)
	}
	if len(args) == 2 && args[0] == "rans" && slices.Contains([]string{"audit", "0", "1", "2", "3"}, args[1]) {
		return direct.open(port, func(rw io.ReadWriter) error {
			d := device{rw, bufio.NewReaderSize(rw, 16384)}
			v, err := d.devWait(w)
			if err != nil {
				return err
			}
			if !v.fast || !v.valid || v.model != (devID{saraBytes, 0x96b9bf49}) || v.phase != "idle" {
				return fmt.Errorf("need idle rans-probe firmware with original model")
			}
			return d.devRANS(w, args[1], false)
		})
	}
	if (len(args) == 1 || len(args) == 2) && args[0] == "stride" {
		pad := "0"
		if len(args) == 2 {
			pad = args[1]
		}
		if !slices.Contains([]string{"0", "4", "16", "32", "64", "96", "128", "256", "512"}, pad) {
			return fmt.Errorf("unsupported padding %q", pad)
		}
		return direct.open(port, func(rw io.ReadWriter) error {
			d := device{rw, bufio.NewReaderSize(rw, 16384)}
			v, err := d.devWait(w)
			if err != nil {
				return err
			}
			if !v.fast || !v.valid || v.model != (devID{saraBytes, 0x96b9bf49}) || v.phase != "idle" {
				return fmt.Errorf("need idle stride-probe firmware with original model")
			}
			return d.devStride(w, pad)
		})
	}
	return devUpdateCommand(open, args, w)
}

// A short command opens the CDC port once. A chat can instead share the
// very same reader (including any buffered bytes) across reloads and prompts.
type devAccess func(func(*device) error) error

func devConnected(d *device) devAccess {
	return func(fn func(*device) error) error { return fn(d) }
}

// A local build may be half-written when the user types /reload. Only an
// error known to precede the first mutation is recoverable within the chat.
type devBuildError struct{ error }

func (e devBuildError) Unwrap() error { return e.error }

func devUpdateCommand(open devAccess, args []string, w io.Writer) error {
	apply, err := prepareDevUpdate(args, w)
	if err != nil {
		return err
	}
	return open(apply)
}

func prepareDevUpdate(args []string, w io.Writer) (func(*device) error, error) {
	started := time.Now()
	const usage = "usage: pillm dev [--port DEVICE] status | run|plan [--fresh | --if-changed] [--full | --delta | --sd-model] [--qwen | --qwen-tuned | KERNEL.IMG [MODEL.SFM]]"
	status := len(args) == 1 && args[0] == "status"
	plan := len(args) > 0 && args[0] == "plan"
	if !status && !plan && (len(args) == 0 || args[0] != "run") {
		return nil, fmt.Errorf("%s", usage)
	}
	args = args[1:]
	var fresh, full, sdModel, delta, ifChanged bool
	var qwenFlag string
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		switch args[0] {
		case "--qwen", "--qwen-tuned":
			if qwenFlag != "" {
				return nil, fmt.Errorf("%s", usage)
			}
			qwenFlag = args[0]
		case "--fresh":
			fresh = true
		case "--if-changed":
			ifChanged = true
		case "--full":
			full = true
		case "--delta":
			delta = true
		case "--sd-model":
			sdModel = true
		default:
			return nil, fmt.Errorf("%s", usage)
		}
		args = args[1:]
	}
	if qwenFlag != "" {
		if len(args) != 0 || sdModel || delta {
			return nil, fmt.Errorf("%s uses its own kernel and the QW41 model via USB", qwenFlag)
		}
		path := devQwenKernelPath
		if qwenFlag == "--qwen-tuned" {
			path = devQwenTunedPath
		}
		args = []string{path, devQwenModelPath}
	}
	if (ifChanged && fresh) || len(args) > 2 || (sdModel && (len(args) > 1 || full)) || (delta && (full || sdModel)) {
		return nil, fmt.Errorf("%s", usage)
	}
	var k devImage
	var m string
	if !status {
		path := devKernelPath
		if len(args) > 0 {
			path = args[0]
		}
		var err error
		k, err = openDevImage(path)
		if err != nil {
			return nil, devBuildError{err}
		}
		k.full, k.sdModel, k.delta, k.planOnly, k.ifChanged = full, sdModel, delta, plan, ifChanged
		if len(args) == 2 {
			m = args[1]
		} else if len(args) == 0 && !sdModel {
			m = filepath.Join(filepath.Dir(path), "model.sfm")
			if _, err = os.Stat(m); os.IsNotExist(err) {
				m = devModelPath
			}
		}
	}
	return func(d *device) error {
		if status {
			v, err := d.devWait(w)
			if err != nil {
				return err
			}
			v.print(w)
			if v.caps {
				caps, err := d.devCapabilities(v)
				if err != nil {
					return err
				}
				caps.print(w)
			}
			return nil
		}
		if err := d.devRun(w, k, m, fresh); err != nil {
			return err
		}
		if plan {
			return nil
		}
		fmt.Fprintf(w, "update_total_us=%d\n", time.Since(started).Microseconds())
		return nil
	}, nil
}
