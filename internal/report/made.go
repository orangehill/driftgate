package report

import (
	"fmt"
	"strings"
	"time"
)

// MadeNote says when the two compared sets were made and how far apart,
// so a set left over from an earlier attempt shows; "" when a time is not
// known. No threshold: the gap is the signal.
func (r *Report) MadeNote() string {
	against, err1 := time.Parse(time.RFC3339, r.AgainstCreated)
	tag, err2 := time.Parse(time.RFC3339, r.TagCreated)
	if err1 != nil || err2 != nil {
		return ""
	}
	gap, order := tag.Sub(against), "after"
	if gap < 0 {
		gap, order = -gap, "before"
	}
	return fmt.Sprintf("%s was made %s, %s %s %s", r.Tag, tag.UTC().Format("2006-01-02 15:04 UTC"), span(gap), order, r.Against)
}

// span writes a duration in the unit that reads best: minutes, hours or
// days.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		return plural(int(d.Round(time.Minute)/time.Minute), "minute")
	case d < 48*time.Hour:
		return plural(int(d.Round(time.Hour)/time.Hour), "hour")
	}
	return plural(int(d.Round(24*time.Hour)/(24*time.Hour)), "day")
}

// EnvironmentNote is the notes on the compared sets' environments, as one.
func (r *Report) EnvironmentNote() string { return strings.Join(r.Environment, "; ") }
