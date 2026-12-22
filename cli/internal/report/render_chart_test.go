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
		EndDate:     "2026-05-25",
		Currency:    "USD",
		Metric:      "NetAmortizedCost",
		Total:       100,
		Daily: []cost.DailyCostItem{
			{Date: "2026-05-23", Amount: 30},
			{Date: "2026-05-24", Amount: 40},
			{Date: "2026-05-25", Amount: 30},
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
	chart := doc.Find("#s-daily svg[role=img]")
	if chart.Length() != 1 {
		t.Fatalf("got %d daily charts in report, want 1", chart.Length())
	}
	markers := chart.Find("circle")
	if markers.Length() != 3 || markers.First().AttrOr("cy", "") != "105.0" || markers.Eq(1).AttrOr("cy", "") != "20.0" || markers.Last().AttrOr("cy", "") != "105.0" {
		t.Fatal("expected one point for each day, with equal costs aligned on the zero-based axis")
	}
	for i, date := range []string{"2026-05-23", "2026-05-24", "2026-05-25"} {
		label := chart.Find("text[text-anchor=middle]").Eq(i)
		if label.Text() != date || label.AttrOr("x", "") != markers.Eq(i).AttrOr("cx", "") {
			t.Errorf("date %s does not align with its chart point", date)
		}
	}
	if strings.Contains(out, "chart.js") || strings.Contains(out, "dailyChart") {
		t.Error("expected embedded SVG chart, not Chart.js canvas")
	}
}

func TestDailyXLabelsThirtyPointsGetExactlyEightSpreadLabels(t *testing.T) {
	items := make([]cost.DailyCostItem, 30)
	for i := range items {
		items[i] = cost.DailyCostItem{
			Date:   time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format("2006-01-02"),
			Amount: float64(i),
		}
	}

	labels := dailyXLabels(items)
	labelled := 0
	for i, l := range labels {
		if l != "" {
			labelled++
			if l != items[i].Date {
				t.Errorf("label %q at index %d does not match the item's date %q", l, i, items[i].Date)
			}
		}
	}
	if labelled != 8 {
		t.Errorf("%d labels for 30 points, want exactly 8", labelled)
	}
	if labels[0] != items[0].Date || labels[29] != items[29].Date {
		t.Errorf("endpoints not labelled: first = %q, last = %q", labels[0], labels[29])
	}

	// Fewer points than maxLabels: every point keeps its label.
	short := dailyXLabels(items[:3])
	for i, l := range short {
		if l != items[i].Date {
			t.Errorf("short series label %d = %q, want %q", i, l, items[i].Date)
		}
	}
}
