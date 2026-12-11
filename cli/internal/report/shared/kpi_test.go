package shared

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
)

// TestKPIToneFollowsPolarity verifies that the tone class follows the
// (direction, polarity) table: a HigherIsWorse metric with a positive delta
// renders as "bad", HigherIsBetter with the same delta renders as "good", and
// Neutral renders with neither class (R-4.2a, R-4.5).
func TestKPIToneFollowsPolarity(t *testing.T) {
	report := singlePanelReport()
	report.Panels[0].Sections[0].Partial = "section_kpis"

	tests := []struct {
		name     string
		polarity Polarity
		delta    float64
		wantTone string // "bad", "good", or "" for none
	}{
		{"HigherIsWorse +1", HigherIsWorse, 1000.0, "bad"},
		{"HigherIsWorse -1", HigherIsWorse, -1000.0, "good"},
		{"HigherIsWorse 0", HigherIsWorse, 0.0, ""},
		{"HigherIsBetter +1", HigherIsBetter, 1000.0, "good"},
		{"HigherIsBetter -1", HigherIsBetter, -1000.0, "bad"},
		{"HigherIsBetter 0", HigherIsBetter, 0.0, ""},
		{"Neutral +1", Neutral, 5.0, ""},
		{"Neutral -1", Neutral, -5.0, ""},
		{"Neutral 0", Neutral, 0.0, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var comp *Comparison
			if tt.delta != 0 {
				c := NewComparison(tt.delta, sfmt.SMoney)
				comp = &c
			}

			report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
				Label:      "Test KPI",
				Value:      "$100K",
				Comparison: comp,
				Polarity:   tt.polarity,
			}}}

			doc := renderString(t, report)
			// Search the full document, not a region, since .kpiband contains nested divs
			kpiRegion := doc

			if tt.wantTone == "" {
				// Neutral or zero: should have neither bad nor good
				if strings.Contains(kpiRegion, `class="bad"`) {
					t.Errorf("neutral/zero KPI rendered with class=\"bad\":\n%s", kpiRegion)
				}
				if strings.Contains(kpiRegion, `class="good"`) {
					t.Errorf("neutral/zero KPI rendered with class=\"good\":\n%s", kpiRegion)
				}
				// The comparison value should still be present if delta != 0
				if tt.delta != 0 && !strings.Contains(kpiRegion, tt.wantTone) {
					// Actually for neutral we just want to see the sign
					if tt.delta > 0 && !strings.Contains(kpiRegion, "+") {
						t.Errorf("neutral positive delta missing + sign")
					}
					if tt.delta < 0 && !strings.Contains(kpiRegion, sfmt.Minus) {
						t.Errorf("neutral negative delta missing minus sign")
					}
				}
			} else {
				// Should have exactly the expected tone class
				want := `class="` + tt.wantTone + `"`
				if !strings.Contains(kpiRegion, want) {
					t.Errorf("missing %s in KPI:\n%s", want, kpiRegion)
				}
			}
		})
	}
}

// TestKPIWithNoValue verifies that a KPI with an empty Value renders the
// absent-value character (—) in the .k-value element, adds "na" to the KPI's
// class list, and carries NO tone class (modules.md § KPI row; Review Focus 1).
func TestKPIWithNoValue(t *testing.T) {
	report := singlePanelReport()
	report.Panels[0].Sections[0].Partial = "section_kpis"
	report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
		Label:    "Missing Value",
		Value:    "",
		Polarity: HigherIsWorse,
		// Comparison is nil
	}}}

	doc := renderString(t, report)
	// Search the full document, not a region, since .kpiband contains nested divs
	kpiRegion := doc

	// Should render the absent value character
	if !strings.Contains(kpiRegion, sfmt.Absent) {
		t.Errorf("KPI with no value did not render %q (Absent):\n%s", sfmt.Absent, kpiRegion)
	}

	// Should have the .na class
	if !regexp.MustCompile(`class="kpi[^"]*\bna\b`).MatchString(kpiRegion) {
		t.Errorf("KPI with no value did not get .na class:\n%s", kpiRegion)
	}

	// Should have NO tone class
	if strings.Contains(kpiRegion, `class="bad"`) {
		t.Errorf("absent-value KPI rendered with class=\"bad\":\n%s", kpiRegion)
	}
	if strings.Contains(kpiRegion, `class="good"`) {
		t.Errorf("absent-value KPI rendered with class=\"good\":\n%s", kpiRegion)
	}
}

