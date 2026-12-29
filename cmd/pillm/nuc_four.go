package main

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Keep the surface bounded by the grids compiled into the paired EFI.
// There is no arbitrary kernel, device selector or upload here.
func nucFourGroups(n int) bool {
	switch n {
	case 1187, 1024, 896, 768, 640, 512:
		return true
	}
	return false
}

func (l *nucLink) enableFour(n int, status io.Writer) error {
	if !nucFourGroups(n) {
		return errors.New("unknown GPU partition")
	}
	if err := l.send(fmt.Sprintf("FOUR GPU %d\n", n)); err != nil {
		return err
	}
	receipt, err := l.read()
	if err != nil {
		return err
	}
	raw, ok := strings.CutPrefix(receipt, "FOUR gpu serial=")
	id, err := strconv.Atoi(raw)
	if !ok || err != nil || id < 2 || id >= 2047 || strconv.Itoa(id) != raw {
		return fmt.Errorf("NUCの4入力用GPUを有効にできません。確認済みの分担と起動状態が必要です（%.100q）", saraTerminal(receipt))
	}
	if err := l.send("FOUR STATS\n"); err != nil {
		return err
	}
	state, err := l.read()
	if err != nil {
		return err
	}
	// On entry, only session metadata applies. The previous answer's
	// counters are replaced when the next inference starts.
	if !strings.HasPrefix(state, receipt+" ") || !strings.HasSuffix(state, " error=none") ||
		strings.Count(state, " groups=") != 1 || !strings.Contains(state, fmt.Sprintf(" groups=%d ", n)) {
		return errors.New("NUC GPU partition was not confirmed")
	}
	l.previous = nil
	l.fourSerial = id
	fmt.Fprintf(status, "NUC 4入力の出力層のみ GPU %d行 / CPU %d行\n", n*128, 151936-n*128)
	return nil
}

// Verify every reply, including answers that never reach width four.
// Do not count a CPU-only answer as having used the GPU.
func (l *nucLink) checkFour(groups, predictions int, status io.Writer) error {
	if err := l.send("FOUR STATS\n"); err != nil {
		return err
	}
	msg, err := l.read()
	if err != nil {
		return err
	}
	bad := errors.New("4入力の回数またはGPUの完了確認が一致しません")
	parts := strings.Split(msg, " ")
	names := strings.Fields("serial n first decode w4 cpu gpu calls checked stage queue render read freq samples groups join")
	if len(parts) != 3+len(names) || parts[0] != "FOUR" || parts[1] != "gpu" || parts[len(parts)-1] != "error=none" {
		return bad
	}
	values := make(map[string]uint64, len(names))
	for i, name := range names {
		raw, ok := strings.CutPrefix(parts[i+2], name+"=")
		v, err := strconv.ParseUint(raw, 10, 64)
		if !ok || err != nil || strconv.FormatUint(v, 10) != raw {
			return bad
		}
		values[name] = v
	}
	n := values["calls"]
	if values["n"] != uint64(predictions) || n >= values["n"] || values["w4"] != n ||
		values["serial"] != uint64(l.fourSerial)+n || values["serial"] > 2047 ||
		values["groups"] != uint64(groups) || values["cpu"] != 0 || values["checked"] != 0 ||
		(values["join"] != 0) != (n > 0 && groups < 1187) {
		return bad
	}
	for _, key := range []string{"gpu", "stage", "queue", "render", "read"} {
		if (values[key] > 0) != (n > 0) {
			return bad
		}
	}
	l.fourSerial = int(values["serial"])
	fmt.Fprintf(status, "NUC 4入力 %d回、GPU実行 %d回（残り最大%d回）\n", values["w4"], n, 2047-l.fourSerial)
	return nil
}
