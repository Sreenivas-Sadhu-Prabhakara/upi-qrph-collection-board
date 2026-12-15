package collect

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone: the day a technician says
// money changed hands, or the day an invoice was raised.
//
// It is kept apart from time.Time on purpose. This tool records two different
// kinds of instant and they must never be confused:
//
//   - Entry.RecordedAt is a time.Time, taken from this machine's clock when the
//     row was appended. Nobody supplies it and nothing can change it.
//   - Entry.CollectedOn is a Date, asserted by the person doing the recording.
//     It is their claim about the world, not this tool's observation of it.
//
// A collection entered on Monday for cash taken on Saturday has a Saturday
// CollectedOn and a Monday RecordedAt, and the interface shows both, labelled.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// NewDate builds a day.
func NewDate(year int, month time.Month, day int) Date {
	return Date{Year: year, Month: month, Day: day}
}

// DateOf is the calendar day of an instant in the machine's own location.
func DateOf(t time.Time) Date {
	year, month, day := t.Date()
	return Date{Year: year, Month: month, Day: day}
}

// Today is the machine's current day.
func Today() Date { return DateOf(time.Now()) }

// Zero is true for a date nobody has set.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String is the ISO form, which is what the JSON file and every export carry.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// Time is midnight on the day, in UTC, used only for comparisons.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Before is true when d falls earlier than other.
func (d Date) Before(other Date) bool { return d.Time().Before(other.Time()) }

// After is true when d falls later than other.
func (d Date) After(other Date) bool { return other.Time().Before(d.Time()) }

// Equal is true for the same day.
func (d Date) Equal(other Date) bool { return d == other }

// AddDays moves the day, handling month and year ends.
func (d Date) AddDays(n int) Date { return DateOf(d.Time().AddDate(0, 0, n)) }

// DaysUntil is the whole days from d to other, negative when other is earlier.
func (d Date) DaysUntil(other Date) int {
	return int(other.Time().Sub(d.Time()).Hours() / 24)
}

// ParseDate reads the ISO form. An empty string is the zero date rather than an
// error, so an optional date field can be left blank.
func ParseDate(raw string) (Date, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return Date{}, nil
	}
	parsed, err := time.Parse("2006-01-02", text)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date — write it as 2026-01-31", raw)
	}
	return DateOf(parsed), nil
}

// MarshalJSON writes the ISO string, so the data file reads as dates rather
// than as three numbers.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads the ISO string, and also the three-number object an older
// file might hold.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		parsed, err := ParseDate(text)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var parts struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return fmt.Errorf("%s is not a date", raw)
	}
	*d = Date{Year: parts.Year, Month: parts.Month, Day: parts.Day}
	return nil
}
