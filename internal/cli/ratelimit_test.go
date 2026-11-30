package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/orangehill/driftgate/internal/capture"
	"github.com/orangehill/driftgate/internal/catalog"
	"github.com/orangehill/driftgate/internal/config"
)

// throttled serves a limit of limit requests under /api/ with Laravel's
// headers, then 429; /api/busy answers 429 itself (a code resent too
// soon) under the limit, which is not spent yet.
func throttled(t *testing.T, limit int64) string {
	var sent atomic.Int64
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-RateLimit-Limit", fmt.Sprint(limit))
		if r.URL.Path == "/api/busy" {
			w.Header().Set("X-RateLimit-Remaining", "1000")
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"message":"resent too soon"}`)
			return
		}
		n := sent.Add(1)
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprint(max(limit-n, 0)))
		if n > limit {
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"message":"Too Many Attempts."}`)
			return
		}
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	return srv.URL
}

func throttledProject(t *testing.T, url, requests string) string {
	root := t.TempDir()
	cfg := filepath.Join(root, "driftgate.yaml")
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\nmode: freeze\nlevel: values\ntarget:\n  base_url: %s\n", url))
	write(t, filepath.Join(root, "driftgate", "catalog.json"), `{"version":1,"requests":[`+requests+`]}`)
	t.Setenv("DRIFTGATE_STORE", filepath.Join(t.TempDir(), "store"))
	return cfg
}

// TestRateLimitedCapture: the application's own limit answers the second
// run of a capture, which the first stayed under. The capture stops with
// exit 3 and proposes target.rate_limits for every path the limit covers.
func TestRateLimitedCapture(t *testing.T) {
	cfg := throttledProject(t, throttled(t, 3), `
		{"id":"a","method":"GET","path":"/api/a","storage":"public"},
		{"id":"b","method":"GET","path":"/api/b/1","storage":"public"}`)
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg, "--repeat", "2")
	for _, want := range []string{"1 request was answered 429 Too Many Requests by the application's own rate limit", `- match: "/api/*"`, "per_minute: 2 "} {
		if !strings.Contains(errOut, want) {
			t.Errorf("missing %q", want)
		}
	}
	if code != ExitEnv {
		t.Fatalf("exit %d, want 3\n%s\n%s", code, out, errOut)
	}
}

// TestIntendedTooManyRequests: a route's own 429 under a limit not yet
// spent is its answer, and a repeated request exists to reach the limit;
// neither stops the capture.
func TestIntendedTooManyRequests(t *testing.T) {
	cfg := throttledProject(t, throttled(t, 2), `
		{"id":"busy","method":"GET","path":"/api/busy","storage":"public"},
		{"id":"burst","method":"GET","path":"/api/a","repeat":3,"storage":"public"}`)
	if code, out, errOut := runCLI(t, "capture", "c", "--config", cfg); code != ExitClean || strings.Contains(errOut, "rate limit") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestBurstNamed: a plain request after a repeat: that spent the limit is
// limited, and the report names the repeat as the cause.
func TestBurstNamed(t *testing.T) {
	cfg := throttledProject(t, throttled(t, 2), `
		{"id":"burst","method":"POST","path":"/api/a","repeat":3,"mutates":true,"storage":"public"},
		{"id":"after","method":"POST","path":"/api/b","mutates":true,"storage":"public"}`)
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg, "--allow-mutating-without-restore")
	if code != ExitEnv || !strings.Contains(errOut, ": after") || !strings.Contains(errOut, "burst with repeat: reaches the limit on purpose") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

// TestRateRules: the rule covers every path the limit counted, at 90% of
// the smallest limit, or the limited paths at the fallback without one.
func TestRateRules(t *testing.T) {
	p := &config.Project{}
	byID := (&catalog.Catalog{Requests: []catalog.Request{
		{ID: "a", Path: "/api/a"}, {ID: "b", Path: "/api/b/1"}, {ID: "c", Path: "/web/c"},
	}}).ByID()
	sum := &capture.Summary{RateLimit: map[string]int{"a": 60, "b": 40}}
	if got := rateRules(p, byID, sum, []string{"b"})[""]; got != (rateRule{match: "/api/*", perMinute: 36, limit: 40}) {
		t.Errorf("with the header: %+v", got)
	}
	if got := rateRules(p, byID, &capture.Summary{}, []string{"c"})[""]; got != (rateRule{match: "/web/*", perMinute: fallbackPerMinute}) {
		t.Errorf("without the header: %+v", got)
	}
}

// TestPathGlob: the first segment all paths share, or everything.
func TestPathGlob(t *testing.T) {
	for _, c := range []struct {
		paths []string
		want  string
	}{
		{[]string{"/api/a", "/api/b/1"}, "/api/*"},
		{[]string{"/api/a", "/web/b"}, "*"},
		{[]string{"/news"}, "*"},
		{nil, "*"},
	} {
		if got := pathGlob(c.paths); got != c.want {
			t.Errorf("%v: %q, want %q", c.paths, got, c.want)
		}
	}
}

// TestRunLimitedOnSecondCapture: the first run's second capture is the one
// the limit answers; no baseline is made.
func TestRunLimitedOnSecondCapture(t *testing.T) {
	cfg := throttledProject(t, throttled(t, 3), `
		{"id":"a","method":"GET","path":"/api/a","storage":"public"},
		{"id":"b","method":"GET","path":"/api/b","storage":"public"}`)
	code, out, errOut := runCLI(t, "run", "--config", cfg)
	if code != ExitEnv || !strings.Contains(errOut, "answered 429 Too Many Requests") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "driftgate", "baselines", "local")); err == nil {
		t.Fatal("a baseline was made")
	}
}

// TestCalibrateLimited: a limit that answers the capture at the measured
// concurrency leaves concurrency: auto undecided instead of reading the
// 429s as differences.
func TestCalibrateLimited(t *testing.T) {
	var inFlight atomic.Int64
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer inFlight.Add(-1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-RateLimit-Limit", "60")
		parallel := inFlight.Add(1) > 1
		time.Sleep(15 * time.Millisecond) // so requests sent at once overlap
		if parallel {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("X-RateLimit-Remaining", "59")
		fmt.Fprint(w, `{"id":1}`)
	})))
	t.Cleanup(srv.Close)
	var reqs []string
	for i := 0; i < 20; i++ {
		reqs = append(reqs, fmt.Sprintf(`{"id":"g%d","method":"GET","path":"/api/g%d","storage":"public"}`, i, i))
	}
	cfg := throttledProject(t, srv.URL, strings.Join(reqs, ","))
	write(t, cfg, fmt.Sprintf("version: 1\nproject: p\nmode: freeze\nlevel: values\ntarget:\n  base_url: %s\n  concurrency: auto\n", srv.URL))
	code, out, errOut := runCLI(t, "capture", "c", "--config", cfg, "--calibrate", "--repeat", "2")
	if code != ExitEnv || !strings.Contains(errOut, "concurrency: auto stays undecided: the application's rate limit answered the parallel capture") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}
