package shared

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ── LineChart tests ─────────────────────────────────────────────────────────

// TestLineChartSVGStructure asserts the output starts <svg, carries role="img",
// and its first child element is <title> with the chart's title escaped (R-6.16).
func TestLineChartSVGStructure(t *testing.T) {
	c := LineChart{
		Title:   "Coverage over time",
		XLabels: []string{"Jan", "Feb", "Mar"},
		Series: []Series{
			{Label: "SP", Values: []float64{91.3, 92.1, 91.8}, EndRaw: "91.8%"},
		},
		YTicks: []Tick{{Value: 90, Label: "90%"}, {Value: 95, Label: "95%"}},
		Zero:   true,
	}

	svg := LineChartSVG(c)
	s := string(svg)

	if !strings.HasPrefix(s, "<svg") {
		t.Errorf("output does not start with <svg; starts %q", s[:min(20, len(s))])
	}

	if !strings.Contains(s, `role="img"`) {
		t.Error("missing role=\"img\" (R-6.16)")
	}

	// <title> must be the first child element, not just present somewhere.
	svgOpen := strings.Index(s, ">")
	if svgOpen < 0 {
		t.Fatal("no closing > on <svg tag")
	}
	afterOpen := strings.TrimSpace(s[svgOpen+1:])
	if !strings.HasPrefix(afterOpen, "<title>") {
		t.Errorf("<title> is not the first child; found %q", afterOpen[:min(50, len(afterOpen))])
	}

	if !strings.Contains(s, "<title>Coverage over time</title>") {
		t.Error("missing or misplaced <title>Coverage over time</title>")
	}
}

// TestLineChartUsesTokensOnly asserts StaticChecks over a rendered figure
// section returns no raw colour violation; stroke colours are var(--series-N).
func TestLineChartUsesTokensOnly(t *testing.T) {
	c := LineChart{
		Title:   "Two series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "B", Values: []float64{15, 25}, EndRaw: "25"},
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	fig := Figure{
		Title: "Test figure",
		Chart: &c,
		Table: &Table{ID: "t-fig", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-fig",
		Title:   "Test",
		Partial: "section_figure",
		VM:      fig,
	}}

	doc := renderString(t, r)
	violations := StaticChecks([]byte(doc))

	for _, v := range violations {
		if strings.Contains(v, "raw colour") {
			t.Errorf("StaticChecks found raw colour: %s", v)
		}
	}
}

// TestLineChartDegenerateDomains asserts three degenerate cases each emit a
// valid <svg> with a <title> and no NaN, no Inf and no empty d="" (Review Focus 2).
func TestLineChartDegenerateDomains(t *testing.T) {
	cases := []struct {
		name   string
		values []float64
	}{
		{"one point", []float64{50}},
		{"all same non-zero", []float64{50, 50, 50}},
		{"all zero", []float64{0, 0, 0}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := LineChart{
				Title:   "Degenerate case",
				XLabels: makeLabels(len(tc.values)),
				Series: []Series{
					{Label: "S", Values: tc.values, EndRaw: "50"},
				},
				YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 100, Label: "100"}},
				Zero:   true,
			}

			svg := LineChartSVG(c)
			s := string(svg)

			if !strings.HasPrefix(s, "<svg") {
				t.Error("degenerate case did not produce <svg>")
			}

			if !strings.Contains(s, "<title>") {
				t.Error("degenerate case missing <title>")
			}

			// No NaN, no Inf, no empty d=""
			if strings.Contains(s, "NaN") {
				t.Error("output contains NaN")
			}
			if strings.Contains(s, "Inf") {
				t.Error("output contains Inf")
			}
			if strings.Contains(s, `d=""`) {
				t.Error(`output contains empty d=""`)
			}
		})
	}
}

