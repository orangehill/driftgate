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

	"github.com/orangehill/driftgate/internal/secret"
)

// TestGenerateWithoutCatalog: a driftgate.yaml written by hand, without
// init, has no catalog file. generate starts from an empty catalog and
// --write creates it; another command still reports the missing file, so
// a misspelled layout path never reads as a catalog without requests.
func TestGenerateWithoutCatalog(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, filepath.Join(root, "routes-src.json"), `[{"method":"GET","path":"/api/news"}]`)
	write(t, cfg, "version: 1\nproject: shop\ntarget:\n  base_url: http://localhost:8000\ndiscover:\n  - adapter: command\n    command: [\"cat\", \"routes-src.json\"]\n")
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	runCLI(t, "discover", "--write", "--config", cfg)
	catPath := filepath.Join(root, "driftgate", "catalog.json")

	if code, _, errOut := runCLI(t, "coverage", "--config", cfg); code != ExitConfig || !strings.Contains(errOut, "catalog not found") {
		t.Fatalf("coverage without a catalog: exit %d, %q; want exit 2 naming the missing catalog", code, errOut)
	}
	if code, out, errOut := runCLI(t, "generate", "--check", "--config", cfg); code != ExitDrift || !strings.Contains(out, "1 added") {
		t.Fatalf("generate --check without a catalog: exit %d, %q %q; want exit 1 with the request added", code, out, errOut)
	}
	if _, err := os.Stat(catPath); err == nil {
		t.Fatal("generate --check wrote the catalog")
	}
	if code, out, errOut := runCLI(t, "generate", "--write", "--config", cfg); code != ExitClean || !strings.Contains(out, "1 added") {
		t.Fatalf("generate --write without a catalog: exit %d, %q %q", code, out, errOut)
	}
	raw, err := os.ReadFile(catPath)
	if err != nil || !strings.Contains(string(raw), "/api/news") {
		t.Fatalf("catalog after generate --write: %v, %s", err, raw)
	}
}

// TestFirstRunWithoutCatalog: the first run of such a project generates
// the catalog and makes the baseline.
func TestFirstRunWithoutCatalog(t *testing.T) {
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, filepath.Join(root, "routes-src.json"), `[{"method":"GET","path":"/api/news"}]`)
	write(t, cfg, fmt.Sprintf("version: 1\nproject: shop\ntarget:\n  base_url: %s\ndiscover:\n  - adapter: command\n    command: [\"cat\", \"routes-src.json\"]\n", srv.URL))
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	t.Setenv(secret.EnvKey, base64.StdEncoding.EncodeToString(make([]byte, secret.KeySize)))
	if code, out, errOut := runCLI(t, "run", "--config", cfg); code != ExitClean || !strings.Contains(out, "1 added") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}
