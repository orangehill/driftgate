package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// throttled serves a limit of limit requests under /api/ with Laravel's
// headers, then 429; /api/busy answers 429 without them, as a business
// rule or an upstream does.
func throttled(t *testing.T, limit int64) string {
	var sent atomic.Int64
	srv := httptest.NewServer(noDate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/busy" {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"message":"resent too soon"}`)
			return
		}
		w.Header().Set("X-RateLimit-Limit", fmt.Sprint(limit))
		if n := sent.Add(1); n > limit {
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

// TestIntendedTooManyRequests: a 429 without a rate limit's headers is the
// route's answer, and a repeated request exists to reach the limit; neither
// stops the capture.
func TestIntendedTooManyRequests(t *testing.T) {
	cfg := throttledProject(t, throttled(t, 2), `
		{"id":"busy","method":"GET","path":"/api/busy","storage":"public"},
		{"id":"burst","method":"GET","path":"/api/a","repeat":3,"storage":"public"}`)
	if code, out, errOut := runCLI(t, "capture", "c", "--config", cfg); code != ExitClean || strings.Contains(errOut, "rate limit") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

func TestFirstSegment(t *testing.T) {
	for _, c := range []struct {
		paths []string
		want  string
	}{
		{[]string{"/api/a", "/api/b/1"}, "/api/*"},
		{[]string{"/api/a", "/web/b"}, "*"},
		{[]string{"/news"}, "*"},
		{nil, "*"},
	} {
		if got := firstSegment(c.paths); got != c.want {
			t.Errorf("%v: %q, want %q", c.paths, got, c.want)
		}
	}
}
