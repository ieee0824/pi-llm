package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/ieee0824/pi-llm/internal/piqueue"
	"github.com/ieee0824/pi-llm/internal/prepare"
)

type node struct {
	XMLName  xml.Name
	Text     string `xml:",chardata"`
	Children []node `xml:",any"`
}

var errPiAbsent = errors.New("Pi-LLMのUSBシリアルポートが見つかりません。Piの「USB」端子とデータケーブルを確認してください")

func portFrom(data []byte) (string, error) {
	var root node
	if len(bytes.TrimSpace(data)) > 0 {
		if e := xml.Unmarshal(data, &root); e != nil {
			return "", e
		}
	}
	ports := map[string]bool{}
	var visit func(node, bool)
	visit = func(n node, ok bool) {
		if n.XMLName.Local != "dict" {
			for _, v := range n.Children {
				visit(v, ok)
			}
			return
		}
		fields := map[string]node{}
		for i := 0; i+1 < len(n.Children); i += 2 {
			fields[n.Children[i].Text] = n.Children[i+1]
		}
		if _, present := fields["idVendor"]; present && fields["USB Serial Number"].Text != "" {
			ok = fields["idVendor"].Text == "51966" && fields["idProduct"].Text == "16401" && fields["USB Serial Number"].Text == "PILLM1"
		}
		if p := fields["IOCalloutDevice"].Text; ok && strings.HasPrefix(p, "/dev/cu.usbmodem") {
			ports[p] = true
		}
		visit(fields["IORegistryEntryChildren"], ok)
	}
	visit(root, false)
	if len(ports) == 1 {
		for p := range ports {
			return p, nil
		}
	}
	if len(ports) == 0 {
		return "", errPiAbsent
	}
	return "", fmt.Errorf("Pi-LLMの候補が%d件あります。--port /dev/cu.usbmodem… で1台を指定してください", len(ports))
}

func modelFor(ready string) (string, error) {
	f := strings.Fields(ready)
	if len(f) < 3 || f[0] != "Pi-LLM" || f[1] != "ready" {
		return "", fmt.Errorf("unexpected reply %q", ready)
	}
	if len(f) == 3 && f[2] == "prompt-v1" {
		return "en", nil
	}
	if len(f) > 3 {
		if qwenProtocol(f[2]) {
			return "qwen", nil
		}
		if f[2] == "sara-v1" || devProtocol(f[2]) {
			return "sara", nil
		}
		if f[2] == "prompt-v2" && f[3] == "pixel-w2" {
			return "pixel-a", nil // same prompt encoder, different RAM layout
		}
		v := map[string]string{"prompt-v2 pixel-a": "pixel-a", "prompt-v1 ja-1M": "ja", "prompt-v1 ja-wm": "wm", "prompt-v1 ja-wm10": "ten", "prompt-v2 ja-wm45": "merged", "prompt-v2 ja-wm100": "hundred", "kin-v1 ja-wm4k": "kin"}[f[2]+" "+f[3]]
		if v != "" {
			return v, nil
		}
	}
	return "", fmt.Errorf("unsupported firmware %q", ready)
}

type device struct {
	io.ReadWriter
	reader *bufio.Reader
}

func (d *device) exchange(req string) (string, error) {
	if _, e := io.WriteString(d, req); e != nil {
		return "", e
	}
	return readReply(d.reader, req == "!")
}
func (d *device) command(mode, ask string, args []string) (string, error) {
	return d.commandLength(mode, ask, args, 0)
}

func pixelLength(frame string, length int) (string, error) {
	if length < 1 || length > 1024 || !strings.HasPrefix(frame, ":") {
		return "", fmt.Errorf("expected 1..1024 output characters and a prompt frame")
	}
	return fmt.Sprintf(":%04x%s", 0x8000+length, frame[1:]), nil
}

func (d *device) commandLength(mode, ask string, args []string, length int) (string, error) {
	if ask != "" || mode == "prompt" {
		ready, e := d.exchange("!")
		if e != nil {
			return "", e
		}
		model, e := modelFor(ready)
		if e != nil {
			return "", e
		}
		if (ask != "") != (model == "kin") {
			return "", fmt.Errorf("モデルと入力形式が異なります。4K版は --ask を使用してください")
		}
		if model == "qwen" {
			frame, err := qwen4096.frame(args[0], length)
			if err != nil {
				return "", err
			}
			return "qwen" + frame, nil
		}
		if model == "sara" {
			frame, err := saraFrame(args[0], length)
			if err != nil {
				return "", err
			}
			return frame, d.saraWait(ready, os.Stderr)
		}
		if length != 0 && (model != "pixel-a" || !slices.Contains(strings.Fields(ready), "len1024")) {
			return "", fmt.Errorf("--length requires Pixel A firmware with len1024")
		}
		if ask != "" {
			mode, e = kinPrompt(args, ask)
		} else {
			mode, e = promptFrame(model, args[0])
			if e == nil && length != 0 {
				return pixelLength(mode, length)
			}
		}
		if e != nil {
			return "", e
		}
	}
	return mode, nil
}

