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
// Other lines are ignored.
var envLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_.]*)=(.*)$`)

// recordEnvironment runs the environment command of every service the
// capture sends to (target.environment) and keeps, per NAME, a keyed name
// of its value (secret.RowValues), never the value. Without a project key
// nothing is recorded, as for row values.
func (r *runner) recordEnvironment(ctx context.Context) error {
	namer := r.tr.values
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
		}
		out, err := commandOutput(ctx, r.p, *t.Environment, r.env)
		if err != nil {
			// Only the exit status: the output may be the environment.
			return envErr("environment of %s: %s: %v (run it by hand to see why)", config.ServiceLabel(name), procx.Line(t.Environment.Run), err)
		}
		names := map[string][]string{}
		sc := bufio.NewScanner(bytes.NewReader(out))
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			if m := envLine.FindStringSubmatch(sc.Text()); m != nil {
				names[m[1]] = []string{namer.Name("environment:"+name, m[1], m[2])}
			}
		}
		if sc.Err() != nil {
			return envErr("environment of %s: a line longer than 1 MiB", config.ServiceLabel(name))
		}
		if r.environment == nil {
			r.environment, r.envKey = map[string]map[string][]string{}, namer.ID()
		}
		r.environment[name] = names
	}
	return nil
}
