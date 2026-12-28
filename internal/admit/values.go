package admit

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// Hundredths is a mark held exactly as an integer number of hundredths of a
// mark: 87.5 is 8750. Marks are never binary floats, so 0.1 + 0.2 is 0.3.
type Hundredths int64

// MaxMark keeps a typing slip from passing as a real mark.
const MaxMark = 100000 * 100

// ParseMark reads a mark typed as digits with at most two decimals. A blank is
// an error, never zero: a mark nobody typed is missing, not nought.
func ParseMark(raw string) (Hundredths, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("no mark was typed")
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (frac == "" || len(frac) > 2) {
		return 0, fmt.Errorf("%q: give a mark with at most two decimals", raw)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%q is not a mark: use digits and one decimal point", raw)
			}
		}
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > MaxMark/100 {
		return 0, fmt.Errorf("%q is too large to be a mark", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return Hundredths(w*100 + f), nil
}

// String writes a mark back the way people write it: 87.5, 90, 66.67.
func (h Hundredths) String() string {
	s := fmt.Sprintf("%d.%02d", int64(h)/100, int64(h)%100)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// Decimal writes an exact rational to places decimals, rounding half up (away
// from zero; scores are never negative). It is for display only: ranking always
// compares the exact value.
func Decimal(r *big.Rat, places int) string {
	return r.FloatString(places) // big.Rat.FloatString rounds half away from zero
}

// Date is a calendar date, YYYY-MM-DD, with no time and no time zone.
type Date string

// ParseDate checks a date. A blank is allowed and stays blank.
func ParseDate(raw string) (Date, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", fmt.Errorf("%q is not a date: use YYYY-MM-DD", raw)
	}
	if t.Year() < 1900 || t.Year() > 2200 {
		return "", fmt.Errorf("%q is not a date this tool will use", raw)
	}
	return Date(t.Format("2006-01-02")), nil
}

// DateOf is the calendar date of a moment, in the machine's own zone.
func DateOf(t time.Time) Date { return Date(t.Local().Format("2006-01-02")) }