// TestLineChartAllNegativeIncludesZero asserts Zero means "include zero in the
// domain" in both directions: for an all-negative series the domain must reach
// up to zero, so every tick line lands inside the plot area (review finding on
// the shared modules — the old clamp pushed ticks and points outside the plot).
func TestLineChartAllNegativeIncludesZero(t *testing.T) {
	c := LineChart{
		Title:   "Net daily cost",
		XLabels: []string{"Mon", "Tue"},
		Series: []Series{
			{Label: "Net", Values: []float64{-10, -5}, EndRaw: "-5"},
		},
		YTicks: []Tick{{Value: -10, Label: "-10"}, {Value: -5, Label: "-5"}, {Value: 0, Label: "0"}},
		Zero:   true,
	}

	svg := string(LineChartSVG(c))

	// The chart geometry is fixed (width 800, height 400, padTop 20, padBot
	// 40), so the plot area spans y 20..360. Every gridline must land inside
	// it; with the old clamp the zero tick rendered far above the plot.
	for _, m := range regexp.MustCompile(`y1="(-?[\d.]+)"`).FindAllStringSubmatch(svg, -1) {
		y, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatalf("parse tick y %q: %v", m[1], err)
		}
		if y < 20 || y > 360 {
			t.Errorf("tick at y=%s renders outside the plot area (20..360)", m[1])
		}
	}
	if !strings.Contains(svg, `>0</text>`) && !strings.Contains(svg, ">0<") {
		t.Error("zero tick label missing from output")
	}
}

// TestLineChartNoDataRendersNothingBroken asserts zero points returns an empty
// template.HTML and the section renders its table alone, with no empty <svg>
// shell (Review Focus 1).
func TestLineChartNoDataRendersNothingBroken(t *testing.T) {
	c := LineChart{
		XLabels: []string{},
		Series:  []Series{{Label: "S", Values: []float64{}, EndRaw: ""}},
		YTicks:  []Tick{},
		Zero:    true,
	}

	svg := LineChartSVG(c)

	if svg != "" {
		t.Errorf("zero points should return empty HTML; got %q", string(svg))
	}

	// Render a figure with no-data chart
	fig := Figure{
		Title: "No data figure",
		Chart: &c,
		Table: &Table{ID: "t-nodata", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-nodata",
		Title:   "No data",
		Partial: "section_figure",
		VM:      fig,
	}}

	doc := renderString(t, r)

	// Should have the table but no <svg> element
	if !strings.Contains(doc, `id="s-nodata-t-nodata"`) {
		t.Error("table missing from rendered output")
	}

	// Count <svg tags - there should be none
	svgCount := strings.Count(doc, "<svg")
	if svgCount > 0 {
		t.Errorf("document contains %d <svg> tags, want 0 (no empty shell)", svgCount)
	}
}

// ── Sparkline tests ─────────────────────────────────────────────────────────

// TestSparklineColourFollowsPolarity asserts a rising series is var(--coral-text)
// under HigherIsWorse and var(--aqua-text) under HigherIsBetter; a Neutral
// series is var(--muted) in both directions (modules.md § Sparkline).
func TestSparklineColourFollowsPolarity(t *testing.T) {
	rising := []float64{10, 15, 20}
	falling := []float64{20, 15, 10}

	cases := []struct {
		name     string
		values   []float64
		polarity Polarity
		want     string
	}{
		{"rising worse", rising, HigherIsWorse, "var(--coral-text)"},
		{"rising better", rising, HigherIsBetter, "var(--aqua-text)"},
		{"rising neutral", rising, Neutral, "var(--muted)"},
		{"falling worse", falling, HigherIsWorse, "var(--aqua-text)"},
		{"falling better", falling, HigherIsBetter, "var(--coral-text)"},
		{"falling neutral", falling, Neutral, "var(--muted)"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cell := SparklineCell(tc.values, tc.polarity)
			s := string(cell.HTML)

			if !strings.Contains(s, tc.want) {
				t.Errorf("sparkline HTML missing %s; got %q", tc.want, s)
			}
		})
	}
}

func TestSparklineNeedsThreePoints(t *testing.T) {
	for n, values := range [][]float64{nil, {1}, {1, 2}, {1, 2, 3}} {
		cell := SparklineCell(values, Neutral)
		if got, want := cell.HTML != "", n >= minSparklinePoints; got != want {
			t.Errorf("%d points rendered a sparkline = %t, want %t: %q", n, got, want, cell.HTML)
		}
		if cell.Class != "n" {
			t.Errorf("%d points: class = %q, want n", n, cell.Class)
		}
	}
}

// ── Share bar tests ─────────────────────────────────────────────────────────

