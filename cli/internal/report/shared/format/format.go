package format

import (
	"math"
	"strconv"
	"strings"
)

const Minus = "−"  // U+2212 MINUS SIGN, not U+002D HYPHEN-MINUS
const Absent = "—" // U+2014 EM DASH for absent values

// group inserts thousands separators into a string of digits.
func group(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	var b strings.Builder
	head := n % 3
	if head > 0 {
		b.WriteString(s[:head])
	}
	for i := head; i < n; i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func whole(v float64) string { return strconv.FormatFloat(math.Round(v), 'f', 0, 64) }

// A zero change wears no sign. "+0" reads as a rise that happened to be small;
// "0" reads as nothing happened, which is what it is. Rounding decides this,
// not the raw value, so a delta of 0.4 clusters prints "0" and not "+0".
func sign(v float64) string {
	switch {
	case v < 0:
		return Minus
	case v > 0:
		return "+"
	}
	return ""
}

// Signed swaps a LEADING ASCII hyphen for a true minus, and touches nothing
// else: a hyphen inside a date or an identifier stays ASCII (§ 6).
func Signed(s string) string {
	if strings.HasPrefix(s, "-") {
		return Minus + s[1:]
	}
	return s
}

// Money is MAGNITUDE ONLY. Use SMoney for anything that can be negative.
func Money(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return "$" + strconv.FormatFloat(a/1e9, 'f', 2, 64) + "B"
	case a >= 1e6:
		return "$" + strconv.FormatFloat(a/1e6, 'f', 2, 64) + "M"
	case a >= 1e3:
		return "$" + group(whole(a/1e3)) + "K"
	default:
		return "$" + whole(a)
	}
}

func SMoney(v float64) string { return sign(math.Round(v)) + Money(v) }

// USD is MAGNITUDE ONLY. Use SUSD for anything that can be negative.
func USD(v float64) string { return "$" + group(whole(math.Abs(v))) }

func SUSD(v float64) string { return sign(math.Round(v)) + USD(v) }

func minusOnly(v float64) string {
	if math.Round(v) < 0 {
		return Minus
	}
	return ""
}

// Amount formats a dollar amount without a plus sign. A negative amount
// that rounds to zero is shown as $0.
func Amount(v float64) string { return minusOnly(v) + USD(v) }

// AmountCompact formats an amount at Money's magnitude thresholds.
func AmountCompact(v float64) string { return minusOnly(v) + Money(v) }

func Pct(v float64, dp int) string {
	r := roundTo(v, dp)
	return Signed(strconv.FormatFloat(r, 'f', dp, 64)) + "%"
}

func SPct(v float64, dp int) string {
	r := roundTo(v, dp)
	return sign(r) + strconv.FormatFloat(math.Abs(r), 'f', dp, 64) + "%"
}

// roundTo rounds away from zero at the midpoint (math.Round) and normalizes
// negative zero, so -0.01 at 1dp prints "0.0%" rather than "−0.0%".
func roundTo(v float64, dp int) float64 {
	p := math.Pow(10, float64(dp))
	r := math.Round(v*p) / p
	if r == 0 {
		return 0
	}
	return r
}

func Count(v float64) string { return group(whole(math.Abs(v))) }

func SCount(v float64) string { return sign(math.Round(v)) + Count(v) }

// Compact is like Money but for non-currency magnitudes. Departs from formatting.md § 4
// in the K and default cases: the reference implementation passes a signed value to group(),
// which adds a thousands comma immediately after the sign, rendering e.g. "-,412"
// instead of "-412". This fixes that upstream defect to avoid visual parsing errors.
func Compact(v float64) string {
	a := math.Abs(v)
	switch {
	case a >= 1e9:
		return Signed(strconv.FormatFloat(v/1e9, 'f', 2, 64)) + "B"
	case a >= 1e6:
		return Signed(strconv.FormatFloat(v/1e6, 'f', 2, 64)) + "M"
	case a >= 1e3:
		s := ""
		if math.Round(v/1e3) < 0 {
			s = Minus
		}
		return s + group(whole(a/1e3)) + "K"
	default:
		s := ""
		if math.Round(v) < 0 {
			s = Minus
		}
		return s + group(whole(a))
	}
}
