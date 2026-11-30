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
	"github.com/orangehill/driftgate/internal/report"
	"github.com/orangehill/driftgate/internal/secret"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// pemLine is a line of a private key that looks like NAME=value.
const pemLine = "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7VJTUt9Us8cKj="

// envProject serves the UPSTREAM_URL line of env.txt as its answer, so a
// changed environment drifts, and reads env.txt as its environment.
func envProject(t *testing.T, key bool, names string) (cfg, root string) {
	root = t.TempDir()
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := os.ReadFile(filepath.Join(root, "env.txt"))
		up := ""
		for _, l := range strings.Split(string(raw), "\n") {
			if v, ok := strings.CutPrefix(l, "UPSTREAM_URL="); ok {
				up = v
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"upstream":%q}`, up)
	})))
	t.Cleanup(srv.Close)
	cfg = filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\nmode: evolve\ntarget:\n  base_url: %s\n  environment:\n    command: [\"cat\", \"env.txt\"]\n    names: [%s]\n", srv.URL, names))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[
		{"id":"news","method":"GET","path":"/news","storage":"public"},
		{"id":"feed","method":"GET","path":"/feed","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	if key {
		t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	} else {
		t.Setenv(secret.EnvKey, "")
	}
	return cfg, root
}

// TestEnvironmentDiffers: a comparison with drift names the listed NAME
// whose value differs; no value, and no line of the output that is not a
// listed NAME, reaches the meta or any report.
func TestEnvironmentDiffers(t *testing.T) {
	cfg, root := envProject(t, true, "APP_ENV, UPSTREAM_URL")
	env := filepath.Join(root, "env.txt")
	write(t, env, "APP_ENV=local\nUPSTREAM_URL=http://stub-one\n"+pemLine+"\n")
	runCLI(t, "capture", "old", "--config", cfg)
	// APP_ENV is gone from the server: absent is a value of its own.
	write(t, env, "UPSTREAM_URL=http://stub-two\n"+pemLine+"\n")
	runCLI(t, "capture", "new", "--config", cfg)
	code, out, errOut := runCLI(t, "compare", "new", "--against", "capture:old", "--config", cfg)
	if code != ExitDrift || !strings.Contains(out, "the environment of the service differs between capture:old and capture:new in APP_ENV, UPSTREAM_URL") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	_, md, _ := runCLI(t, "report", "--format", "markdown", "--config", cfg)
	_, js, _ := runCLI(t, "report", "--format", "json", "--config", cfg)
	p, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	set, _ := p.Capture("new")
	meta, _ := os.ReadFile(filepath.Join(set.Dir, "meta.json"))
	for what, text := range map[string]string{"meta": string(meta), "markdown": md, "json": js} {
		if strings.Contains(text, "local\"") || strings.Contains(text, "MIIEvQ") || !strings.Contains(text, "UPSTREAM") || what == "meta" && strings.Contains(text, "stub") {
			t.Errorf("%s holds a value or an unlisted line, or not the NAME:\n%s", what, text)
		}
	}
}

// TestEnvironmentNotes: the rules of a comparison's notes.
func TestEnvironmentNotes(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, "version: 1\nproject: p\ntargets:\n  api:\n    base_url: http://127.0.0.1:9\n    environment:\n      command: [\"true\"]\n      names: [A, B]\n  worker:\n    base_url: http://127.0.0.1:9\n")
	p, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	both := map[string]string{"api": "", "worker": ""}
	meta := func(origins map[string]string, env snapshot.Environment) *snapshot.Meta {
		return &snapshot.Meta{Origins: origins, Environment: env, EnvironmentKey: "k"}
	}
	base := meta(both, snapshot.Environment{"api": {"A": {"a1", "a2"}, "B": {"b"}}})
	for _, c := range []struct {
		name string
		base *snapshot.Meta
		cur  *snapshot.Meta
		want string
	}{
		{"a value seen before", base, meta(both, snapshot.Environment{"api": {"A": {"a2"}, "B": {"b"}}}), ""},
		{"a new value", base, meta(both, snapshot.Environment{"api": {"A": {"a3"}, "B": {"b"}}}), "the environment of api differs between baseline:local and capture:c in A: drifts may come from it, not from the code"},
		{"a service one side did not send to", base, meta(map[string]string{"worker": ""}, nil), ""},
		{"a baseline from before", meta(both, nil), meta(both, snapshot.Environment{"api": {"A": {"a1"}, "B": {"b"}}}), "the environment of api was not recorded in baseline:local for A, B; make the baseline again or rebase it (made without the project key, or before environment was set)"},
		{"a capture without the key", base, meta(both, nil), "the environment of api was not recorded in capture:c for A, B; capture again (made without the project key, or before environment was set)"},
		{"a NAME listed later", meta(both, snapshot.Environment{"api": {"A": {"a1"}}}), meta(both, snapshot.Environment{"api": {"A": {"a1"}, "B": {"b"}}}), "the environment of api was not recorded in baseline:local for B; make the baseline again or rebase it (listed after it was made)"},
	} {
		got := strings.Join(environmentNotes(p, c.base, c.cur, "baseline:local", "capture:c"), "\n")
		if got != c.want {
			t.Errorf("%s:\n%q\nwant %q", c.name, got, c.want)
		}
	}
}

// TestEnvironmentFailsQuietly: a failing environment command stops the
// capture with exit 3, and neither its output nor its command line is
// shown.
func TestEnvironmentFailsQuietly(t *testing.T) {
	cfg, root := envProject(t, true, "TOKEN")
	write(t, cfg, strings.Replace(read(root, "driftgate.yaml"), `["cat", "env.txt"]`, `["sh", "-c", "echo TOKEN=topsecret; echo TOKEN=topsecret >&2; exit 1", "token-in-argv"]`, 1))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg)
	if code != ExitEnv || strings.Contains(out+errOut, "topsecret") || strings.Contains(out+errOut, "token-in-argv") || !strings.Contains(errOut, "environment of the service: the command failed (exit status 1)") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestEnvironmentNoKey: without a project key nothing is recorded.
func TestEnvironmentNoKey(t *testing.T) {
	cfg, root := envProject(t, false, "APP_ENV")
	write(t, filepath.Join(root, "env.txt"), "APP_ENV=local\n")
	if code, out, errOut := runCLI(t, "capture", "c", "--config", cfg); code != ExitClean || !strings.Contains(out, "environment: not recorded, no project key") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestEnvironmentVolatile: a value that changes between the runs of
// capture --repeat is named, and the runs do not agree.
func TestEnvironmentVolatile(t *testing.T) {
	cfg, root := envProject(t, true, "APP_ENV, NOW")
	write(t, cfg, strings.Replace(read(root, "driftgate.yaml"), `["cat", "env.txt"]`, `["sh", "-c", "echo APP_ENV=local; echo NOW=$$"]`, 1))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg, "--repeat", "2")
	if code != ExitDrift || !strings.Contains(out, "the environment of the service changed between the runs in NOW: leave it out") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestEnvironmentAccepted: accepting part of the drifts keeps the note for
// the rest; accepting the last takes the environment into the baseline,
// and the next run has no note.
func TestEnvironmentAccepted(t *testing.T) {
	cfg, root := envProject(t, true, "UPSTREAM_URL")
	env := filepath.Join(root, "env.txt")
	write(t, env, "UPSTREAM_URL=http://stub-one\n")
	if code, out, errOut := runCLI(t, "run", "--config", cfg); code != ExitClean {
		t.Fatalf("first run: %d\n%s\n%s", code, out, errOut)
	}
	write(t, env, "UPSTREAM_URL=http://stub-two\n")
	if code, out, _ := runCLI(t, "run", "--config", cfg); code != ExitDrift || !strings.Contains(out, "differs between baseline:local and capture:") {
		t.Fatalf("run under another environment: %d\n%s", code, out)
	}
	runCLI(t, "accept", "news", "--reason", "the upstream moved", "--config", cfg)
	if code, out, _ := runCLI(t, "run", "--config", cfg); code != ExitDrift || !strings.Contains(out, "differs between baseline:local") {
		t.Fatalf("run after a partial accept: %d\n%s", code, out)
	}
	runCLI(t, "accept", "feed", "--reason", "the upstream moved", "--config", cfg)
	if code, out, errOut := runCLI(t, "run", "--config", cfg); code != ExitClean || strings.Contains(out, "environment") {
		t.Fatalf("run after accepting all: %d\n%s\n%s", code, out, errOut)
	}
}

// TestAcceptsAll: the environment joins the baseline only when an accept
// leaves nothing open of a comparison of the whole catalog.
func TestAcceptsAll(t *testing.T) {
	drift := func(id string) report.Result { return report.Result{ID: id, Outcome: report.Drift} }
	r := &report.Report{Results: []report.Result{drift("a"), drift("b"), {ID: "c", Outcome: report.Drift, Expected: []string{"T-1"}}}, Accepted: []string{"a"}}
	if !acceptsAll(r, []string{"b"}) || acceptsAll(r, nil) {
		t.Error("open drifts")
	}
	r.Partial = true
	if acceptsAll(r, []string{"b"}) {
		t.Error("a comparison of part of the catalog")
	}
	r.Partial, r.PrivateMissing = false, []string{"p"}
	if acceptsAll(r, []string{"b"}) {
		t.Error("private requests not compared")
	}
}

// TestMergeEnvironment: accept takes the capture's values into the
// baseline's, and not under another key.
func TestMergeEnvironment(t *testing.T) {
	bm := &snapshot.Meta{Environment: snapshot.Environment{"": {"A": {"x"}}}, EnvironmentKey: "k"}
	if !mergeEnvironment(bm, &snapshot.Meta{Environment: snapshot.Environment{"": {"A": {"y"}, "B": {"z"}}}, EnvironmentKey: "k"}) ||
		strings.Join(bm.Environment[""]["A"], ",") != "x,y" || len(bm.Environment[""]["B"]) != 1 {
		t.Errorf("same key: %+v", bm.Environment)
	}
	if mergeEnvironment(bm, &snapshot.Meta{Environment: snapshot.Environment{"": {"A": {"w"}}}, EnvironmentKey: "other"}) {
		t.Error("merged under another key")
	}
}
