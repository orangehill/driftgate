package capture

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/orangehill/driftgate/internal/catalog"
	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/procx"
	"github.com/orangehill/driftgate/internal/secret"
	"github.com/orangehill/driftgate/internal/state"
)

// runCommand runs a command of seed, prepare or guards without a shell:
// from its dir (default the project root), with its stdin file as
// standard input.
func runCommand(ctx context.Context, p *config.Project, c config.Command, env []string, log io.Writer) error {
	dir, in, closeIn, err := commandSetup(p, c)
	if err != nil {
		return err
	}
	defer closeIn()
	return state.RunIn(ctx, dir, in, c.Run, env, log)
}

// commandOutput runs a command as runCommand does and returns its standard
// output. Its standard error is dropped and nothing of either is logged:
// the environment command's output may hold secrets.
func commandOutput(ctx context.Context, p *config.Project, c config.Command, env []string) ([]byte, error) {
	dir, in, closeIn, err := commandSetup(p, c)
	if err != nil {
		return nil, err
	}
	defer closeIn()
	cmd := procx.Command(ctx, c.Run[0], c.Run[1:]...)
	cmd.Dir, cmd.Stdin, cmd.Env = dir, in, append(secret.Environ(), env...)
	return procx.Output(cmd)
}

// commandSetup resolves a command's folder and opens its stdin file
// (CommandPaths), with the function that closes it.
func commandSetup(p *config.Project, c config.Command) (string, io.Reader, func(), error) {
	dir, stdin, err := p.CommandPaths(c)
	if err != nil {
		return "", nil, nil, err
	}
	in, closeIn, err := openStdin(stdin)
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", procx.Line(c.Run), err)
	}
	return dir, in, closeIn, nil
}

// openStdin opens the stdin file of a command (CommandPaths): a nil
// reader without one, and the function that closes it.
func openStdin(path string) (io.Reader, func(), error) {
	if path == "" {
		return nil, func() {}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("stdin: %w", err)
	}
	return f, func() { f.Close() }, nil
}

// checkAllCommands checks the commands a capture runs (checkCommands):
// prepare, the guards when there are units (requests that change data),
// and the command steps among all, the selected requests.
func checkAllCommands(p *config.Project, all []catalog.Request, units []unit) error {
	if err := checkCommands(p, "prepare", p.Prepare); err != nil {
		return err
	}
	// The environment commands of the services the requests go to, as
	// recordEnvironment runs them.
	checked := map[string]bool{}
	for _, req := range all {
		if t, err := p.TargetFor(req.Target); err == nil && t.Environment != nil && !checked[req.Target] {
			checked[req.Target] = true
			if err := checkCommands(p, "environment of "+config.ServiceLabel(req.Target), []config.Command{*t.Environment}); err != nil {
				return err
			}
		}
	}
	if len(units) > 0 {
		for _, g := range p.Guards {
			if err := checkCommands(p, fmt.Sprintf("guard %q", g.Name), []config.Command{g.Command}); err != nil {
				return err
			}
		}
	}
	for _, req := range all {
		if req.IsCommand() {
			if err := checkCommands(p, req.ID, []config.Command{stepCommand(req)}); err != nil {
				return err
			}
		}
	}
	return nil
}

// stepCommand is the command of a command step.
func stepCommand(req catalog.Request) config.Command {
	return config.Command{Run: req.Command, Dir: req.Dir, Stdin: req.Stdin}
}

// checkCommands checks the folders and stdin files of commands before the
// first of them runs: one that is missing stops the command before
// anything was changed, not halfway through.
func checkCommands(p *config.Project, what string, cmds []config.Command) error {
	for _, c := range cmds {
		if _, _, err := p.CommandPaths(c); err != nil {
			return envErr("%s: %v", what, err)
		}
	}
	return nil
}
