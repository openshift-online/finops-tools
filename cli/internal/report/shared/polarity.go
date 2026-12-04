package shared

// Polarity is a property of the metric, not of the sign (R-4.5).
// It determines how direction maps to tone: coral for worse, aqua for better.
type Polarity int

const (
	HigherIsWorse  Polarity = iota // cost, spend, anomaly count
	HigherIsBetter                 // savings, coverage, utilization, margin
	Neutral                        // cluster count, account count, inventory
)

// Tone returns the CSS class for a (direction, polarity) pair.
// Returns "bad" (coral), "good" (aqua), or "" for neutral and zero direction.
//
// Switching on Polarity first prevents coral from meaning "went up" rather
// than "worse" (R-4.5). Neutral returns "" for every direction — plain ink,
// no tone colour at all.
func Tone(direction int, p Polarity) string {
	switch p {
	case HigherIsWorse:
		switch {
		case direction > 0:
			return "bad"
		case direction < 0:
			return "good"
		}
	case HigherIsBetter:
		switch {
		case direction > 0:
			return "good"
		case direction < 0:
			return "bad"
		}
	case Neutral:
		// Neutral metrics render in plain ink with no tone colour at all,
		// so a reader seeing no colour correctly concludes no judgement is
		// offered (R-4.2a).
	}
	return ""
}