// Forward the payload as it arrives, including a marker split across reads.
func (d *device) stream(mode string, dst io.Writer) error {
	if strings.HasPrefix(mode, "qwen:") {
		return d.devAskWindow(dst, mode[4:], "", qwen4096)
	}
	if strings.HasPrefix(mode, ":") && strings.Contains(mode, " ") {
		_, err := d.saraGenerate(mode, dst, false)
		return err
	}
	if mode == "!" {
		reply, e := d.exchange(mode)
		if e != nil {
			return e
		}
		_, e = io.WriteString(dst, reply)
		return e
	}
	if _, e := io.WriteString(d, mode); e != nil {
		return e
	}
	header, e := d.reader.ReadSlice('\n')
	if e != nil {
		return e
	}
	i := bytes.Index(header, []byte("pi-llm / "))
	if i < 0 {
		return fmt.Errorf("unexpected device header %q", header)
	}
	if _, e = dst.Write(header[i:]); e != nil {
		return e
	}
	const end = "\r\n[done]\r\n"
	tail := []byte("\r\n")
	for n := 0; n < 16384; n++ {
		c, e := d.reader.ReadByte()
		if e != nil {
			return e
		}
		tail = append(tail, c)
		if len(tail) > len(end) {
			tail = tail[1:]
		}
		if _, e = dst.Write(tail[len(tail)-1:]); e != nil {
			return e
		}
		if string(tail) == end {
			return nil
		}
	}
	return fmt.Errorf("response too long")
}
func usb(a []string) error {
	var port, ask, mode, modelPath, recall string
	var cpu bool
	var saraMode string
	var length int
	var args []string
	for len(a) > 0 {
		k := a[0]
		a = a[1:]
		switch k {
		case "--":
			args = append(args, a...)
			a = nil
		case "--cpu":
			cpu = true
		case "--recall-weights":
			if len(a) == 0 || a[0] == "" || recall != "" {
				return fmt.Errorf("--recall-weights requires one file")
			}
			recall, a = a[0], a[1:]
		case "--load-model":
			if len(a) == 0 || a[0] == "" || mode != "" {
				return fmt.Errorf("expected one model prefix")
			}
			mode, modelPath, a = "load", a[0], a[1:]
		case "--qpu":
			if mode != "" {
				return fmt.Errorf("conflicting commands")
			}
			mode = "qpu"
		case "--length":
			if len(a) == 0 || length != 0 {
				return fmt.Errorf("--length requires one value")
			}
			n, e := strconv.Atoi(a[0])
			if e != nil || n < 1 || n > 1024 {
				return fmt.Errorf("--length must be 1..1024")
			}
			length = n
			a = a[1:]
		case "--sara-mode":
			if len(a) == 0 || saraMode != "" || len(a[0]) != 1 || !strings.Contains(saraModes, a[0]) {
				return fmt.Errorf("--sara-mode requires one mode A through N")
			}
			saraMode, a = a[0], a[1:]
		case "--ask", "--port":
			if len(a) == 0 || a[0] == "" {
				return fmt.Errorf("%s requires a value", k)
			}
			if k == "--ask" {
				ask = a[0]
			} else {
				port = a[0]
			}
			a = a[1:]
		case "--sara-bench", "--sara-check", "--sara-audit", "--sara-compare":
			if mode != "" {
				return fmt.Errorf("conflicting commands")
			}
			mode = strings.TrimPrefix(k, "--")
		case "--check", "--ping", "--bench", "--replay", "--arm-bench", "--kin-bench", "--wm4-bench":
			if mode != "" {
				return fmt.Errorf("conflicting commands")
			}
			mode = map[string]string{"--check": "check", "--ping": "!", "--bench": "B", "--replay": "?", "--arm-bench": "arm-bench", "--kin-bench": "kin-bench", "--wm4-bench": "wm4-bench"}[k]
		default:
			if strings.HasPrefix(k, "--") {
				return fmt.Errorf("invalid option %s", k)
			}
			args = append(args, k)
		}
	}
	if recall != "" && mode != "load" {
		return fmt.Errorf("usb --recall-weights requires --load-model")
	}
	if saraMode != "" && (cpu || mode != "" || ask != "" || len(args) != 1) {
		return fmt.Errorf("--sara-mode requires one prompt and no other mode")
	}
	if cpu && (mode != "" || ask != "" || len(args) != 1) {
		return fmt.Errorf("--cpu requires a prompt")
	}
	if length != 0 && (ask != "" || mode != "" || len(args) != 1) {
		return fmt.Errorf("--length requires one prompt")
	}
	if mode != "" && (len(args) > 0 || ask != "") {
		return fmt.Errorf("conflicting commands")
	}
	if ask != "" {
		if _, e := kinPrompt(args, ask); e != nil {
			return e
		}
	} else if len(args) > 1 {
		return fmt.Errorf("expected one prompt or --ask")
	} else if len(args) == 1 {
		mode = "prompt"
	} else if mode == "" {
		mode = "r"
	}
	return withPiPort(port, func(rw io.ReadWriter) error {
		d := device{rw, bufio.NewReaderSize(rw, 16384)}
		if mode == "check" {
			return checkStories(&d, "build")
		}
		if mode == "arm-bench" {
			return armBench(&d)
		}
		if mode == "kin-bench" {
			return kinBench(&d)
		}
		if mode == "wm4-bench" {
			return wm4Bench(&d)
		}
		if mode == "sara-bench" {
			return saraBench(&d, os.Stdout)
		}
		if strings.HasPrefix(mode, "sara-") || saraMode != "" {
			return d.saraExperiment(mode, saraMode, args, length, os.Stdout)
		}
		if mode == "qpu" || mode == "load" || cpu {
			ready, e := d.exchange("!")
			if e != nil {
				return e
			}
			if !slices.Contains(strings.Fields(ready), "qpu-v1") {
				return fmt.Errorf("firmware lacks qpu-v1")
			}
			if mode == "qpu" {
				return d.stream("G", os.Stdout)
			}
			if mode == "load" {
				if !slices.Contains(strings.Fields(ready), "ram1") {
					return fmt.Errorf("firmware lacks ram1")
				}
				return d.upload(modelPath, recall, ready)
			}
		}
		req, e := d.commandLength(mode, ask, args, length)
		if e != nil {
			return e
		}
		if cpu {
			req = ":9001" + req[1:]
		}
		return d.stream(req, os.Stdout)
	})
}

