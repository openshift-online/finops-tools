package report

import (
	"encoding/xml"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/openshift-online/finops-tools/core/cost"
)

func TestDailyChartSVG(t *testing.T) {
	svg := dailyChartSVG([]cost.DailyCostItem{
		{Date: "2026-05-22", Amount: 10},
		{Date: "2026-05-23", Amount: 30},
		{Date: "2026-05-24", Amount: 20},
	}, "USD")
	// The plot spans x=78..876 and y=20..248. On a 0..30 scale,
	// costs 10, 30, and 20 sit 152, 0, and 76 pixels below the top.
	markers := assertDailyChartGeometry(t, svg, []dailyChartTestMarker{
		{78, 172, "2026-05-22: USD 10.00"},
		{477, 20, "2026-05-23: USD 30.00"},
		{876, 96, "2026-05-24: USD 20.00"},
	}, []dailyChartTestLabel{
		{78, 276, "2026-05-22"},
		{477, 276, "2026-05-23"},
		{876, 276, "2026-05-24"},
	})
	// SVG y coordinates increase downward: the largest cost must be highest.
	if !(markers[1].Y < markers[2].Y && markers[2].Y < markers[0].Y) {
		t.Errorf("costs 30, 20, 10 should appear from highest to lowest, got %v", markers)
	}
}

func TestDailyChartSVGEqualAmountsAlign(t *testing.T) {
	svg := dailyChartSVG([]cost.DailyCostItem{
		{Date: "2026-05-22", Amount: 20},
		{Date: "2026-05-23", Amount: 40},
		{Date: "2026-05-24", Amount: 20},
	}, "USD")
	markers := assertDailyChartGeometry(t, svg, []dailyChartTestMarker{
		{78, 134, "2026-05-22: USD 20.00"},
		{477, 20, "2026-05-23: USD 40.00"},
		{876, 134, "2026-05-24: USD 20.00"},
	}, []dailyChartTestLabel{
		{78, 276, "2026-05-22"},
		{477, 276, "2026-05-23"},
		{876, 276, "2026-05-24"},
	})
	if markers[0].Y != markers[2].Y {
		t.Errorf("equal costs should have equal heights, got %v", markers)
	}
}

type dailyChartTestCoordinate struct {
	X, Y int
}

type dailyChartTestMarker struct {
	X     int    `xml:"cx,attr"`
	Y     int    `xml:"cy,attr"`
	Title string `xml:"title"`
}

type dailyChartTestLabel struct {
	X    int    `xml:"x,attr"`
	Y    int    `xml:"y,attr"`
	Text string `xml:",chardata"`
}

type dailyChartTestPath struct {
	Class  string `xml:"class,attr"`
	Points string `xml:"points,attr"`
}

