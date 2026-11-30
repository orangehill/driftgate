package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/orangehill/driftgate/internal/capture"
	"github.com/orangehill/driftgate/internal/catalog"
	"github.com/orangehill/driftgate/internal/config"
)

// laravelHeaders are the rate-limit headers of Laravel's throttle
// middleware: the remaining count depends on how many requests came before
// in the window (several in parallel during a capture), and the reset time
// and Retry-After on the clock. A request sent past the limit (repeat: in
// the catalog) still compares its status, body and limit header.
const laravelHeaders = `  - name: x-ratelimit-remaining
    format: '\d+'
    reason: Laravel throttle; depends on the requests sent before in the same minute.
  - name: x-ratelimit-reset
    format: '\d{10}'
    reason: Laravel throttle; the time the limit resets (Unix seconds).
  - name: retry-after
    format: '\d+'
    reason: Laravel throttle; seconds until the limit resets.
`

// limitedIDs are the requests a rate limit of the application answered
// 429 (capture.Summary.Limited) that do not set repeat:, which exists to
// reach a limit: their responses are the limit's, not their routes'.
func limitedIDs(cat *catalog.Catalog, sum *capture.Summary) []string {
	repeated := map[string]bool{}
	for _, r := range cat.Requests {
		repeated[r.ID] = r.Repeat > 1
	}
	var out []string
	for _, id := range sum.Limited {
		if !repeated[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// limitedReport says which requests the application's own rate limit
// answered, and the target.rate_limits that spaces them, per service. It
// reports whether there were any: such a capture is no answer of the
// routes, and no baseline or comparison may be made from it.
func limitedReport(errOut io.Writer, p *config.Project, cat *catalog.Catalog, sum *capture.Summary) bool {
	ids := limitedIDs(cat, sum)
	if len(ids) == 0 {
		return false
	}
	what := "requests were"
	if len(ids) == 1 {
		what = "request was"
	}
	fmt.Fprintf(errOut, "\n%d %s answered 429 Too Many Requests by the application's own rate limit, not by their routes: %s\n", len(ids), what, listIDs(ids))
	fmt.Fprintf(errOut, "space them in %s, then capture again (a request meant to reach the limit sets repeat: in the catalog):\n", rel(p.Root, p.Layout.Config))
	byID := map[string]catalog.Request{}
	for _, r := range cat.Requests {
		byID[r.ID] = r
	}
	// The limit counts every request it covers, those it still let
	// through too: the rule covers the paths of all responses that carry
	// its header, or of the limited ones when none did.
	services := map[string][]string{}
	for _, id := range ids {
		services[p.Canonical(byID[id].Target)] = nil
	}
	limit := map[string]int{}
	for id, n := range sum.Throttled {
		s := p.Canonical(byID[id].Target)
		if _, ok := services[s]; ok {
			services[s] = append(services[s], byID[id].Path)
			if limit[s] == 0 || n < limit[s] {
				limit[s] = n
			}
		}
	}
	for _, id := range ids {
		if s := p.Canonical(byID[id].Target); limit[s] == 0 {
			services[s] = append(services[s], byID[id].Path)
		}
	}
	names := make([]string, 0, len(services))
	for s := range services {
		names = append(names, s)
	}
	sort.Strings(names)
	for _, s := range names {
		indent := "  "
		if len(p.Targets) == 0 {
			fmt.Fprintln(errOut, "  target:")
		} else {
			fmt.Fprintf(errOut, "  targets:\n    %s:\n", s)
			indent = "    "
		}
		fmt.Fprintf(errOut, "%s  rate_limits:\n%s    - match: %q\n", indent, indent, firstSegment(services[s]))
		if n := limit[s]; n > 0 {
			fmt.Fprintf(errOut, "%s      per_minute: %d   # 90%% of x-ratelimit-limit %d, if that limit is per minute (throttle:%d,1)\n", indent, max(n*9/10, 1), n, n)
		} else {
			fmt.Fprintf(errOut, "%s      per_minute: 50   # below the application's limit per minute\n", indent)
		}
	}
	return true
}

// firstSegment is the glob of the first path segment all paths share
// ("/api/*"), or "*".
func firstSegment(paths []string) string {
	seg := ""
	for i, path := range paths {
		s := "*"
		if rest, ok := strings.CutPrefix(path, "/"); ok {
			if j := strings.IndexByte(rest, '/'); j > 0 {
				s = "/" + rest[:j+1] + "*"
			}
		}
		if i > 0 && s != seg {
			return "*"
		}
		seg = s
	}
	if seg == "" {
		return "*"
	}
	return seg
}
