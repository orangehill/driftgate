package cli

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/secret"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// envProject is a project whose environment command prints env.txt.
func envProject(t *testing.T, key bool) (cfg, root string) {
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	root = t.TempDir()
	cfg = filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\ntarget:\n  base_url: %s\n  environment: [\"cat\", \"env.txt\"]\n", srv.URL))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[{"id":"news","method":"GET","path":"/news","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	if key {
		t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	} else {
		t.Setenv(secret.EnvKey, "")
	}
	return cfg, root
}

// TestEnvironmentDiffers: a comparison names the NAMEs whose value
// differs, never a value; the same environment in another order is no
// note, and the values are kept only as keyed names.
func TestEnvironmentDiffers(t *testing.T) {
	cfg, root := envProject(t, true)
	env := filepath.Join(root, "env.txt")
	write(t, env, "APP_ENV=local\nUPSTREAM_URL=http://stub-one\nnot a pair\n")
	if code, out, errOut := runCLI(t, "capture", "old", "--config", cfg); code != ExitClean {
		t.Fatalf("capture old: %d\n%s\n%s", code, out, errOut)
	}
	write(t, env, "UPSTREAM_URL=http://stub-one\nAPP_ENV=local\n")
	runCLI(t, "capture", "same", "--config", cfg)
	write(t, env, "APP_ENV=local\nUPSTREAM_URL=http://stub-two\n")
	runCLI(t, "capture", "new", "--config", cfg)

	_, out, _ := runCLI(t, "compare", "same", "--against", "capture:old", "--config", cfg)
	if strings.Contains(out, "environment") {
		t.Errorf("same environment, other order:\n%s", out)
	}
	_, out, _ = runCLI(t, "compare", "new", "--against", "capture:old", "--config", cfg)
	if !strings.Contains(out, "the environment of the service differs between capture:old and capture:new in UPSTREAM_URL") || strings.Contains(out, "APP_ENV") || strings.Contains(out, "stub") {
		t.Errorf("differing environment:\n%s", out)
	}
	p, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	set, err := p.Capture("new")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(set.Dir, "meta.json"))
	if err != nil || strings.Contains(string(raw), "stub") || strings.Contains(string(raw), "local\"") {
		t.Fatalf("meta.json holds a value: %v\n%s", err, raw)
	}
}

// TestEnvironmentFailsQuietly: a failing environment command stops the
// capture with exit 3, and nothing it printed reaches the output.
func TestEnvironmentFailsQuietly(t *testing.T) {
	cfg, root := envProject(t, true)
	write(t, cfg, strings.Replace(read(root, "driftgate.yaml"), `["cat", "env.txt"]`, `["sh", "-c", "echo TOKEN=topsecret; echo TOKEN=topsecret >&2; exit 1"]`, 1))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg)
	if code != ExitEnv || strings.Contains(out+errOut, "topsecret") || !strings.Contains(errOut, "environment of the service") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestEnvironmentNotRecorded: without a project key nothing is recorded,
