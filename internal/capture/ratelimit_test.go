package capture

import (
	"testing"

	"github.com/orangehill/driftgate/internal/snapshot"
)

// TestRateLimit: only a spent limit's 429 (x-ratelimit-remaining: 0) is
// the limit's answer; a route's own 429 keeps its retry-after.
func TestRateLimit(t *testing.T) {
	for _, c := range []struct {
		name    string
		status  int
		headers [][2]string
		limit   int
		limited bool
	}{
		{"spent", 429, [][2]string{{"retry-after", "60"}, {"x-ratelimit-limit", "60"}, {"x-ratelimit-remaining", "0"}}, 60, true},
		{"spent, no retry-after", 429, [][2]string{{"x-ratelimit-limit", "60"}, {"x-ratelimit-remaining", "0"}}, 60, true},
		{"route's own under the limit", 429, [][2]string{{"retry-after", "30"}, {"x-ratelimit-limit", "60"}, {"x-ratelimit-remaining", "41"}}, 60, false},
		{"retry-after alone", 429, [][2]string{{"retry-after", "30"}}, 0, false},
		{"counted, answered", 200, [][2]string{{"x-ratelimit-limit", "60"}, {"x-ratelimit-remaining", "0"}}, 60, false},
		{"not a number", 200, [][2]string{{"x-ratelimit-limit", "60;w=60"}}, 0, false},
	} {
		limit, limited := rateLimit(&snapshot.Record{Status: c.status, Headers: c.headers})
		if limit != c.limit || limited != c.limited {
			t.Errorf("%s: %d %v, want %d %v", c.name, limit, limited, c.limit, c.limited)
		}
	}
}