func assertDailyChartGeometry(t *testing.T, svg string, wantMarkers []dailyChartTestMarker, wantDateLabels []dailyChartTestLabel) []dailyChartTestMarker {
	t.Helper()
	var chart struct {
		XMLName xml.Name               `xml:"svg"`
		Class   string                 `xml:"class,attr"`
		Lines   []dailyChartTestPath   `xml:"polyline"`
		Areas   []dailyChartTestPath   `xml:"polygon"`
		Markers []dailyChartTestMarker `xml:"circle"`
		Labels  []dailyChartTestLabel  `xml:"text"`
	}
	if err := xml.Unmarshal([]byte(svg), &chart); err != nil {
		t.Fatalf("invalid chart SVG: %v", err)
	}
	if chart.Class != "daily-chart" {
		t.Errorf("SVG class = %q, want daily-chart", chart.Class)
	}
	if len(chart.Lines) != 1 || len(chart.Areas) != 1 {
		t.Fatalf("got %d chart lines and %d areas, want one each", len(chart.Lines), len(chart.Areas))
	}
	if chart.Lines[0].Class != "chart-line" || chart.Areas[0].Class != "chart-area" {
		t.Errorf("unexpected line/area classes: %q / %q", chart.Lines[0].Class, chart.Areas[0].Class)
	}
	if len(chart.Markers) != len(wantMarkers) {
		t.Fatalf("got %d point markers, want %d", len(chart.Markers), len(wantMarkers))
	}
	if !slices.Equal(chart.Markers, wantMarkers) {
		t.Errorf("point markers = %v, want %v", chart.Markers, wantMarkers)
	}
	wantLine := make([]dailyChartTestCoordinate, len(wantMarkers))
	for i, marker := range wantMarkers {
		wantLine[i] = dailyChartTestCoordinate{marker.X, marker.Y}
		if i > 0 && chart.Markers[i].X <= chart.Markers[i-1].X {
			t.Errorf("point %d does not progress left to right: %v", i, chart.Markers)
		}
	}
	if got := parseDailyChartTestCoordinates(t, chart.Lines[0].Points); !slices.Equal(got, wantLine) {
		t.Errorf("line coordinates = %v, want %v", got, wantLine)
	}
	// The shaded area follows the same data points and closes at the baseline, y=248.
	wantArea := []dailyChartTestCoordinate{{wantMarkers[0].X, 248}}
	wantArea = append(wantArea, wantLine...)
	wantArea = append(wantArea, dailyChartTestCoordinate{wantMarkers[len(wantMarkers)-1].X, 248})
	if got := parseDailyChartTestCoordinates(t, chart.Areas[0].Points); !slices.Equal(got, wantArea) {
		t.Errorf("area coordinates = %v, want %v", got, wantArea)
	}
	var dateLabels []dailyChartTestLabel
	for _, label := range chart.Labels {
		if label.Y == 276 {
			dateLabels = append(dateLabels, label)
		}
	}
	if !slices.Equal(dateLabels, wantDateLabels) {
		t.Errorf("date labels = %v, want %v", dateLabels, wantDateLabels)
	}
	return chart.Markers
}

func parseDailyChartTestCoordinates(t *testing.T, points string) []dailyChartTestCoordinate {
	t.Helper()
	var coordinates []dailyChartTestCoordinate
	for _, pair := range strings.Fields(points) {
		parts := strings.Split(pair, ",")
		if len(parts) != 2 {
			t.Fatalf("invalid SVG coordinate pair %q", pair)
		}
		x, xErr := strconv.Atoi(parts[0])
		y, yErr := strconv.Atoi(parts[1])
		if xErr != nil || yErr != nil {
			t.Fatalf("non-integer SVG coordinate pair %q", pair)
		}
		coordinates = append(coordinates, dailyChartTestCoordinate{x, y})
	}
	return coordinates
}

func TestDailyChartSVGLargeYLabels(t *testing.T) {
	svg := dailyChartSVG([]cost.DailyCostItem{{Date: "2026-05-24", Amount: 125000}}, "USD")
	if !strings.Contains(svg, `overflow="visible"`) {
		t.Error("expected overflow visible on svg")
	}
	if !strings.Contains(svg, `text-anchor="start"`) || !strings.Contains(svg, `text-anchor="end"`) {
		t.Error("expected edge-aligned x labels")
	}
	if !strings.Contains(svg, "125,000") {
		t.Errorf("expected thousands separator in y-axis label:\n%s", svg)
	}
}

func TestXLabelAnchor(t *testing.T) {
	if xLabelAnchor(0, 30) != "start" || xLabelAnchor(29, 30) != "end" || xLabelAnchor(15, 30) != "middle" {
		t.Fatal("unexpected anchors")
	}
}

func TestDailyChartSVGEmpty(t *testing.T) {
	svg := dailyChartSVG(nil, "USD")
	if !strings.Contains(svg, "No daily cost data") {
		t.Fatalf("got %q", svg)
	}
}

func TestHtmlEscape(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"plain", "plain"},
		{"O'Brien", "O&#39;Brien"},
		{`a&b<c>d"e'f`, "a&amp;b&lt;c&gt;d&quot;e&#39;f"},
	}
	for _, tt := range tests {
		if got := htmlEscape(tt.in); got != tt.want {
			t.Errorf("htmlEscape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
