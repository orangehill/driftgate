package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/orangehill/driftgate/internal/config"
)

// foreignVendor is the folder whose code a Composer project in root
// really runs when that is not root, "" otherwise. Composer's autoloader
// takes the project's folder from where its own files really are
// (vendor/composer/../..): a vendor/ linked to another checkout's, as a
// worktree that saves a composer install would have, loads that
// checkout's classes, and two versions compared are one. A project that
// sets its own config.vendor-dir is left alone.
func foreignVendor(root string) string {
	var manifest struct {
		Config struct {
			VendorDir string `json:"vendor-dir"`
		} `json:"config"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "composer.json"))
	if err != nil || json.Unmarshal(raw, &manifest) != nil || manifest.Config.VendorDir != "" {
		return ""
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root, "vendor", "composer"))
	if err != nil {
		return "" // not installed
	}
	base := filepath.Dir(filepath.Dir(real))
	a, errA := os.Stat(base)
	b, errB := os.Stat(root)
	if errA != nil || errB != nil || os.SameFile(a, b) {
		return ""
	}
	return base
}

// checkVendor stops a capture of a Composer project, in its root or in
// a folder a prepare command runs in, that runs another folder's code
// (foreignVendor).
func checkVendor(p *config.Project) error {
	roots := []string{p.Root}
	for _, c := range p.Prepare {
		if dir, _, err := p.CommandPaths(c); err == nil {
			roots = append(roots, dir)
		}
	}
	for _, root := range roots {
		if err := vendorErr(root); err != nil {
			return err
		}
	}
	return nil
}

// vendorErr is the error of a root that runs another folder's code.
func vendorErr(root string) error {
	if other := foreignVendor(root); other != "" {
		return envErr(fmt.Errorf("%s leads into %s: Composer loads the application's classes from there, so that code would answer the requests, not this folder's; run composer install in %s instead of linking vendor",
			filepath.Join(root, "vendor"), other, root))
	}
	return nil
}
