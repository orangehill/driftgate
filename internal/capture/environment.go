package capture

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/procx"
	"github.com/orangehill/driftgate/internal/secret"
)

// envLine is a line of an environment command's output: NAME=value.
var envLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.]*)=(.*)$`)

// recordEnvironment runs the environment command of every service that
// has one (target.environment) and keeps, per NAME, a keyed name of its
// value (secret.RowValues), never the value. Without a project key
// nothing is recorded, as for row values.
func (r *runner) recordEnvironment(ctx context.Context) error {
	var namer *secret.RowValues
	for name := range r.services {
		t, _ := r.p.TargetFor(name)
		if t.Environment == nil {
			continue
		}
		if namer == nil {
			key, err := r.p.LoadKey()
			if errors.Is(err, secret.ErrNoKey) {
				fmt.Fprintln(r.out, "environment: not recorded, no project key")
				return nil
			}
			if err != nil {
				return envErr("environment: %v", err)
			}
			namer = key.RowValues()
			r.envKey = namer.ID()
		}
		out, err := commandOutput(ctx, r.p, *t.Environment, r.env)
		if err != nil {
			// Only the exit status: the output may be the environment.
			return envErr("environment of %s: %s: %v", ServiceName(name), procx.Line(t.Environment.Run), err)
		}
		names := map[string]string{}
		sc := bufio.NewScanner(bytes.NewReader(out))
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			if m := envLine.FindStringSubmatch(sc.Text()); m != nil {
				names[m[1]] = namer.Name("environment:"+name, m[1], m[2])
			}
		}
		if r.environment == nil {
			r.environment = map[string]map[string]string{}
		}
		r.environment[name] = names
	}
	return nil
}

// commandOutput runs a command as runCommand does and returns its standard
// output; its standard error is dropped, and nothing of either is logged.
func commandOutput(ctx context.Context, p *config.Project, c config.Command, env []string) ([]byte, error) {
	dir, stdin, err := p.CommandPaths(c)
	if err != nil {
		return nil, err
	}
	in, closeIn, err := openStdin(stdin)
	if err != nil {
		return nil, err
	}
	defer closeIn()
	cmd := procx.Command(ctx, c.Run[0], c.Run[1:]...)
	cmd.Dir, cmd.Stdin, cmd.Env = dir, in, append(secret.Environ(), env...)
	return procx.Output(cmd)
}

// ServiceName names a service in a message: "the service" for the only one.
func ServiceName(name string) string {
	if name == "" {
		return "the service"
	}
	return name
}