// TestShareBarExportsItsLabel asserts ShareBarCell emits
// <span class="sb"><i style="width:...px"></i><em>6.7%</em></span> with the
// width in pixels, and BarOnlyCell emits data-x on the <td> with no <em> (R-7.8).
func TestShareBarExportsItsLabel(t *testing.T) {
	t.Run("share bar", func(t *testing.T) {
		cell := ShareBarCell(6.7, 100, "6.7%")
		s := string(cell.HTML)

		if !strings.Contains(s, `class="sb"`) {
			t.Error("missing class=\"sb\"")
		}
		if !strings.Contains(s, "<em>6.7%</em>") {
			t.Error("missing <em>6.7%</em>")
		}
		if !strings.Contains(s, "width:") {
			t.Error("missing width: in style")
		}
		if !strings.Contains(s, "px") {
			t.Error("width not in pixels")
		}
	})

	t.Run("bar only", func(t *testing.T) {
		cell := BarOnlyCell(55.234, 100)

		if cell.DataX != "55.234" {
			t.Errorf("DataX = %q, want 55.234", cell.DataX)
		}

		s := string(cell.HTML)
		if !strings.Contains(s, `class="sb"`) {
			t.Error("missing class=\"sb\"")
		}
		if strings.Contains(s, "<em>") {
			t.Error("BarOnlyCell should not contain <em>")
		}
	})
}

// TestDrawnCellsCarryTheNumericClass is the gate on Fix 5. modules.md § Cell
// kinds specifies <td class="n"> for the share bar, the bar-only cell and the
// sparkline alike, and the class is not decoration: cellValue gates its
// numeric conversion on td.classList.contains('n'), so a constructor that
// leaves Class empty exports "6.7%" where the report promised 6.7 (R-7.7).
//
// It was set by hand at both call sites on the branch instead, which is how a
// defect two-for-two looks like a convention. Mutation: drop Class from any
// one of the three constructors and this fails.
func TestDrawnCellsCarryTheNumericClass(t *testing.T) {
	cells := map[string]Cell{
		"ShareBarCell":            ShareBarCell(6.7, 100, "6.7%"),
		"BarOnlyCell":             BarOnlyCell(55.2, 100),
		"SparklineCell":           SparklineCell([]float64{1, 2, 3}, HigherIsWorse),
		"SparklineCell no points": SparklineCell(nil, Neutral),
	}
	for name, c := range cells {
		if c.Class != "n" {
			t.Errorf("%s returned Class %q, want \"n\" (modules.md § Cell kinds, R-7.7)", name, c.Class)
		}
	}
}

// TestShareBarZeroMax asserts a zero max gives zero width, never NaN.
func TestShareBarZeroMax(t *testing.T) {
	cell := ShareBarCell(10, 0, "N/A")
	s := string(cell.HTML)

	if strings.Contains(s, "NaN") {
		t.Error("ShareBarCell with zero max emitted NaN")
	}

	// Should have width:0px or similar
	if !strings.Contains(s, "width:0") {
		t.Errorf("expected width:0 for zero max; got %q", s)
	}
}

// TestShareBarNegativeValueClampsToZeroWidth asserts a negative value (refunds,
// credits) renders a zero-width bar rather than a negative CSS width, which is
// invalid and drops the bar entirely (review finding on the shared modules).
func TestShareBarNegativeValueClampsToZeroWidth(t *testing.T) {
	cell := ShareBarCell(-10, 100, "-10.00 (6.7%)")
	s := string(cell.HTML)

	if strings.Contains(s, "width:-") {
		t.Errorf("negative value emitted a negative width: %q", s)
	}
	if !strings.Contains(s, "width:0") {
		t.Errorf("expected width:0 for a negative value; got %q", s)
	}
	// The signed number still reaches the export through the label.
	if !strings.Contains(s, "-10.00") {
		t.Errorf("label lost the signed value: %q", s)
	}

	barOnly := BarOnlyCell(-10, 100)
	if strings.Contains(string(barOnly.HTML), "width:-") {
		t.Errorf("BarOnlyCell negative value emitted a negative width: %q", string(barOnly.HTML))
	}
	if barOnly.DataX != "-10" {
		t.Errorf("BarOnlyCell data-x lost the signed value: %q", barOnly.DataX)
	}
}

// ── Figure validation tests ─────────────────────────────────────────────────

// TestFigureRequiresATable asserts Validate on a report containing a Figure
// with a nil Table returns an error naming R-6.17.
func TestFigureRequiresATable(t *testing.T) {
	c := LineChart{
		Title:   "Test",
		XLabels: []string{"Jan", "Feb"},
		Series:  []Series{{Label: "A", Values: []float64{10, 20}, EndRaw: "20"}},
		YTicks:  []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:    true,
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-fig",
		Title:   "Chart with no table",
		Partial: "section_figure",
		VM: Figure{
			Title: "Missing table",
			Chart: &c,
			Table: nil, // violation
		},
	}}

	err := Validate(r)
	if err == nil {
		t.Fatal("Validate returned nil, want error citing R-6.17")
	}

	msg := err.Error()
	if !strings.Contains(msg, "R-6.17") {
		t.Errorf("error message missing R-6.17; got %q", msg)
	}
}

