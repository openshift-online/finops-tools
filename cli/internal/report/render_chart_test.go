package report

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/openshift-online/finops-tools/core/cost"
	corereport "github.com/openshift-online/finops-tools/core/report"
)

func TestRenderCostsHTMLDailyChart(t *testing.T) {
	var buf bytes.Buffer
	err := RenderCostsHTML(&buf, corereport.CostsReport{
		GeneratedAt: time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC),
		StartDate:   "2026-04-25",
		EndDate:     "2026-05-24",
		Currency:    "USD",
		Metric:      "NetAmortizedCost",
		Total:       100,
		Daily: []cost.DailyCostItem{
			{Date: "2026-05-23", Amount: 30},
			{Date: "2026-05-24", Amount: 40},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	chart := doc.Find("svg.daily-chart")
	if chart.Length() != 1 {
		t.Fatalf("got %d daily charts in report, want 1", chart.Length())
	}
	svg, err := goquery.OuterHtml(chart)
	if err != nil {
		t.Fatal(err)
	}
	// On a 0..40 scale, 30 is 57 pixels below the top and 40 is at the top.
	assertDailyChartGeometry(t, svg, []dailyChartTestMarker{
		{78, 77, "2026-05-23: USD 30.00"},
		{876, 20, "2026-05-24: USD 40.00"},
	}, []dailyChartTestLabel{
		{78, 276, "2026-05-23"},
		{876, 276, "2026-05-24"},
	})
	if strings.Contains(out, "chart.js") || strings.Contains(out, "dailyChart") {
		t.Error("expected embedded SVG chart, not Chart.js canvas")
	}
}
