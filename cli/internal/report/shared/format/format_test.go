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
