package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/orangehill/driftgate/internal/config"
)

// foreignVendor is the folder whose code the Composer project in root
// really runs, when that is not root; "" otherwise. Composer's autoloader
// takes the project folder from where its own files really are
// (vendor/composer/../..), so a vendor/ linked to another checkout's runs
// that checkout's classes. A project with its own config.vendor-dir is
// left alone.
func foreignVendor(root string) string {
	var manifest struct {
		Config json.RawMessage `json:"config"`
	}
	if json.Unmarshal([]byte(read(root, "composer.json")), &manifest) != nil {
		return ""
	}
	var settings struct {
		VendorDir string `json:"vendor-dir"`
	}
	// PHP writes an empty config as [], which holds no vendor-dir.
	if json.Unmarshal(manifest.Config, &settings) == nil && settings.VendorDir != "" && filepath.Clean(settings.VendorDir) != "vendor" {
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

// checkVendor stops a capture whose Composer project, in the project root
// or in a folder a prepare command runs in, runs another folder's code
// (foreignVendor). A project whose services all run elsewhere (a staging
// server) runs their code, whatever this folder holds.
func checkVendor(ctx context.Context, p *config.Project) error {
	local := false
	for _, t := range p.Services() {
		local = local || t.Local(ctx)
	}
	if !local {
		return nil
	}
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
		return envErr(fmt.Errorf("%s links to %s: Composer would run that folder's code; run composer install in %s", filepath.Join(root, "vendor"), other, root))
	}
	return nil
}
