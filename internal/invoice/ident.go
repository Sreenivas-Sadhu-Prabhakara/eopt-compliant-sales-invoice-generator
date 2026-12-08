package invoice

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day written YYYY-MM-DD, or empty. Written that way two
// dates compare correctly as plain strings.
type Date string

// DateOf is the calendar day of t in t's own location.
func DateOf(t time.Time) Date { return Date(t.Format(time.DateOnly)) }

// Valid reports whether d is a real calendar day.
func (d Date) Valid() bool {
	_, err := time.Parse(time.DateOnly, string(d))
	return err == nil
}

// NormaliseTIN checks the shape of a Philippine Taxpayer Identification Number
// and returns it grouped: nine digits, optionally followed by a three- or
// five-digit branch code. A blank stays blank.
//
// Only the shape is checked. Whether a TIN was actually issued to the person
// named is something only the BIR can say.
func NormaliseTIN(raw string) (string, error) {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '-' || r == ' ':
		default:
			return "", fmt.Errorf("TIN %q may hold only digits and dashes", raw)
		}
	}
	d := digits.String()
	switch len(d) {
	case 0:
		return "", nil
	case 9:
		return d[:3] + "-" + d[3:6] + "-" + d[6:9], nil
	case 12, 14:
		return d[:3] + "-" + d[3:6] + "-" + d[6:9] + "-" + d[9:], nil
	}
	return "", fmt.Errorf("TIN %q has %d digits: expected 9, or 9 plus a 3- or 5-digit branch code", raw, len(d))
}

// tinHasBranch reports whether a normalised TIN carries its branch code.
func tinHasBranch(tin string) bool { return len(tin) > len("123-456-789") }

// clip trims s and cuts it to at most max runes, so no field typed or pasted
// into the tool can bloat the data file or a printed invoice.
func clip(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}
