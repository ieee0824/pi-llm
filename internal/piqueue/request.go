package piqueue

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// File fields in the submitted document are paths relative to the caller.
// In the persisted request they are SHA-256 object names, never live paths.
type Request struct {
	Version     int     `json:"version"`
	Kind        string  `json:"kind"`
	Name        string  `json:"name"`
	StartWithin string  `json:"start_within,omitempty"`
	RunTimeout  string  `json:"run_timeout"`
	Blocks      []Block `json:"blocks"`
}

type Block struct {
	Name                 string     `json:"name"`
	Kernel               string     `json:"kernel"`
	Model                string     `json:"model"`
	Activation           string     `json:"activation"`
	RequireResidentModel bool       `json:"require_resident_model,omitempty"`
	Warmup               *Question  `json:"warmup,omitempty"`
	Questions            []Question `json:"questions"`
	// Optional checks and metadata for archived Qwen comparison blocks.
	KernelSHA256 string `json:"kernel_sha256,omitempty"`
	ModelSHA256  string `json:"model_sha256,omitempty"`
	Stage        string `json:"stage,omitempty"`
	Order        string `json:"order,omitempty"`
	Pass         int    `json:"pass,omitempty"`
	Metering     bool   `json:"metering,omitempty"`
	CleanOnly    bool   `json:"clean_only,omitempty"`
}

type Question struct {
	ID            string `json:"id,omitempty"`
	Prompt        string `json:"prompt"`
	Length        int    `json:"length"`
	RepeatPenalty string `json:"repeat_penalty,omitempty"`
	RepeatNgram   int    `json:"repeat_ngram,omitempty"`
	Reference     string `json:"reference,omitempty"`
}

const maxRequest = 16 << 20

