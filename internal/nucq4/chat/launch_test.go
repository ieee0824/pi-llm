package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

func TestOpenCodeLaunch(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "opencode")
	local := filepath.Join(home, "node_modules/opencode-darwin-arm64/bin/opencode")
	if err := os.MkdirAll(filepath.Dir(local), 0700); err != nil {
		t.Fatal(err)
	}
	for _, bin := range []string{path, local} {
		if e := os.WriteFile(bin, nil, 0700); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("PATH", home)
	if exe, e := executable(home); e != nil || exe != path {
		t.Fatal(exe, e)
	}
	t.Setenv("PATH", home+"/none")
	if exe, e := executable(home); e != nil || exe != local {
		t.Fatal(exe, e)
	}
	if got := arguments("opencode v2.5.1\n", nil); !slices.Equal(got, []string{"--standalone"}) {
		t.Fatal(got)
	}
	if got := arguments("1.19.6", nil); !slices.Contains(got, "--pure") {
		t.Fatal(got)
	}
	if got := arguments("2.5.1", []string{"-q", "ask"}); !slices.Equal(got, []string{"run", "--title", "NUC", "--agent", "nuc", "--model", "nuc/" + Model, "--", "-q ask"}) {
		t.Fatal(got)
	}
	t.Setenv("OPENCODE_CONFIG_CONTENT", "unwanted")
	t.Setenv("NUC_API_KEY", "unwanted")
	env := strings.Join(environment(home), "\n")
	if strings.Contains(env, "unwanted") || !strings.Contains(env, "OPENCODE_DISABLE_PROJECT_CONFIG=1") {
		t.Fatal("inherited private configuration")
	}
	for _, agent := range []bool{true, false} {
		c := config(1234, "example", agent, q4.CurrentLimits)
		policy := c["agent"].(data)["nuc"].(data)["permission"].(data)
		if policy["*"] != "deny" || (policy["read"] == "ask") != agent || (policy["edit"] == "ask") != agent || (policy["bash"] == "ask") != agent {
			t.Fatal(policy)
		}
		provider := c["provider"].(data)["nuc"].(data)
		if provider["options"].(data)["baseURL"] != "http://127.0.0.1:1234/v1" || provider["models"].(data)[Model].(data)["limit"].(data)["context"] != 32768 {
			t.Fatal(c)
		}
	}
}
func TestKeyFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("NUC_API_KEY", "")
	key, e := apiKey(home)
	if e != nil || len(key) < 32 {
		t.Fatal(e)
	}
	if next, e := apiKey(home); e != nil || next != key {
		t.Fatal("did not reuse local key", e)
	}
	file := filepath.Join(home, "api-key")
	if info, e := os.Stat(file); e != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, e)
	}
	if e := os.Chmod(file, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := apiKey(home); e == nil {
		t.Fatal("accepted public key")
	}
	dir := t.TempDir()
	if e := os.Chmod(file, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(file, filepath.Join(dir, "api-key")); e != nil {
		t.Fatal(e)
	}
	if _, e := apiKey(dir); e == nil {
		t.Fatal("followed symlink")
	}
	t.Setenv("NUC_API_KEY", "test\nkey")
	if _, e := apiKey(home); e == nil {
		t.Fatal("accepted control")
	}
	t.Setenv("NUC_API_KEY", "session-only")
	if k, e := apiKey(home); e != nil || k != "session-only" {
		t.Fatal(e)
	}
}