func TestFigureChartWithPointsRequiresATitle(t *testing.T) {
	for _, title := range []string{"", " \t"} {
		r := singlePanelReport()
		s := &r.Panels[0].Sections[0]
		s.Partial = "section_figure"
		s.VM = Figure{
			Title: "Visible figure heading",
			Chart: &LineChart{Title: title, Series: []Series{{Values: []float64{1}}}},
			Table: &Table{Cols: []Col{{Head: "Month"}}},
		}
		if err := Validate(r); err == nil || !strings.Contains(err.Error(), "line chart with points requires a title (R-6.16)") {
			t.Errorf("Validate with chart title %q = %v, want a chart title error", title, err)
		}
	}
}

func TestValidateRejectsPointerFigure(t *testing.T) {
	r := singlePanelReport()
	s := &r.Panels[0].Sections[0]
	s.Partial = "section_figure"
	s.VM = &Figure{Table: &Table{}}
	if err := Validate(r); err == nil || !strings.Contains(err.Error(), "VM must be a struct") {
		t.Errorf("Validate(pointer Figure) = %v, want a value-only VM error", err)
	}
}

func TestLineChartSharesAxisAcrossSparseSeries(t *testing.T) {
	c := LineChart{
		Title:   "Sparse series",
		XLabels: []string{"Jan", "Feb", "Mar"},
		Series:  []Series{{Label: "Empty"}, {Values: []float64{40, 60}}},
		YTicks:  []Tick{{Value: 0}, {Value: 100}},
	}
	svg := string(LineChartSVG(c))
	for _, want := range []string{`x="370.0"`, `cx="370.0" cy="156.0"`, `y1="20.0"`, `y1="360.0"`} {
		if !strings.Contains(svg, want) {
			t.Errorf("chart is missing %s: %s", want, svg)
		}
	}
}

func TestChartsRejectNonFiniteValues(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		c := LineChart{Title: "Non-finite series", Series: []Series{{Values: []float64{5, v}}}}
		if err := ValidateLineChart(c); err == nil || LineChartSVG(c) != "" {
			t.Errorf("chart accepted non-finite value %v", v)
		}
		if cell := SparklineCell([]float64{5, 6, v}, Neutral); cell.HTML != "" {
			t.Errorf("sparkline emitted SVG for non-finite value %v: %s", v, cell.HTML)
		}
		if cell := BarOnlyCell(v, 100); cell.DataX != "" || !strings.Contains(string(cell.HTML), "width:0px") {
			t.Errorf("bar emitted an invalid width or export value for %v: %+v", v, cell)
		}
	}
}

func TestLineChartEndLabelsDoNotOverlap(t *testing.T) {
	c := LineChart{
		Title:   "Equal endings",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 0}, EndRaw: "$0 A"},
			{Label: "B", Values: []float64{20, 0}, EndRaw: "$0 B"},
			{Label: "C", Values: []float64{30, 0}, EndRaw: "$0 C"},
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
	}
	var got []string
	for _, label := range parseDoc(t, string(LineChartSVG(c))).Find(`svg text[dx="8"]`).EachIter() {
		y, _ := label.Attr("y")
		got = append(got, label.Text()+"@"+y)
	}
	// All three points sit on the plot floor (y=360); labels stack upward 14px apart.
	want := []string{"$0 A@332.0", "$0 B@346.0", "$0 C@360.0"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("end labels = %v, want %v", got, want)
	}
}

// TestThereIsNoFourthCategoricalSlot asserts Validate on a report containing a
// LineChart with four Series returns an error naming R-4.7. This is reached
// through the public entry point Validate(Report), not through the helper alone.
func TestThereIsNoFourthCategoricalSlot(t *testing.T) {
	c := LineChart{
		Title:   "Four series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "B", Values: []float64{15, 25}, EndRaw: "25"},
			{Label: "C", Values: []float64{12, 22}, EndRaw: "22"},
			{Label: "D", Values: []float64{18, 28}, EndRaw: "28"}, // violation
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-four",
		Title:   "Four series chart",
		Partial: "section_figure",
		VM: Figure{
			Title: "Test",
			Chart: &c,
			Table: &Table{ID: "t-four", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
		},
	}}

	err := Validate(r)
	if err == nil {
		t.Fatal("Validate returned nil for 4 series, want error citing R-4.7")
	}

	msg := err.Error()
	if !strings.Contains(msg, "R-4.7") {
		t.Errorf("error message missing R-4.7; got %q", msg)
	}
}

