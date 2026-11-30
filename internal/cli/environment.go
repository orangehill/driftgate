package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/orangehill/driftgate/internal/capture"
	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// environmentNotes compares the environments two sets recorded
// (target.environment): per service, the NAMEs whose value the compared
// set saw and the base never did, and the NAMEs only one side has. Only
// names, never values. It also says when a side did not record a service
// the configuration asks for, or named it under another key.
func environmentNotes(p *config.Project, base, cur namedSet) ([]string, error) {
	bm, err := base.set.Meta()
	if err != nil {
		return nil, err
	}
	cm, err := cur.set.Meta()
	if err != nil {
		return nil, err
	}
	var be, ce map[string]map[string][]string
	if bm != nil {
		be = bm.Environment
	}
	if cm != nil {
		ce = cm.Environment
	}
	if be != nil && ce != nil && bm.EnvironmentKey != cm.EnvironmentKey {
		return []string{fmt.Sprintf("the environment was not compared: %s and %s named it under different project keys", base.name, cur.name)}, nil
	}
	var notes []string
	for _, s := range p.TargetNames() {
		t, _ := p.TargetFor(s)
		s = p.Canonical(s)
		b, c := be[s], ce[s]
		switch {
		case t.Environment == nil:
			continue
		case b == nil || c == nil:
			var missing []string
			if b == nil {
				missing = append(missing, base.name)
			}
			if c == nil {
				missing = append(missing, cur.name)
			}
			notes = append(notes, fmt.Sprintf("the environment of %s was not recorded in %s (a project key is needed); capture again", capture.ServiceName(s), strings.Join(missing, " nor ")))
			continue
		}
		var differ []string
		for n := range keysOf(b, c) {
			if seen := b[n]; len(c[n]) == 0 || len(seen) == 0 || !slices.Contains(seen, c[n][0]) {
				differ = append(differ, n)
			}
		}
		if len(differ) > 0 {
			sort.Strings(differ)
			notes = append(notes, fmt.Sprintf("the environment of %s differs between %s and %s in %s: drifts may come from it, not from the code", capture.ServiceName(s), base.name, cur.name, listIDs(differ)))
		}
	}
	return notes, nil
}

// environmentRepeat names the environment NAMEs whose value changed between
// the runs of capture --repeat: a value that changes by itself (a time, a
// process id) would mark every comparison, so it is reported here, and the
// runs do not agree.
func environmentRepeat(out io.Writer, p *config.Project, tags []string) (bool, error) {
	var first map[string]map[string][]string
	volatile := map[string][]string{}
	for i, tag := range tags {
		set, err := p.Capture(tag)
		if err != nil {
			return false, failed(err)
		}
		m, err := set.Meta()
		if err != nil || m == nil {
			return false, err
		}
		if i == 0 {
			first = m.Environment
			continue
		}
		for s, names := range m.Environment {
			for n := range keysOf(first[s], names) {
				if !slices.Equal(first[s][n], names[n]) && !slices.Contains(volatile[s], n) {
					volatile[s] = append(volatile[s], n)
				}
			}
		}
	}
	for _, s := range slices.Sorted(maps.Keys(volatile)) {
		sort.Strings(volatile[s])
		fmt.Fprintf(out, "\nthe environment of %s changed between the runs in %s: leave %s out of its environment command\n",
			capture.ServiceName(s), listIDs(volatile[s]), plural(len(volatile[s]), "it", "them"))
	}
	return len(volatile) > 0, nil
}

// mergeEnvironment adds the environment values of an accepted capture to
// those its baseline knows, so an accepted change of the environment is
// not noted again.
func mergeEnvironment(bm, cm *snapshot.Meta) bool {
	if cm.Environment == nil || bm.EnvironmentKey != "" && bm.EnvironmentKey != cm.EnvironmentKey {
		return false
	}
	changed := false
	if bm.Environment == nil {
		bm.Environment, bm.EnvironmentKey = map[string]map[string][]string{}, cm.EnvironmentKey
	}
	for s, names := range cm.Environment {
		if bm.Environment[s] == nil {
			bm.Environment[s] = map[string][]string{}
		}
		for n, vals := range names {
			for _, v := range vals {
				if !slices.Contains(bm.Environment[s][n], v) {
					bm.Environment[s][n] = append(bm.Environment[s][n], v)
					changed = true
				}
			}
		}
	}
	return changed
}

// keysOf is the set of the keys of two maps.
func keysOf(a, b map[string][]string) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}
