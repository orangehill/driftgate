package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/orangehill/driftgate/internal/config"
	"github.com/orangehill/driftgate/internal/snapshot"
)

// environmentNotes compares the environments two sets recorded
// (target.environment), for each service both sent requests to and each
// NAME the configuration lists: the NAMEs whose value the compared set saw
// and the base never did, and those a side did not record. Only names,
// never values.
func environmentNotes(p *config.Project, bm, cm *snapshot.Meta, baseName, curName string) []string {
	if bm == nil || cm == nil {
		return nil
	}
	if bm.Environment != nil && cm.Environment != nil && bm.EnvironmentKey != cm.EnvironmentKey {
		return []string{fmt.Sprintf("the environment was not compared: %s and %s named it under different project keys", baseName, curName)}
	}
	var notes []string
	for _, s := range p.TargetNames() {
		t, _ := p.TargetFor(s)
		s = p.Canonical(s)
		_, inBase := bm.Origins[s]
		_, inCur := cm.Origins[s]
		if t.Environment == nil || !inBase || !inCur {
			continue
		}
		b, c := bm.Environment[s], cm.Environment[s]
		var differ, noBase, noCur []string
		for _, n := range t.Environment.Names {
			switch {
			case len(b[n]) == 0:
				noBase = append(noBase, n)
			case len(c[n]) == 0:
				noCur = append(noCur, n)
			case !slices.Contains(b[n], c[n][0]): // a capture holds one value
				differ = append(differ, n)
			}
		}
		label := config.ServiceLabel(s)
		if len(differ) > 0 {
			notes = append(notes, fmt.Sprintf("the environment of %s differs between %s and %s in %s: drifts may come from it, not from the code", label, baseName, curName, listIDs(differ)))
		}
		for _, side := range []struct {
			names []string
			set   string
			none  bool
		}{{noBase, baseName, b == nil}, {noCur, curName, c == nil}} {
			if len(side.names) == 0 {
				continue
			}
			why := "listed after it was made"
			if side.none {
				why = "made without the project key, or before environment was set"
			}
			notes = append(notes, fmt.Sprintf("the environment of %s was not recorded in %s for %s; %s (%s)", label, side.set, listIDs(side.names), again(side.set), why))
		}
	}
	return notes
}

// again says how a set gets a value it lacks: a baseline is made again or
// rebased, a capture is captured again.
func again(set string) string {
	if strings.HasPrefix(set, "baseline:") {
		return "make the baseline again or rebase it"
	}
	return "capture again"
}

// environmentRepeat names the environment NAMEs whose value changed between
// the runs of capture --repeat: a value that changes by itself (a time, a
// process id) would mark every comparison, so it is reported here, and the
// runs do not agree.
func environmentRepeat(out io.Writer, p *config.Project, tags []string) (bool, error) {
	var first snapshot.Environment
	volatile := map[string][]string{}
	for i, tag := range tags {
		set, err := p.Capture(tag)
		if err != nil {
			return false, failed(err)
		}
		m, err := set.Meta()
		if err != nil {
			return false, envErr(err)
		}
		if m == nil {
			return false, envErr(fmt.Errorf("capture %s has no meta.json", tag))
		}
		if i == 0 {
			first = m.Environment
			continue
		}
		for s := range keysOf(first, m.Environment) {
			for n := range keysOf(first[s], m.Environment[s]) {
				if !slices.Equal(first[s][n], m.Environment[s][n]) && !slices.Contains(volatile[s], n) {
					volatile[s] = append(volatile[s], n)
				}
			}
		}
	}
	for _, s := range slices.Sorted(maps.Keys(volatile)) {
		sort.Strings(volatile[s])
		fmt.Fprintf(out, "\nthe environment of %s changed between the runs in %s: leave %s out of environment.names\n",
			config.ServiceLabel(s), listIDs(volatile[s]), plural(len(volatile[s]), "it", "them"))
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
		bm.Environment, bm.EnvironmentKey = snapshot.Environment{}, cm.EnvironmentKey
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
func keysOf[V any](a, b map[string]V) map[string]bool {
	out := map[string]bool{}
	for k := range a {
		out[k] = true
	}
	for k := range b {
		out[k] = true
	}
	return out
}