// and a comparison says the environment was not recorded.
func TestEnvironmentNotRecorded(t *testing.T) {
	cfg, root := envProject(t, false)
	write(t, filepath.Join(root, "env.txt"), "APP_ENV=local\n")
	for _, tag := range []string{"a", "b"} {
		if code, out, errOut := runCLI(t, "capture", tag, "--config", cfg); code != ExitClean || !strings.Contains(out, "environment: not recorded, no project key") {
			t.Fatalf("capture %s: %d\n%s\n%s", tag, code, out, errOut)
		}
	}
	if code, out, errOut := runCLI(t, "compare", "b", "--against", "capture:a", "--config", cfg); !strings.Contains(out, "the environment of the service was not recorded in capture:a nor capture:b; capture again (it needs the project key)") {
		t.Errorf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestEnvironmentVolatile: a value that changes between the runs of
// capture --repeat is named, and the runs do not agree.
func TestEnvironmentVolatile(t *testing.T) {
	cfg, root := envProject(t, true)
	write(t, cfg, strings.Replace(read(root, "driftgate.yaml"), `["cat", "env.txt"]`, `["sh", "-c", "echo APP_ENV=local; echo NOW=$$"]`, 1))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg, "--repeat", "2")
	if code != ExitDrift || !strings.Contains(out, "the environment of the service changed between the runs in NOW: leave it out") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestMergeEnvironment: accept takes the capture's values into the
// baseline's, and not under another key.
func TestMergeEnvironment(t *testing.T) {
	bm := &snapshot.Meta{Environment: map[string]map[string][]string{"": {"A": {"x"}}}, EnvironmentKey: "k"}
	if !mergeEnvironment(bm, &snapshot.Meta{Environment: map[string]map[string][]string{"": {"A": {"y"}, "B": {"z"}}}, EnvironmentKey: "k"}) ||
		strings.Join(bm.Environment[""]["A"], ",") != "x,y" || len(bm.Environment[""]["B"]) != 1 {
		t.Errorf("same key: %+v", bm.Environment)
	}
	if mergeEnvironment(bm, &snapshot.Meta{Environment: map[string]map[string][]string{"": {"A": {"w"}}}, EnvironmentKey: "other"}) {
		t.Error("merged under another key")
	}
}

// TestEnvironmentPartialCapture: a capture of one service is compared
// with a set of both without a note on the other service's environment.
func TestEnvironmentPartialCapture(t *testing.T) {
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, filepath.Join(root, "env.txt"), "APP_ENV=local\n")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\ntargets:\n  api:\n    base_url: %s\n    environment: [\"cat\", \"env.txt\"]\n  worker:\n    base_url: %s\n    environment: [\"cat\", \"env.txt\"]\n", srv.URL, srv.URL))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[
		{"id":"news","target":"api","method":"GET","path":"/news","storage":"public"},
		{"id":"jobs","target":"worker","method":"GET","path":"/jobs","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	if code, out, errOut := runCLI(t, "capture", "all", "--config", cfg); code != ExitClean {
		t.Fatalf("capture all: %d\n%s\n%s", code, out, errOut)
	}
	if code, out, errOut := runCLI(t, "capture", "api", "--config", cfg, "--target", "api"); code != ExitClean {
		t.Fatalf("capture api: %d\n%s\n%s", code, out, errOut)
	}
	if _, out, errOut := runCLI(t, "compare", "api", "--against", "capture:all", "--config", cfg, "--target", "api"); strings.Contains(out+errOut, "environment") {
		t.Errorf("note on a service not captured:\n%s\n%s", out, errOut)
	}
}

// TestEnvironmentAccepted: an accepted change made under another
// environment takes that environment into the baseline: the next run has
// no note.
func TestEnvironmentAccepted(t *testing.T) {
	root := t.TempDir()
	env := filepath.Join(root, "env.txt")
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		raw, _ := os.ReadFile(env)
		fmt.Fprintf(w, `{"upstream":%q}`, strings.TrimSpace(string(raw)))
	})))
	t.Cleanup(srv.Close)
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, env, "UPSTREAM_URL=http://stub-one\n")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\nmode: evolve\ntarget:\n  base_url: %s\n  environment: [\"cat\", \"env.txt\"]\n", srv.URL))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[{"id":"news","method":"GET","path":"/news","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	if code, out, errOut := runCLI(t, "run", "--config", cfg); code != ExitClean {
		t.Fatalf("first run: %d\n%s\n%s", code, out, errOut)
	}
	write(t, env, "UPSTREAM_URL=http://stub-two\n")
	if code, out, _ := runCLI(t, "run", "--config", cfg); code != ExitDrift || !strings.Contains(out, "differs between baseline:local and capture:") {
		t.Fatalf("run under another environment: %d\n%s", code, out)
	}
	if code, out, errOut := runCLI(t, "accept", "news", "--reason", "the upstream moved", "--config", cfg); code != ExitClean {
		t.Fatalf("accept: %d\n%s\n%s", code, out, errOut)
	}
	if code, out, errOut := runCLI(t, "run", "--config", cfg); code != ExitClean || strings.Contains(out, "environment") {
		t.Fatalf("run after accept: %d\n%s\n%s", code, out, errOut)
	}
}