func withPiPort(port string, fn func(io.ReadWriter) error) error {
	var a directPi
	defer a.close()
	return a.open(port, fn)
}

// Keep ownership across every reconnect, including an interactive chat's
// input waits. Acquire lazily, after local argument and file validation.
type directPi struct{ lock *os.File }

func (a *directPi) close() {
	if a.lock != nil {
		a.lock.Close()
	}
}

func (a *directPi) open(port string, fn func(io.ReadWriter) error) error {
	if a.lock == nil {
		q, err := piqueue.Default()
		if err != nil {
			return err
		}
		a.lock, err = q.LockDevice()
		if err != nil {
			return err
		}
	}
	return openOwnedPiPort(port, fn)
}

// Caller holds device.lock for the entire command or worker lifetime.
func openOwnedPiPort(port string, fn func(io.ReadWriter) error) error {
	if port == "" {
		data, err := exec.Command("/usr/sbin/ioreg", "-a", "-l", "-r", "-n", "Pi-LLM").Output()
		if err != nil {
			return err
		}
		port, err = portFrom(data)
		if err != nil {
			return err
		}
	}
	return withPort(port, fn)
}

func (d *device) upload(path, recall, ready string) error {
	model, err := modelFor(ready)
	if err != nil || model != "pixel-a" {
		return fmt.Errorf("expected Pixel A or Pixel W2 firmware")
	}
	w2 := strings.Fields(ready)[3] == "pixel-w2"
	if w2 != (recall != "") {
		return fmt.Errorf("use --recall-weights only with pixel-w2 firmware, where it is required")
	}
	var weights, alphabet []byte
	if w2 {
		weights, alphabet, err = prepare.PixelW2Bytes(path, recall)
	} else {
		weights, alphabet, err = prepare.PixelABytes(path)
	}
	if err != nil {
		return err
	}
	local, err := os.ReadFile("build/prepare/pixel-a/alphabet.txt")
	if err != nil {
		return err
	}
	if !bytes.Equal(local, alphabet) {
		return fmt.Errorf("different Pixel A dictionary")
	}
	if err := sendModel(d, alphabet, weights); err != nil {
		return err
	}
	reply, err := readReply(d.reader, false)
	if err != nil {
		return err
	}
	if !strings.Contains(reply, "\r\nok ram1\r\n") {
		return fmt.Errorf("Pi rejected model: %q", reply)
	}
	fmt.Printf("RAM model active (%d bytes, CRC32 %08x)\n", len(weights), crc32.ChecksumIEEE(weights))
	return nil
}

func sendModel(w io.Writer, alphabet, weights []byte) error {
	out := bufio.NewWriterSize(w, 8192)
	if _, err := fmt.Fprintf(out, "W%08x%08x", crc32.ChecksumIEEE(alphabet), crc32.ChecksumIEEE(weights)); err != nil {
		return err
	}
	if _, err := hex.NewEncoder(out).Write(weights); err != nil {
		return err
	}
	if err := out.WriteByte('\n'); err != nil {
		return err
	}
	return out.Flush()
}
