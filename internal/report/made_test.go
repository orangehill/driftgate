package report

import "testing"

// TestMadeNote: the note gives the compared set's time and its distance
// from the other, in the unit that reads best.
func TestMadeNote(t *testing.T) {
	for _, c := range []struct{ against, tag, want string }{
		{"2026-11-28T09:12:00Z", "2026-11-30T11:40:00Z", "capture:new was made 2026-11-30 11:40 UTC, 2 days after capture:old"},
		{"2026-11-30T11:40:00Z", "2026-11-30T11:10:00Z", "capture:new was made 2026-11-30 11:10 UTC, 30 minutes before capture:old"},
		{"2026-11-30T08:00:00Z", "2026-11-30T11:00:00Z", "capture:new was made 2026-11-30 11:00 UTC, 3 hours after capture:old"},
		{"", "2026-11-30T11:00:00Z", ""},
	} {
		r := &Report{Tag: "capture:new", Against: "capture:old", AgainstCreated: c.against, TagCreated: c.tag}
		if got := r.MadeNote(); got != c.want {
			t.Errorf("%q\nwant %q", got, c.want)
		}
	}
}
