// Both host snapshots are built outside the checkout. Only the final stats
// writer receives extra instrumentation, after the SSE response has finished.
package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	before  = "9c761fdff82bebd7aa87f1f5bc4a3bbbb7a496c7"
	after   = "e5e332a4dcc727d28a58aee19fdc55f15b9af5b7"
	legacy  = "experiments/2026-12-29-nuc-qwen-moe"
	cli     = "nuc/NUC-OpenCode.command"
	assets  = "build/nuc/qwen-moe"
	profile = "build/nuc/opencode"
)
const pyTrace = `
        import hashlib, struct, time
        def digest(words):
            return hashlib.sha256(b"".join(struct.pack("<I", w) for w in words)).hexdigest()
        seq = result["tokens"]
        self.stats.update(received_unix_s=time.time()-(time.monotonic()-received),
            input_sha=digest(result["input"]),
            top2_sha=digest(x for a,b,u,v in seq for x in (a,b,int(u,16),int(v,16))),
            eog=result["eog"], last_text_s=stamps[-2] if len(stamps)>1 and result["eog"] else stamps[-1])
`
const goTrace = `
    var raw []byte
    for _, id:=range t.previous{raw = binary.LittleEndian.AppendUint32(raw,uint32(id))}
    s["input_sha"] = q4.Digest(raw)
    raw = raw[:0]
    for _, p:=range r.Tokens{
        for _, v:=range [...]uint32{uint32(p.ID),uint32(p.Second),p.Score,p.RunnerUp}{
            raw=binary.LittleEndian.AppendUint32(raw,v)
        }
    }
    s["top2_sha"]=q4.Digest(raw)
    s["received_unix_s"]=float64(clock.received.UnixMicro())/1e6
    s["eog"]=r.EOG
    last:=len(r.Times)-1
    if last>0 && r.EOG{last--}
    s["last_text_s"]=r.Times[last]
`

func insert(path, after, addition string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if bytes.Count(b, []byte(after)) != 1 {
		return fmt.Errorf("missing or ambiguous trace insertion point: %s", path)
	}
	return os.WriteFile(path, bytes.Replace(b, []byte(after), []byte(after+addition), 1), 0600)
}

func extract(dir, rev string, names ...string) error {
	args := append([]string{"archive", "--format=tar", rev, "--"}, names...)
	data, err := exec.Command("git", args...).Output()
	if err != nil {
		return err
	}
	untar := exec.Command("tar", "-x", "-C", dir)
	untar.Stdin = bytes.NewReader(data)
	untar.Stderr = os.Stderr
	return untar.Run()
}

func stage(root string, t trial) error {
	rev := after
	if t.Version == "python" {
		rev = before
	}
	audit, startup := t.Version == "audit", t.install() != t.Version
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, assets), 0700); err != nil {
		return err
	}
	for _, name := range []string{"reference", "draft"} {
		path, err := filepath.Abs(filepath.Join(assets, name))
		if err != nil {
			return err
		}
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			return fmt.Errorf("missing %s helper", name)
		}
		if err = os.Symlink(path, filepath.Join(root, assets, name)); err != nil {
			return err
		}
	}
	switch rev {
	case before:
		paths := []string{cli, "experiments/2027-01-01-nuc-qwen4-small-draft/small.py"}
		for _, m := range strings.Fields("opencode_nuc session_cache channel measure fetch layout chunks chat_tools terminal opencode_draft") {
			paths = append(paths, filepath.Join(legacy, m+".py"))
		}
		if err := extract(root, rev, paths...); err != nil {
			return err
		}
		if err := insert(filepath.Join(root, legacy, "session_cache.py"), "http_s=finished-received)", pyTrace); err != nil {
			return err
		}
		if startup {
			return traceSetup(root, rev)
		}
		return nil
	case after:
		if err := extract(root, rev, cli, "nuc/q4", "cmd/nuc-q4", "internal/nucq4", "go.mod", "go.sum"); err != nil {
			return err
		}
		path := filepath.Join(root, "internal/nucq4/chat/session.go")
		if err := insert(path, `"encoding/hex"`, "\n\t\"encoding/binary\""); err != nil {
			return err
		}
		trace := goTrace
		if audit {
			// For an independent replay only. The main time series does not
			// extract any text, or even the position of the first keyword.
			for _, p := range [][2]string{
				{`"encoding/hex"`, "\n\t\"strings\""},
				{"type tracker struct {", "\n auditPieces []string"},
				{"t.suffix, err = v.Suffix()", "\n t.auditPieces = v.Pieces"},
			} {
				if err := insert(path, p[0], p[1]); err != nil {
					return err
				}
			}
			trace += markerTrace
		}
		if err := insert(path, `s["http_s"] = time.Since(clock.received).Seconds()`, trace); err != nil {
			return err
		}
		if startup {
			if err := traceSetup(root, rev); err != nil {
				return err
			}
		}
		if t.direct() {
			installed, err := os.Getwd()
			if err != nil {
				return err
			}
			draft := filepath.Join(root, "internal/nucq4/chat/draft.go")
			if err = insert(draft, "func newDrafts(root string, target []string, fast bool) (*drafts, error) {", fmt.Sprintf("\n root=%q", installed)); err != nil {
				return err
			}
		}
		cmd := exec.Command(filepath.Join(root, "nuc/q4"), "--help")
		cmd.Dir = root
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	return fmt.Errorf("unrecognized checkout")
}

const markerTrace = `
    keyword := "def"
    if s["previous"].(int)>0 {keyword="func"}
    var prefix string
    for i,p:=range r.Tokens{
        prefix+=t.auditPieces[p.ID]
        if j:=strings.Index(prefix,keyword);j>=0{
            kind:="other"
            leading:=strings.TrimSpace(prefix[:j])
            switch leading{
            case "": kind="plain"
            case "\x60\x60\x60", "\x60\x60\x60go", "\x60\x60\x60python": kind="fence"
            default:
                for _,op:=range []string{"{","<write>","<tool_call>","\x60\x60\x60json"}{
                    if strings.HasPrefix(leading,op){kind="tool-like";break}
                }
            }
            s["marker"]=map[string]any{"kind":kind,"position":i+1,"lag_s":r.Times[i]-r.Times[0]}
            break
        }
    }
`