// The explanation is normal report text, readable without scripts or controls.
func TestKPIProvenanceIsInline(t *testing.T) {
	r := singlePanelReport()
	r.Panels[0].Sections[0].Partial = "section_kpis"
	r.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{
		{Label: "Coverage", Value: "91.3%", Why: "Covered spend divided by eligible spend."},
		{Label: "Cost", Value: "$412"},
	}}
	d := parseDoc(t, renderString(t, r))
	cards := d.Find(".kpiband .kpi")
	if got := cards.First().Find(".k-sub"); got.Length() != 1 || got.Text() != "Covered spend divided by eligible spend." || got.Is("[hidden]") {
		t.Errorf("coverage explanation is not visible inline: %q", got.Text())
	}
	if cards.Last().Find(".k-sub").Length() != 0 || cards.Find("button").Length() != 0 {
		t.Error("KPI row emitted an empty explanation or a popup control")
	}
}

// TestKPIComparisonInSubLine verifies that the comparison (delta) renders in
// the sub-line at 12.5px, not in .k-value at 34px (R-5.3). The delta goes
// first, tone-wrapped, then ` · `, then Unit/Sub.
func TestKPIComparisonInSubLine(t *testing.T) {
	report := singlePanelReport()
	report.Panels[0].Sections[0].Partial = "section_kpis"

	t.Run("k-value contains only the value", func(t *testing.T) {
		// Critical 1: k-value must not contain the delta. This is the regression
		// guard that matters most — without it the delta drifts back into the
		// value the next time someone edits the template.
		c := NewComparison(150000, sfmt.SMoney)
		report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
			Label:      "Cost",
			Value:      "$2.65M",
			Sub:        "net amortized",
			Comparison: &c,
			Polarity:   HigherIsWorse,
		}}}

		doc := renderString(t, report)

		// Extract just the k-value div
		kValueRE := regexp.MustCompile(`<div class="k-value">([^<]*)</div>`)
		matches := kValueRE.FindStringSubmatch(doc)
		if len(matches) < 2 {
			t.Fatalf("k-value div not found in document")
		}
		kValueContent := matches[1]

		// k-value should contain ONLY the value, nothing else
		if kValueContent != "$2.65M" {
			t.Errorf("k-value contains %q, want exactly \"$2.65M\"", kValueContent)
		}

		// No tone spans should appear in k-value
		kValueFull := matches[0]
		if strings.Contains(kValueFull, `<span class="bad">`) {
			t.Errorf("k-value contains tone span (bad): %s", kValueFull)
		}
		if strings.Contains(kValueFull, `<span class="good">`) {
			t.Errorf("k-value contains tone span (good): %s", kValueFull)
		}
	})

	t.Run("comparison with empty Unit and Sub renders k-sub", func(t *testing.T) {
		// Critical 2: a KPI with a comparison but no Unit and no Sub must still
		// render .k-sub containing the delta. This was a silent data loss.
		c := NewComparison(5.0, sfmt.SCount)
		report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
			Label:      "Clusters",
			Value:      "142",
			Comparison: &c,
			Polarity:   Neutral,
			// Unit and Sub are both empty
		}}}

		doc := renderString(t, report)

		// k-sub must be present
		if !strings.Contains(doc, `<div class="k-sub">`) {
			t.Error("k-sub div missing for KPI with comparison but no Unit/Sub")
		}

		// k-sub must contain the delta (may be HTML-encoded as &#43; for +)
		if !strings.Contains(doc, "+5") && !strings.Contains(doc, "&#43;5") {
			t.Errorf("k-sub does not contain the delta +5")
		}
	})

	t.Run("comparison plus Sub renders delta first", func(t *testing.T) {
		// Delta comes first, tone-wrapped, then ` · `, then the sub text.
		c := NewComparison(2.5, func(v float64) string { return sfmt.SPct(v, 1) })
		report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
			Label:      "Coverage",
			Value:      "91.3%",
			Sub:        "of $2.59M on-demand eligible",
			Comparison: &c,
			Polarity:   HigherIsBetter,
		}}}

		doc := renderString(t, report)

		// k-sub must be present
		if !strings.Contains(doc, `<div class="k-sub">`) {
			t.Error("k-sub div missing")
		}

		// Extract the region around k-sub for order checking
		kSubIdx := strings.Index(doc, `<div class="k-sub">`)
		if kSubIdx < 0 {
			t.Fatal("k-sub not found")
		}
		// Get a reasonable substring that includes k-sub and its content
		kSubRegion := doc[kSubIdx:min(kSubIdx+300, len(doc))]

		// Should contain the delta value (might be +2.5% or &#43;2.5%)
		if !strings.Contains(kSubRegion, "2.5%") {
			t.Errorf("k-sub does not contain delta percentage: %s", kSubRegion)
		}

		// Should contain the sub text
		if !strings.Contains(kSubRegion, "of $2.59M") {
			t.Errorf("k-sub does not contain sub text: %s", kSubRegion)
		}

		// Order check: delta (2.5%) comes before "of $2.59M"
		deltaIdx := strings.Index(kSubRegion, "2.5%")
		subIdx := strings.Index(kSubRegion, "of $2.59M")
		if deltaIdx < 0 || subIdx < 0 {
			t.Fatalf("k-sub missing delta or sub text in region")
		}
		if deltaIdx > subIdx {
			t.Errorf("delta appears after sub text in k-sub: %s", kSubRegion)
		}

		// Should have the separator
		if !strings.Contains(kSubRegion, " · ") {
			t.Errorf("k-sub missing separator between delta and sub: %s", kSubRegion)
		}
	})

	t.Run("no comparison renders sub-line unchanged", func(t *testing.T) {
		// A KPI with no comparison should render Unit and Sub as before.
		report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{{
			Label:    "Coverage",
			Value:    "91.3%",
			Unit:     "monthly",
			Sub:      "of eligible spend",
			Polarity: HigherIsBetter,
			// Comparison is nil
		}}}

		doc := renderString(t, report)

		kSubRE := regexp.MustCompile(`<div class="k-sub">([^<]*(?:<[^>]+>[^<]*)*)</div>`)
		matches := kSubRE.FindStringSubmatch(doc)
		if len(matches) < 2 {
			t.Fatalf("k-sub div not found")
		}
		kSubContent := matches[1]

		// Should contain: Unit · Sub, no delta
		if !strings.Contains(kSubContent, "monthly") {
			t.Errorf("k-sub missing Unit: %q", kSubContent)
		}
		if !strings.Contains(kSubContent, "of eligible spend") {
			t.Errorf("k-sub missing Sub: %q", kSubContent)
		}
		if strings.Contains(kSubContent, "+") || strings.Contains(kSubContent, sfmt.Minus) {
			t.Errorf("k-sub contains a sign (unexpected delta): %q", kSubContent)
		}
	})
}

