package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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