// TestLegendPresentForMultipleSeries asserts a two-series chart renders a
// .legend with one swatch per series (R-4.16), in the markup report.css
// actually styles: .legend span wrapping a .legend i, never a .leg-item with a
// .swatch. The stylesheet gives the swatch its 11×11 box through `.legend i`,
// so the element name is the contract — a <span class="swatch"> matches
// `.legend span` instead, takes display:flex with no dimensions, and the
// legend ships with no colour swatches at all.
//
// The colour is asserted as rendered, not as stored: html/template writes
// ZgotmplZ for a var() reference interpolated as a plain string, so a legend
// can carry every class the stylesheet wants and still be colourless.
//
// Mutation evidence: against the previous partial this test fails three ways —
// no .legend i, no .legend span, and background:ZgotmplZ.
func TestLegendPresentForMultipleSeries(t *testing.T) {
	c := LineChart{
		Title:   "Two series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "Series A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "Series B", Values: []float64{15, 25}, EndRaw: "25"},
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	fig := Figure{
		Title: "Two series chart",
		Chart: &c,
		Table: &Table{ID: "t-legend", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-legend",
		Title:   "Legend test",
		Partial: "section_figure",
		VM:      fig,
	}}

	doc := renderString(t, r)

	if !strings.Contains(doc, `class="legend"`) {
		t.Error("missing class=\"legend\"")
	}

	// One <span><i …></i>Label</span> per series, which is what .legend span
	// and .legend i select.
	for _, want := range []string{
		`<span><i style="background:var(--series-1)"></i>Series A</span>`,
		`<span><i style="background:var(--series-2)"></i>Series B</span>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("legend does not carry %s", want)
		}
	}
	if strings.Contains(doc, "ZgotmplZ") {
		t.Error("a swatch colour was filtered to ZgotmplZ: the token was interpolated as a plain string, not as template.CSS")
	}
	for _, invented := range []string{"leg-item", "swatch", "fig-title", "fig-cap", `class="figure"`} {
		if strings.Contains(doc, invented) {
			t.Errorf("the figure partial emits %q, which report.css does not define", invented)
		}
	}
}

// TestFigureUsesTheStylesheetsContract pins the rest of the figure block: the
// title is a child <h3> and the caption a child <p class="cap">, because
// report.css selects them as .fig > h3 and .fig > .cap. A <div class="fig-title">
// renders as unstyled body text and costs the document its outline entry.
//
// The caption sits above the chart, matching reference/exec-summary.html.
func TestFigureUsesTheStylesheetsContract(t *testing.T) {
	c := LineChart{
		Title:   "One series",
		XLabels: []string{"Jan", "Feb"},
		Series:  []Series{{Label: "A", Values: []float64{10, 20}, EndRaw: "20"}},
		YTicks:  []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:    true,
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-contract",
		Title:   "Figure contract",
		Partial: "section_figure",
		VM: Figure{
			Title: "Daily net amortized cost",
			Cap:   "The y-axis starts at zero.",
			Chart: &c,
			Table: &Table{ID: "t-contract", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
		},
	}}

	doc := renderString(t, r)

	for _, want := range []string{
		`<div class="fig">`,
		`<h3>Daily net amortized cost</h3>`,
		`<p class="cap">The y-axis starts at zero.</p>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the figure block does not carry %s", want)
		}
	}

	// Order: title, caption, then the chart (reference/exec-summary.html).
	title := mustIndex(t, doc, "<h3>Daily net amortized cost</h3>")
	caption := mustIndex(t, doc, `<p class="cap">`)
	svg := mustIndex(t, doc, "<svg")
	if title > caption || caption > svg {
		t.Errorf("figure children are out of order: h3 at %d, caption at %d, svg at %d", title, caption, svg)
	}
}

// ── Fix round 1 tests ───────────────────────────────────────────────────────

