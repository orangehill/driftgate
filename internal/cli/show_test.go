package cli

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orangehill/driftgate/internal/secret"
)

// TestShow: show prints a stored record and its body; a private body only
// with --show-private, and an unknown request is named.
func TestShow(t *testing.T) {
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"path":%q,"items":[1,2]}`, r.URL.Path)
	})))
	t.Cleanup(srv.Close)
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\ntarget:\n  base_url: %s\n", srv.URL))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[
		{"id":"news","method":"GET","path":"/news","storage":"public"},
		{"id":"me","method":"GET","path":"/me","storage":"private"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	if code, out, errOut := runCLI(t, "capture", "c", "--config", cfg); code != ExitClean {
		t.Fatalf("capture: %d\n%s\n%s", code, out, errOut)
	}

	code, out, _ := runCLI(t, "show", "c", "news", "--config", cfg)
	if code != ExitClean || !strings.Contains(out, `"status": 200`) || !strings.Contains(out, "\"path\": \"/news\",\n  \"items\"") {
		t.Errorf("public: exit %d\n%s", code, out)
	}
	code, out, _ = runCLI(t, "show", "capture:c", "me", "--config", cfg)
	if code != ExitClean || !strings.Contains(out, "--show-private shows it") || strings.Contains(out, "/me\"") {
		t.Errorf("private without the flag: exit %d\n%s", code, out)
	}
	code, out, errOut := runCLI(t, "show", "c", "me", "--config", cfg, "--show-private")
	if code != ExitClean || !strings.Contains(out, `"path": "/me"`) || !strings.Contains(errOut, "on your own machine only") {
		t.Errorf("private with the flag: exit %d\n%s\n%s", code, out, errOut)
	}
	if code, _, errOut := runCLI(t, "show", "c", "nothing", "--config", cfg); code == ExitClean || !strings.Contains(errOut, "nothing") {
		t.Errorf("unknown request: exit %d\n%s", code, errOut)
	}
}

// TestCompareSaysWhenMade: a comparison of two captures names when the
// compared one was made and how far from the other.
func TestCompareSaysWhenMade(t *testing.T) {
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\ntarget:\n  base_url: %s\n", srv.URL))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[{"id":"news","method":"GET","path":"/news","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	for _, tag := range []string{"old", "new"} {
		if code, out, errOut := runCLI(t, "capture", tag, "--config", cfg); code != ExitClean {
			t.Fatalf("capture %s: %d\n%s\n%s", tag, code, out, errOut)
		}
	}
	code, out, errOut := runCLI(t, "compare", "new", "--against", "capture:old", "--config", cfg)
	if code != ExitClean || !strings.Contains(out, "capture:new was made ") || !strings.Contains(out, " after capture:old") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestWriteBody: JSON is indented, text keeps its lines, and a control
// character of a response is shown escaped.
func TestWriteBody(t *testing.T) {
	var b strings.Builder
	writeBody(&b, []byte("line one\n\x1b[31mred\x1b[0m\n"))
	writeBody(&b, []byte("{\"a\":\"\u009b\"}"))
	writeBody(&b, []byte{0xff, 0x00})
	want := "line one\n\\u001b[31mred\\u001b[0m\n{\n  \"a\": \"\\u009b\"\n}\n<2 bytes, not text>\n"
	if b.String() != want {
		t.Errorf("%q\nwant %q", b.String(), want)
	}
}
