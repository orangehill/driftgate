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

// fallbackPerMinute spaces the requests of a limit that names no number:
// under Laravel's default throttle:60,1.
const fallbackPerMinute = 50

// limitedIDs are the requests a rate limit of the application answered
// 429 (capture.Summary.Limited) that do not set repeat:, which exists to
// reach a limit: their responses are the limit's, not their routes'.
func limitedIDs(byID map[string]catalog.Request, sum *capture.Summary) []string {
	var out []string
	for _, id := range sum.Limited {
		if byID[id].Repeat <= 1 {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// rateRule is the target.rate_limits entry proposed for a service: match,
// per_minute, and the limit the application named (0: none).
type rateRule struct {
	match     string
	perMinute int
	limit     int
}

// rateRules proposes a rule for each service with limited requests (ids).
// The limit counts every request it covers, those it still let through
// too: the rule covers the paths of all responses that carry its limit,
// or of the limited ones when none did, and spaces them at 90% of the
// smallest limit.
func rateRules(p *config.Project, byID map[string]catalog.Request, sum *capture.Summary, ids []string) map[string]rateRule {
	paths := map[string][]string{}
	limit := map[string]int{}
	for _, id := range ids {
		paths[p.Canonical(byID[id].Target)] = nil
	}
	for id, n := range sum.RateLimit {
		s := p.Canonical(byID[id].Target)
		if _, ok := paths[s]; ok {
			paths[s] = append(paths[s], byID[id].Path)
			if limit[s] == 0 || n < limit[s] {
				limit[s] = n
			}
		}
	}
	for _, id := range ids {
		if s := p.Canonical(byID[id].Target); limit[s] == 0 {
			paths[s] = append(paths[s], byID[id].Path)
		}
	}
	out := map[string]rateRule{}
	for s, ps := range paths {
		r := rateRule{match: pathGlob(ps), perMinute: fallbackPerMinute, limit: limit[s]}
		if r.limit > 0 {
			r.perMinute = max(r.limit*9/10, 1)
		}
		out[s] = r
	}
	return out
}

// limitedReport says which requests the application's own rate limit
// answered, and the target.rate_limits that spaces them, per service. It
// reports whether there were any: such a capture is no answer of the
// routes, and no baseline or comparison may be made from it.
func limitedReport(errOut io.Writer, p *config.Project, cat *catalog.Catalog, sum *capture.Summary) bool {
	byID := cat.ByID()
	ids := limitedIDs(byID, sum)
	if len(ids) == 0 {
		return false
	}
	fmt.Fprintf(errOut, "\n%d %s answered 429 Too Many Requests by the application's own rate limit, not by their routes: %s\n",
		len(ids), plural(len(ids), "request was", "requests were"), listIDs(ids))
	fmt.Fprintf(errOut, "space them in %s, then capture again (a request meant to reach the limit sets repeat: in the catalog):\n", rel(p.Root, p.Layout.Config))
	rules := rateRules(p, byID, sum, ids)
	names := make([]string, 0, len(rules))
	for s := range rules {
		names = append(names, s)
	}
	sort.Strings(names)
	for _, s := range names {
		r, indent := rules[s], "  "
		if len(p.Targets) == 0 {
			fmt.Fprintln(errOut, "  target:")
		} else {
			fmt.Fprintf(errOut, "  targets:\n    %s:\n", s)
			indent = "    "
		}
		why := "below the application's limit a minute"
		if r.limit > 0 {
			why = fmt.Sprintf("90%% of the application's limit of %d a minute", r.limit)
		}
		fmt.Fprintf(errOut, "%s  rate_limits:\n%s    - match: %q\n%s      per_minute: %d   # %s\n", indent, indent, r.match, indent, r.perMinute, why)
	}
	// A request that reaches the limit on purpose spends it for the
	// requests after it, which spacing does not help.
	var bursts []string
	for _, req := range cat.Requests {
		if _, ok := rules[p.Canonical(req.Target)]; ok && req.Repeat > 1 {
			bursts = append(bursts, req.ID)
		}
	}
	if len(bursts) > 0 {
		fmt.Fprintf(errOut, "%s with repeat: %s the limit on purpose: a request sent after it before the limit resets gets 429 too\n",
			listIDs(bursts), plural(len(bursts), "reaches", "reach"))
	}
	return true
}

// pathGlob is the glob of the first path segment all paths share
// ("/api/*"), or "*".
func pathGlob(paths []string) string {
	glob := ""
	for i, path := range paths {
		g := "*"
		if rest, ok := strings.CutPrefix(path, "/"); ok {
			if j := strings.IndexByte(rest, '/'); j > 0 {
				g = "/" + rest[:j+1] + "*"
			}
		}
		if i > 0 && g != glob {
			return "*"
		}
		glob = g
	}
	if glob == "" {
		return "*"
	}
	return glob
}