// TestKPIRowPassesStaticChecks verifies that a report whose only section is a
// KPIRow produces no StaticChecks violations.
func TestKPIRowPassesStaticChecks(t *testing.T) {
	report := singlePanelReport()
	report.Panels[0].Sections[0].Partial = "section_kpis"
	report.Panels[0].Sections[0].VM = KPIRow{KPIs: []KPI{
		{
			Label:      "Cost",
			Value:      "$2.65M",
			Unit:       "monthly",
			Sub:        "net amortized",
			Comparison: &Comparison{Delta: 150000, Value: "+$150K"},
			Polarity:   HigherIsWorse,
			Why:        "Total net amortized cost across all accounts in scope.",
		},
		{
			Label:      "Coverage",
			Value:      "91.3%",
			Sub:        "of $2.59M on-demand eligible",
			Comparison: &Comparison{Delta: 0.025, Value: "+2.5%"},
			Polarity:   HigherIsBetter,
			Why:        "Covered spend divided by total eligible spend, weighted across payers.",
		},
		{
			Label:    "Clusters",
			Value:    "142",
			Polarity: Neutral,
		},
	}}

	var buf bytes.Buffer
	if err := Render(&buf, report); err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	violations := StaticChecks(buf.Bytes())
	if len(violations) > 0 {
		t.Errorf("KPIRow output has static check violations:\n%s", strings.Join(violations, "\n"))
	}
}
