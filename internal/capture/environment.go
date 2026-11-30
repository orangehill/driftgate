package capture

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/secret"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// absent is the value a listed NAME the output lacks is keyed from: a
// record never holds a NUL (it separates records), so no value equals it.
const absent = "\x00absent"

// recordEnvironment runs the environment command of every service the
// capture sends to (target.environment) and keeps, per listed NAME, a
// keyed name of its value (secret.RowValues), never the value. Without a
// project key nothing is recorded, as for row values.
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
		out, err := commandOutput(ctx, r.p, t.Environment.Command, r.env)
		if err != nil {
			// Neither the output nor the command line: either may hold a
			// secret.
			return envErr("environment of %s: the command failed (%v); run it by hand to see why", config.ServiceLabel(name), exitStatus(err))
		}
		values, err := readEnvironment(out, t.Environment.Names)
		if err != nil {
			return envErr("environment of %s: %v", config.ServiceLabel(name), err)
		}
		names := map[string][]string{}
		for n, v := range values {
			names[n] = []string{namer.Name("environment:"+name, n, v)}
		}
		if r.environment == nil {
			r.environment, r.envKey = snapshot.Environment{}, namer.ID()
		}
		r.environment[name] = names
	}
	return nil
}

// readEnvironment reads the listed NAMEs from an environment command's
// output: NAME=value records, NUL-separated when the output holds a NUL
// (/proc/<pid>/environ, whose values may span lines), else one per line.
// A NAME the output lacks reads as absent; one given twice with different
// values, or an output with none of the NAMEs (an error page), is an
// error that names no value.
func readEnvironment(out []byte, listed []string) (map[string]string, error) {
	sep := byte('\n')
	if bytes.IndexByte(out, 0) >= 0 {
		sep = 0
	}
	values := map[string]string{}
	for _, rec := range bytes.Split(out, []byte{sep}) {
		n, v, ok := bytes.Cut(rec, []byte("="))
		if !ok || !slices.Contains(listed, string(n)) {
			continue
		}
		if sep == '\n' {
			v = bytes.TrimSuffix(v, []byte("\r"))
		}
		if old, seen := values[string(n)]; seen && old != string(v) {
			return nil, fmt.Errorf("%s is given twice with different values", n)
		}
		values[string(n)] = string(v)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("the output holds none of the names %s", strings.Join(listed, ", "))
	}
	for _, n := range listed {
		if _, ok := values[n]; !ok {
			values[n] = absent
		}
	}
	return values, nil
}

// exitStatus is how a command ended, without its output.
func exitStatus(err error) error {
	var ee interface{ ExitCode() int }
	if errors.As(err, &ee) {
		return fmt.Errorf("exit status %d", ee.ExitCode())
	}
	return err
}
