package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orangehill/driftgate/internal/config"
)

// composerTree writes a Composer project with an installed vendor/ in dir.
func composerTree(t *testing.T, dir, manifest string) {
	t.Helper()
	write(t, filepath.Join(dir, "composer.json"), manifest)
	write(t, filepath.Join(dir, "vendor", "composer", "autoload_real.php"), "<?php\n")
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

// TestForeignVendor: a worktree whose vendor/, or vendor/composer, leads
// into another checkout runs that checkout's classes.
func TestForeignVendor(t *testing.T) {
	main := filepath.Join(t.TempDir(), "main")
	composerTree(t, main, `{}`)
	if got := foreignVendor(main); got != "" {
		t.Errorf("own vendor/: %q", got)
	}

	linked := filepath.Join(t.TempDir(), "wt")
	write(t, filepath.Join(linked, "composer.json"), `{}`)
	symlink(t, filepath.Join(main, "vendor"), filepath.Join(linked, "vendor"))
	if got := foreignVendor(linked); !sameDir(t, got, main) {
		t.Errorf("linked vendor/: %q, want %s", got, main)
	}

	inner := filepath.Join(t.TempDir(), "wt2")
	write(t, filepath.Join(inner, "composer.json"), `{}`)
	symlink(t, filepath.Join(main, "vendor", "composer"), filepath.Join(inner, "vendor", "composer"))
	if got := foreignVendor(inner); !sameDir(t, got, main) {
		t.Errorf("linked vendor/composer: %q, want %s", got, main)
	}

	own := filepath.Join(t.TempDir(), "wt3")
	write(t, filepath.Join(own, "composer.json"), `{"config":{"vendor-dir":"lib/vendor"}}`)
	symlink(t, filepath.Join(main, "vendor"), filepath.Join(own, "vendor"))
	if got := foreignVendor(own); got != "" {
		t.Errorf("config.vendor-dir: %q", got)
	}

	// PHP's empty config ([]) and the default vendor-dir keep the check.
	for i, manifest := range []string{`{"config":[]}`, `{"config":{"vendor-dir":"vendor/"}}`} {
		dir := filepath.Join(t.TempDir(), fmt.Sprint("wt-config-", i))
		write(t, filepath.Join(dir, "composer.json"), manifest)
		symlink(t, filepath.Join(main, "vendor"), filepath.Join(dir, "vendor"))
		if got := foreignVendor(dir); !sameDir(t, got, main) {
			t.Errorf("%s: %q, want %s", manifest, got, main)
		}
	}

	// The project reached through a link of its own folder is still itself.
	alias := filepath.Join(t.TempDir(), "alias")
	symlink(t, main, alias)
	if got := foreignVendor(alias); got != "" {
		t.Errorf("project through a link: %q", got)
	}

	if got := foreignVendor(t.TempDir()); got != "" {
		t.Errorf("no Composer project: %q", got)
	}
}

// TestCaptureRefusesForeignVendor: capture stops with exit 3 before it
// sends anything.
func TestCaptureRefusesForeignVendor(t *testing.T) {
	main := filepath.Join(t.TempDir(), "main")
	composerTree(t, main, `{}`)
	root := t.TempDir()
	write(t, filepath.Join(root, "composer.json"), `{}`)
	symlink(t, filepath.Join(main, "vendor"), filepath.Join(root, "vendor"))
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\ntarget:\n  base_url: %s\n", "http://127.0.0.1:9"))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[{"id":"a","method":"GET","path":"/a","storage":"public"}]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg)
	if code != ExitEnv || !strings.Contains(errOut, "run composer install in") || strings.Contains(out, "captured") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestCheckVendorPrepareDir: an application in a folder a prepare command
// runs in, apart from driftgate.yaml, is checked as well.
func TestCheckVendorPrepareDir(t *testing.T) {
	main := filepath.Join(t.TempDir(), "main")
	composerTree(t, main, `{}`)
	root := t.TempDir()
	app := filepath.Join(root, "app")
	write(t, filepath.Join(app, "composer.json"), `{}`)
	symlink(t, filepath.Join(main, "vendor"), filepath.Join(app, "vendor"))
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, "version: 1\nproject: p\ntarget:\n  base_url: http://127.0.0.1:9\nprepare:\n  - run: [\"true\"]\n    dir: app\n")
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	p, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkVendor(context.Background(), p); err == nil || !strings.Contains(err.Error(), "run composer install in "+app) {
		t.Fatalf("%v", err)
	}
}

// TestCheckVendorRemote: services that all run elsewhere (a staging
// server) run their own code; the local vendor/ does not matter.
func TestCheckVendorRemote(t *testing.T) {
	main := filepath.Join(t.TempDir(), "main")
	composerTree(t, main, `{}`)
	root := t.TempDir()
	write(t, filepath.Join(root, "composer.json"), `{}`)
	symlink(t, filepath.Join(main, "vendor"), filepath.Join(root, "vendor"))
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, "version: 1\nproject: p\ntarget:\n  base_url: https://203.0.113.10\n  allow_hosts: [203.0.113.10]\n")
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	p, err := config.Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkVendor(context.Background(), p); err != nil {
		t.Fatalf("remote service: %v", err)
	}
}