var component = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,95}$`)

func ReadRequest(r io.Reader) (Request, error) {
	var req Request
	b, err := io.ReadAll(io.LimitReader(r, maxRequest+1))
	if err != nil {
		return req, err
	}
	if len(b) > maxRequest {
		return req, errors.New("request exceeds 16 MiB")
	}
	err = decode(b, &req)
	return req, err
}

func (r Request) validate() (time.Duration, time.Duration, error) {
	if r.Version != 1 || r.Kind != "dev-measure" || strings.TrimSpace(r.Name) == "" ||
		len(r.Name) > 160 || strings.ContainsAny(r.Name, "\r\n\t\x1b") || len(r.Blocks) == 0 {
		return 0, 0, errors.New("need version 1, kind dev-measure, a name and at least one block")
	}
	start := time.Duration(0)
	var err error
	if r.StartWithin != "" {
		start, err = time.ParseDuration(r.StartWithin)
		if err != nil || start <= 0 {
			return 0, 0, errors.New("start_within must be a positive duration")
		}
	}
	limit, err := time.ParseDuration(r.RunTimeout)
	if err != nil || limit <= 0 {
		return 0, 0, errors.New("run_timeout must be a positive duration")
	}
	names := make(map[string]bool)
	for _, b := range r.Blocks {
		name := strings.ToLower(b.Name)
		if !component.MatchString(b.Name) || names[name] || b.Kernel == "" || b.Model == "" ||
			!slices.Contains([]string{"if-changed", "require", "reload"}, b.Activation) {
			return 0, 0, fmt.Errorf("invalid or duplicate block %q, kernel, model or activation", b.Name)
		}
		names[name] = true
		if len(b.Questions) == 0 && !(b.Stage == "load" && b.Warmup != nil) {
			return 0, 0, fmt.Errorf("empty block %q", b.Name)
		}
		if b.Warmup != nil && (b.Warmup.ID != "" || b.Warmup.Reference != "") {
			return 0, 0, errors.New("warmup must not specify id or reference")
		}
		// Most macOS volumes are case insensitive. Reserve built-in log names.
		ids := map[string]bool{"warm": true, "boot": true, "plan": true}
		for _, p := range b.Questions {
			id := strings.ToLower(p.ID)
			if !component.MatchString(p.ID) || ids[id] {
				return 0, 0, fmt.Errorf("invalid, reserved or duplicate question id %q", p.ID)
			}
			ids[id] = true
		}
	}
	return start, limit, nil
}

func digest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func validDigest(d string) bool {
	if len(d) != 64 || strings.ToLower(d) != d {
		return false
	}
	_, err := hex.DecodeString(d)
	return err == nil
}

// Publish only private copies. Linking the staging file is a no-replace
// operation and never links the caller's mutable build directory.
func (q *Queue) freeze(path string, limit int64) (string, error) {
	before, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > limit {
		return "", fmt.Errorf("invalid input file %s", path)
	}
	src, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dir := filepath.Join(q.root, "objects")
	// Hash first. The same 309 MB weights are shared by most experiments.
	// Avoid writing another temporary model (or reserving space for it)
	// on every submission, including duplicate keys.
	h := sha256.New()
	read := func(w io.Writer) error {
		n, e := io.Copy(w, io.LimitReader(src, before.Size()+1))
		if e != nil {
			return e
		}
		after, e := os.Stat(path)
		if e != nil {
			return e
		}
		fd, e := src.Stat()
		if e != nil {
			return e
		}
		if !os.SameFile(before, after) || !os.SameFile(before, fd) || n != before.Size() ||
			after.Size() != n || !before.ModTime().Equal(after.ModTime()) {
			return fmt.Errorf("%s changed during submission", path)
		}
		return nil
	}
	if err = read(h); err != nil {
		return "", err
	}
	id := hex.EncodeToString(h.Sum(nil))
	if _, e := q.verifyObject(id, limit); !errors.Is(e, os.ErrNotExist) {
		return id, e
	}
	if _, err = src.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".copy-")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h.Reset()
	if err = read(io.MultiWriter(tmp, h)); err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != id {
		return "", fmt.Errorf("%s changed during submission", path)
	}
	if err = tmp.Chmod(0400); err != nil {
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		return "", err
	}
	if err = os.Link(tmp.Name(), filepath.Join(dir, id)); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		if _, err = q.verifyObject(id, limit); err != nil {
			return "", err
		}
	}
	return id, nil
}

func (q *Queue) verifyObject(id string, limit int64) (string, error) {
	if !validDigest(id) {
		return "", errors.New("invalid input digest")
	}
	p := filepath.Join(q.root, "objects", id)
	st, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > limit {
		return "", fmt.Errorf("invalid object %s", id)
	}
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, io.LimitReader(f, limit+1)); err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != id {
		return "", fmt.Errorf("input checksum mismatch: %s", id)
	}
	return p, nil
}

func (r Request) mapFiles(fn func(string, int64) (string, error)) (Request, error) {
	r.Blocks = slices.Clone(r.Blocks)
	type source struct {
		name  string
		limit int64
	}
	seen := map[source]string{}
	mapFile := func(p *string, limit int64) error {
		k := source{*p, limit}
		if seen[k] == "" {
			v, e := fn(*p, limit)
			if e != nil {
				return e
			}
			seen[k] = v
		}
		*p = seen[k]
		return nil
	}
	for i := range r.Blocks {
		b := &r.Blocks[i]
		if err := mapFile(&b.Kernel, 8<<20); err != nil {
			return r, err
		}
		if err := mapFile(&b.Model, 296<<20); err != nil {
			return r, err
		}
		b.Questions = slices.Clone(b.Questions)
		for n := range b.Questions {
			p := &b.Questions[n]
			if p.Reference != "" {
				if err := mapFile(&p.Reference, 32<<20); err != nil {
					return r, err
				}
			}
		}
	}
	return r, nil
}

func (q *Queue) Submit(key string, req Request, check func(Request) error) (*Job, error) {
	if key != "" && !component.MatchString(key) {
		return nil, errors.New("invalid request key (use letters, digits, - or _)")
	}
	start, limit, err := req.validate()
	if err != nil {
		return nil, err
	}
	frozen, err := req.mapFiles(q.freeze)
	if err != nil {
		return nil, err
	}
	if err = syncDir(filepath.Join(q.root, "objects")); err != nil {
		return nil, err
	}
	resolved, err := frozen.mapFiles(func(id string, _ int64) (string, error) { return filepath.Join(q.root, "objects", id), nil })
	if err != nil {
		return nil, err
	}
	if err = check(resolved); err != nil {
		return nil, err
	}
	data, err := json.Marshal(frozen)
	if err != nil {
		return nil, err
	}
	if len(data) >= maxRequest {
		return nil, errors.New("frozen request exceeds 16 MiB")
	}
	data = append(data, '\n')
	hash := digest(data)
	var job *Job
	err = q.update(func(s *State) (bool, error) {
		if key != "" {
			for _, prev := range s.Jobs {
				if prev.Key != key {
					continue
				}
				if prev.Digest != hash {
					return false, fmt.Errorf("key %q already used for a different request (job %d)", key, prev.ID)
				}
				job = prev
				return false, nil
			}
		}
		for {
			err := os.Mkdir(q.Dir(s.Next), 0700)
			if !errors.Is(err, os.ErrExist) {
				if err != nil {
					return false, err
				}
				break
			}
			s.Next++ // Unpublished directory from an interrupted submission.
		}
		dir := q.Dir(s.Next)
		if e := atomicFile(filepath.Join(dir, "request.json"), data); e != nil {
			return false, e
		}
		if e := syncDir(filepath.Dir(dir)); e != nil {
			return false, e
		}
		now := time.Now().UTC()
		job = &Job{ID: s.Next, Name: req.Name, Key: key, Digest: hash, Status: Queued, Submitted: now, RunTimeout: limit}
		if start > 0 {
			job.StartBy = now.Add(start)
		}
		s.Next++
		s.Jobs = append(s.Jobs, job)
		return true, nil
	})
	return job, err
}

func (q *Queue) load(j Job) (Request, error) {
	data, err := os.ReadFile(filepath.Join(q.Dir(j.ID), "request.json"))
	if err != nil {
		return Request{}, err
	}
	if digest(data) != j.Digest {
		return Request{}, errors.New("job request checksum mismatch")
	}
	req, err := ReadRequest(bytes.NewReader(data))
	if err != nil {
		return Request{}, err
	}
	startBy, limit, err := req.validate()
	if err != nil {
		return Request{}, err
	}
	if limit != j.RunTimeout || j.Name != req.Name ||
		(startBy == 0) != j.StartBy.IsZero() || startBy > 0 && !j.Submitted.Add(startBy).Equal(j.StartBy) {
		return Request{}, errors.New("request and queue state disagree")
	}
	return req.mapFiles(q.verifyObject)
}
