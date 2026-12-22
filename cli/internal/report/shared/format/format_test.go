package format

import (
	"strings"
	"testing"
)

func TestFormatters(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Money millions", Money(4901234), "$4.90M"},
		{"Money thousands", Money(580100), "$580K"},
		{"Money units", Money(412), "$412"},
		{"Money billions", Money(12400000000), "$12.40B"},
		{"USD magnitude only", USD(-179839), "$179,839"},
		{"SUSD negative", SUSD(-179839), "−$179,839"},
		{"SPct negative", SPct(-42.8, 1), "−42.8%"},
		{"SPct rounds to zero", SPct(-0.04, 1), "0.0%"},
		{"Pct negative uses U+2212", Pct(-2.7, 1), "−2.7%"},
		{"Pct rounds half away from zero like SPct", Pct(2.25, 1), "2.3%"},
		{"Pct rounds to zero, no minus", Pct(-0.01, 1), "0.0%"},
		{"SCount zero wears no sign", SCount(0), "0"},
		{"Count groups", Count(2596), "2,596"},
		{"Signed leaves a date alone", Signed("2026-07-02"), "2026-07-02"},
		{"Signed converts a leading hyphen", Signed("-42.8"), "−42.8"},
		{"Compact negative hundreds", Compact(-412), "−412"},
		{"Compact negative thousands", Compact(-123456), "−123K"},
		{"Compact rounds to zero, no sign", Compact(-0.4), "0"},
		{"Compact positive wears no sign", Compact(412), "412"},
		{"Compact positive thousands wear no sign", Compact(123456), "123K"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestNoASCIIHyphenInNegatives(t *testing.T) {
	if strings.Contains(SUSD(-1), "-") {
		t.Errorf("SUSD(-1) contains ASCII hyphen: %q", SUSD(-1))
	}
	if strings.Contains(SPct(-1, 1), "-") {
		t.Errorf("SPct(-1, 1) contains ASCII hyphen: %q", SPct(-1, 1))
	}
}

// TestAmount covers the formatter formatting.md § 2 has no entry for: an
// exact figure that can legitimately be negative without being a delta.
// Cost Explorer returns refunds, credits and Savings Plans negations
// unfiltered, so a per-service breakdown carries them routinely, and USD
// alone prints −$1,204 as $1,204 (formatting.md § 3.1).
func TestAmount(t *testing.T) {
	tests := []struct {
		name, got, want string
	}{
		{"Amount negative", Amount(-1204), "−$1,204"},
		{"Amount rounds to zero, no sign", Amount(-0.4), "$0"},
		{"Amount zero", Amount(0), "$0"},
		{"Amount positive wears no plus", Amount(1204), "$1,204"},
		{"Amount groups millions", Amount(-1196500), "−$1,196,500"},

		{"AmountCompact under a thousand", AmountCompact(-412), "−$412"},
		{"AmountCompact at the thousands threshold", AmountCompact(-1000), "−$1K"},
		{"AmountCompact at the millions threshold", AmountCompact(-1000000), "−$1.00M"},
		{"AmountCompact at the billions threshold", AmountCompact(-1000000000), "−$1.00B"},
		{"AmountCompact thousands", AmountCompact(580000), "$580K"},
		{"AmountCompact millions", AmountCompact(4900000), "$4.90M"},
		{"AmountCompact rounds to zero, no sign", AmountCompact(-0.4), "$0"},
		{"AmountCompact zero", AmountCompact(0), "$0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %q, want %q", tt.got, tt.want)
			}
		})
	}

	// Every negative wears U+2212, never an ASCII hyphen: the exporter
	// normalises on the way out and a hyphen here would break alignment.
	for _, s := range []string{Amount(-1204), AmountCompact(-1204), AmountCompact(-1.2e6)} {
		if strings.Contains(s, "-") {
			t.Errorf("%q contains an ASCII hyphen", s)
		}
	}
}
