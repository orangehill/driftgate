package capture

import (
	"strings"
	"testing"
)

// TestReadEnvironment: only listed NAMEs are read; NUL-separated output
// keeps multi-line values whole; a NAME the output lacks reads as absent;
// a NAME given twice differently, or none of them, is an error that names
// no value.
func TestReadEnvironment(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7VJTUt9Us8cKj=\n-----END PRIVATE KEY-----"
	got, err := readEnvironment([]byte("APP_ENV=local\r\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7VJTUt9Us8cKj=\nOTHER=x\n"), []string{"APP_ENV", "UPSTREAM_URL"})
	if err != nil || len(got) != 2 || got["APP_ENV"] != "local" || got["UPSTREAM_URL"] != absent {
		t.Errorf("lines: %q, %v", got, err)
	}
	got, err = readEnvironment([]byte("KEY="+pem+"\x00APP_ENV=local\x00"), []string{"KEY", "APP_ENV"})
	if err != nil || got["KEY"] != pem || got["APP_ENV"] != "local" {
		t.Errorf("NUL-separated: %q, %v", got, err)
	}
	if _, err := readEnvironment([]byte("A=1\nA=topsecret\n"), []string{"A"}); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("twice: %v", err)
	}
	if _, err := readEnvironment([]byte("<html>error</html>"), []string{"A"}); err == nil {
		t.Error("none of the names: no error")
	}
	if got, _ := readEnvironment([]byte("A=1\nA=1\n"), []string{"A"}); got["A"] != "1" {
		t.Errorf("twice the same: %q", got)
	}
}
