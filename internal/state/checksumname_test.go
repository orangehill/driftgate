package state

import "testing"

// TestChecksumName: a CHECKSUM TABLE row is matched to the requested table
// also when the server answers in lower case (lower_case_table_names=2), and
// never to the wrong one of two names that differ only in case.
func TestChecksumName(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		tables       []string
		want         string
	}{
		{"app.users", "app.", []string{"users"}, "users"},
		{"app.dynamicmodule", "app.", []string{"DynamicModule", "users"}, "DynamicModule"},
		{"App.dynamicmodule", "App.", []string{"DynamicModule"}, "DynamicModule"},
		{"app.dynamicmodule", "App.", []string{"DynamicModule"}, "DynamicModule"},
		{"app.Foo", "app.", []string{"foo", "Foo"}, "Foo"},
		{"app.foo", "app.", []string{"Foo", "FOO"}, "foo"},
		{"app.other", "app.", []string{"users"}, "other"},
	} {
		if got := checksumName(tc.name, tc.prefix, tc.tables); got != tc.want {
			t.Errorf("checksumName(%q, %q, %v) = %q, want %q", tc.name, tc.prefix, tc.tables, got, tc.want)
		}
	}
}
