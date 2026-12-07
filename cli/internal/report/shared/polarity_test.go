package shared

import "testing"

// TestTone verifies the (direction, polarity) → tone mapping matches
// the KPI table in modules.md exactly: coral for worse, aqua for better,
// empty string for neutral and for zero direction.
func TestTone(t *testing.T) {
	tests := []struct {
		direction int
		polarity  Polarity
		want      string
	}{
		{+1, HigherIsWorse, "bad"},
		{-1, HigherIsWorse, "good"},
		{0, HigherIsWorse, ""},
		{+1, HigherIsBetter, "good"},
		{-1, HigherIsBetter, "bad"},
		{0, HigherIsBetter, ""},
		{+1, Neutral, ""},
		{-1, Neutral, ""},
		{0, Neutral, ""},
	}

	for _, tt := range tests {
		got := Tone(tt.direction, tt.polarity)
		if got != tt.want {
			t.Errorf("Tone(%d, %v) = %q; want %q", tt.direction, tt.polarity, got, tt.want)
		}
	}
}