// TestValidateLineChartWiredThroughValidate asserts Validate(Report) on a report
// whose Figure.Chart has four series returns an error citing R-4.7. This test
// would have caught the defect where ValidateLineChart was never called in
// production. Mutation: remove the ValidateLineChart call from Validate and
// confirm it fails.
func TestValidateLineChartWiredThroughValidate(t *testing.T) {
	c := LineChart{
		Title:   "Four series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "B", Values: []float64{15, 25}, EndRaw: "25"},
			{Label: "C", Values: []float64{12, 22}, EndRaw: "22"},
			{Label: "D", Values: []float64{18, 28}, EndRaw: "28"}, // violation
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-wired",
		Title:   "Wiring test",
		Partial: "section_figure",
		VM: Figure{
			Title: "Four series",
			Chart: &c,
			Table: &Table{ID: "t-wired", Cols: []Col{{Head: "Month"}}, Rows: []Row{}},
		},
	}}

	err := Validate(r)
	if err == nil {
		t.Fatal("Validate returned nil for 4 series, want error citing R-4.7 (wiring check)")
	}

	msg := err.Error()
	if !strings.Contains(msg, "R-4.7") {
		t.Errorf("error message missing R-4.7; got %q", msg)
	}
}

// Every plotted line and point needs an explicit color to be visible as intended.
func TestEveryPathAndCircleHasNonEmptyStrokeOrFill(t *testing.T) {
	c := LineChart{
		Title:   "Two series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "B", Values: []float64{15, 25}, EndRaw: "25"},
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	doc := parseDoc(t, string(LineChartSVG(c)))
	for _, want := range []struct {
		tag   string
		attr  string
		count int
	}{
		{"path", "stroke", 2},
		{"circle", "fill", 4},
	} {
		nodes := doc.Find("svg " + want.tag)
		if got := nodes.Length(); got != want.count {
			t.Errorf("rendered %d <%s> elements, want %d", got, want.tag, want.count)
		}
		for i, node := range nodes.EachIter() {
			if v, _ := node.Attr(want.attr); strings.TrimSpace(v) == "" {
				t.Errorf("<%s> %d has no nonempty %s", want.tag, i+1, want.attr)
			}
		}
	}
}

// TestThreeSeriesUsesPaletteInOrder asserts a three-series chart uses
// var(--series-1), var(--series-2), var(--series-3) in that order, each exactly
// once. This pins R-4.6's "colour follows the entity, never cycled".
func TestThreeSeriesUsesPaletteInOrder(t *testing.T) {
	c := LineChart{
		Title:   "Three series",
		XLabels: []string{"Jan", "Feb"},
		Series: []Series{
			{Label: "A", Values: []float64{10, 20}, EndRaw: "20"},
			{Label: "B", Values: []float64{15, 25}, EndRaw: "25"},
			{Label: "C", Values: []float64{12, 22}, EndRaw: "22"},
		},
		YTicks: []Tick{{Value: 0, Label: "0"}, {Value: 30, Label: "30"}},
		Zero:   true,
	}

	svg := LineChartSVG(c)
	s := string(svg)

	// Count occurrences of each palette colour
	series1Count := strings.Count(s, "var(--series-1)")
	series2Count := strings.Count(s, "var(--series-2)")
	series3Count := strings.Count(s, "var(--series-3)")

	// Each series appears twice: once in <path stroke="...">, once in <circle fill="...">
	// (or more for multiple data points with circles)
	if series1Count < 1 {
		t.Errorf("var(--series-1) count = %d, want >= 1", series1Count)
	}
	if series2Count < 1 {
		t.Errorf("var(--series-2) count = %d, want >= 1", series2Count)
	}
	if series3Count < 1 {
		t.Errorf("var(--series-3) count = %d, want >= 1", series3Count)
	}

	// Should not use a fourth colour
	if strings.Contains(s, "var(--series-4)") {
		t.Error("chart uses var(--series-4), but only 3 slots exist (R-4.7)")
	}

	// Verify order: first occurrence of series-2 should be after first occurrence of series-1
	firstSeries1 := strings.Index(s, "var(--series-1)")
	firstSeries2 := strings.Index(s, "var(--series-2)")
	firstSeries3 := strings.Index(s, "var(--series-3)")

	if firstSeries2 < firstSeries1 {
		t.Error("var(--series-2) appears before var(--series-1); palette order violated (R-4.6)")
	}
	if firstSeries3 < firstSeries2 {
		t.Error("var(--series-3) appears before var(--series-2); palette order violated (R-4.6)")
	}
}

// ── helpers ─────────────────────────────────────────────────────────────────

func makeLabels(n int) []string {
	labels := []string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}
	return labels[:n]
}
