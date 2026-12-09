package state

import "testing"

// TestTableNames: with fold a name the server reports in another case is
// given back as the table is spelled, never as one of two tables that
// differ only in case; without it every name stays as it is.
func TestTableNames(t *testing.T) {
	tables := []string{"DynamicModule", "users", "Foo", "FOO"}
	for _, tc := range []struct {
		fold       bool
		name, want string
	}{
		{true, "dynamicmodule", "DynamicModule"},
		{true, "DynamicModule", "DynamicModule"},
		{true, "USERS", "users"},
		{true, "foo", "foo"}, // Foo and FOO: neither
		{true, "other", "other"},
		{false, "dynamicmodule", "dynamicmodule"},
		{false, "DynamicModule", "DynamicModule"},
	} {
		if got := newTableNames(tc.fold, tables).of(tc.name); got != tc.want {
			t.Errorf("fold %v: of(%q) = %q, want %q", tc.fold, tc.name, got, tc.want)
		}
	}
	for _, tc := range []struct {
		fold           bool
		name, db, want string
	}{
		{true, "app.dynamicmodule", "app", "dynamicmodule"},
		{true, "app.dynamicmodule", "App", "dynamicmodule"},
		{true, "App.x.y", "app", "x.y"},
		{false, "app.t", "App", "app.t"},
		{false, "app.t", "app", "t"},
		{true, "apple.t", "app", "apple.t"},
		{true, "app", "app", "app"},
	} {
		if got := newTableNames(tc.fold, nil).trim(tc.name, tc.db); got != tc.want {
			t.Errorf("fold %v: trim(%q, %q) = %q, want %q", tc.fold, tc.name, tc.db, got, tc.want)
		}
	}
	if !newTableNames(true, nil).same("App", "app") || newTableNames(false, nil).same("App", "app") {
		t.Error("same: database names compared with the wrong case rule")
	}
}
