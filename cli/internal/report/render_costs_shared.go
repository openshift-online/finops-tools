package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/openshift-online/finops-tools/cli/internal/report/shared"
	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
	"github.com/openshift-online/finops-tools/core/cost"
	corereport "github.com/openshift-online/finops-tools/core/report"
)

// This file is the costs report's generate half: the pure conversion from the
// core struct to a shared.Report, with no io and no templates (R-2.3, R-6.3).
// RenderCostsHTML is the render half and does nothing but hand the result to
// the shared shell.

const (
	costsOrg   = "Cloud Financial Operations"
	costsTitle = "Costs Report"
	costsSlug  = "costs"

	// costsRowCap bounds the viewport, never the data: every row is in the
	// document, in the sort, in the filter and in the export (R-6.6, R-7.13).
	costsRowCap = 12

	// dateLayout is the format every date on a CostsReport carries.
	dateLayout = "2006-01-02"
)

// RenderCostsHTML renders the costs report as HTML to w.
//
// It writes nothing when the report cannot be rendered: costsReport refuses a
// currency the formatters cannot express, and shared.Render validates before
// it writes a byte.
func RenderCostsHTML(w io.Writer, r corereport.CostsReport) error {
	doc, err := costsReport(r)
	if err != nil {
		return err
	}
	return shared.Render(w, doc)
}

// costsReport converts a core CostsReport into the shared render layer's view
// model. It formats every figure through shared/format (R-1.2) and sorts
// everything it ranges over, so two runs of one report are byte-identical
// (R-3.6).
func costsReport(r corereport.CostsReport) (shared.Report, error) {
	if err := costsCurrencySupported(r.Currency); err != nil {
		return shared.Report{}, err
	}

	// R-7.2, R-7.3: the struct core/ assembled, marshalled once, at full
	// precision and with no truncation.
	source, err := json.Marshal(r)
	if err != nil {
		return shared.Report{}, fmt.Errorf("marshal costs report for the JSON export: %w", err)
	}

	// R-8.4: one figure, formatted once. The summary KPI and the total rows of
	// the account and service tables are all the same amount.
	total := r.Total
	totalText := sfmt.Amount(total)

	window := costsWindow(r)
	basis := metricLabel(r.Metric)
	scope := costsScope(r)

	sections := []shared.Section{
		{
			ID:      "s-totals",
			Title:   "Summary",
			Note:    noteBasis(basis, "whole window"),
			Partial: "section_kpis",
			VM:      costsKPIs(r, total, totalText, basis, window),
		},
		{
			ID:      "s-account",
			Title:   "Cost by account",
			Note:    "Linked accounts · ranked by spend",
			Partial: "section_table",
			VM: rankedTable(
				"cost-by-account", "Account", "accounts",
				basis+" by linked account"+forWindow(window)+
					". The total row is the report total, the same figure the summary shows.",
				rankedRows(r.ByAccount, cost.GroupByAccount), total),
		},
	}

	// The OU breakdown is optional: a run without an Organizations mapping has
	// none, and an empty table says less than no table.
	if len(r.ByOU) > 0 {
		sections = append(sections, shared.Section{
			ID:    "s-ou",
			Title: "Cost by organizational unit",
			Note:  "Organizational units · tree order",
			Lede: "Each amount is a subtree total, so a parent includes its children " +
				"and this column does not sum to the report total.",
			Partial: "section_table",
			VM:      ouTable(r.ByOU, total, basis),
		})
	}

	sections = append(sections,
		shared.Section{
			ID:      "s-service",
			Title:   "Cost by service",
			Note:    "Services · ranked by spend",
			Partial: "section_table",
			VM: rankedTable(
				"cost-by-service", "Service", "services",
				basis+" by AWS service"+forWindow(window)+
					". The total row is the report total, the same figure the summary shows.",
				rankedRows(r.ByService, cost.GroupByService), total),
		},
		shared.Section{
			ID:      "s-daily",
			Title:   "Daily cost",
			Note:    noteBasis(basis, "by day"),
			Partial: "section_figure",
			VM:      dailyFigure(r.Daily, window, basis),
		},
	)

	doc := shared.Report{
		Org:         costsOrg,
		Title:       costsTitle,
		Slug:        costsSlug,
		Month:       costsMonth(r),
		Window:      window,
		Metric:      basis,
		GeneratedAt: formatGeneratedAt(r.GeneratedAt),
		Meta:        costsMeta(r),
		Scope:       scope,
		Panels: []shared.Panel{{
			Scope:    scope,
			Sections: sections,
		}},
		Footnotes:  costsFootnotes(r, basis, window),
		SourceJSON: string(source),
	}
	return doc, nil
}

// costsScope is the report's panel scope, from the targets the run actually
// fetched: the resolved names of a small explicit set, or the cardinality of a
// large one (R-2.3). A report scoped to a subset of accounts no longer claims
// the organization root. The n == 0 case exists for tests and the empty
// report, not a live run: BuildCostsReport refuses to build without accounts.
func costsScope(r corereport.CostsReport) shared.Scope {
	switch n := len(r.Accounts); {
	case n == 0:
		return shared.Scope{ID: "all", Label: "All accounts"}
	case n <= costsAccountSummaryThreshold:
		labels := make([]string, 0, n)
		for _, a := range r.Accounts {
			labels = append(labels, a.AccountDisplayName())
		}
		return shared.Scope{ID: "accounts", Label: strings.Join(labels, ", ")}
	default:
		return shared.Scope{ID: "accounts", Label: sfmt.Count(float64(n)) + " accounts"}
	}
}

// costsCurrencySupported refuses a report the formatters cannot express.
//
// formatting.md § 4's formatters emit "$" unconditionally and there is no
// currency-aware variant upstream, so a EUR report would print a dollar sign
// against every figure on the page. Failing with the currency named is the
// honest option; the alternative is a report that is wrong in a way no reader
// can see. An empty currency is the zero value of a report with no data and
// is treated as US dollars.
func costsCurrencySupported(currency string) error {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "USD":
		return nil
	default:
		return fmt.Errorf(
			"costs report is denominated in %s: the shared formatters emit US dollars "+
				"unconditionally, so every figure would be printed with a dollar sign "+
				"(formatting.md § 4)", currency)
	}
}

// ── the summary KPIs ────────────────────────────────────────────────────────

func costsKPIs(r corereport.CostsReport, total float64, totalText, basis, window string) shared.KPIRow {
	days := windowDays(r)

	dailyAverage := ""
	daysSub := ""
	if days > 0 {
		dailyAverage = sfmt.Amount(total / float64(days))
		daysSub = sfmt.Count(float64(days)) + " days"
	}

	return shared.KPIRow{KPIs: []shared.KPI{
		{
			// The label names the metric the report was actually run on: a
			// report on unblended cost must not call its total amortized.
			Label:    "Total " + strings.ToLower(basis),
			Value:    totalText,
			Sub:      window,
			Polarity: shared.HigherIsWorse,
			Why: "The total AWS Cost Explorer returns for the window on this report's " +
				"metric basis. The account and service tables carry the same figure as their total row.",
		},
		{
			Label:    "Daily average",
			Value:    dailyAverage,
			Sub:      daysSub,
			Polarity: shared.HigherIsWorse,
			Why: "The total divided by the number of days in the reporting window, " +
				"inclusive of both end dates; the daily series is only the fallback when " +
				"the dates cannot be read.",
		},
		{
			Label:    "Linked accounts",
			Value:    sfmt.Count(float64(len(r.ByAccount))),
			Polarity: shared.Neutral,
			Why:      "Linked accounts with spend in the window: the rows of the account table.",
		},
		{
			Label:    "Services",
			Value:    sfmt.Count(float64(len(r.ByService))),
			Polarity: shared.Neutral,
			Why:      "AWS services with spend in the window: the rows of the service table.",
		},
	}}
}

// windowDays is the number of days the average is divided by: the length of
// the reporting window, inclusive of both end dates. Cost Explorer drops
// zero-cost days from the daily series, so the series undercounts a sparse
// window ($0/$30/$0 is 3 days, not 1); it is only the fallback, used when the
// dates cannot be parsed or end precedes start. Zero means the average cannot
// be computed and the KPI renders as absent rather than as a fabricated
// figure (R-8.3).
func windowDays(r corereport.CostsReport) int {
	start, errStart := time.Parse(dateLayout, r.StartDate)
	end, errEnd := time.Parse(dateLayout, r.EndDate)
	if errStart != nil || errEnd != nil || end.Before(start) {
		return len(r.Daily)
	}
	return int(end.Sub(start).Hours()/24) + 1
}

// ── the breakdown tables ────────────────────────────────────────────────────

// costsRow is one breakdown row, already labelled and ready to format.
type costsRow struct {
	key    string
	parent string
	amount float64
}

// rankedRows sorts a breakdown by spend, descending, with the label as the
// tie-break so two rows of equal amount keep a fixed order (R-3.6). The input
// slice is not modified.
func rankedRows(items []cost.CostBreakdownItem, groupBy cost.GroupBy) []costsRow {
	rows := make([]costsRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, costsRow{key: item.DisplayLabel(groupBy), amount: item.Amount})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].amount != rows[j].amount {
			return rows[i].amount > rows[j].amount
		}
		return rows[i].key < rows[j].key
	})
	return rows
}

// ouTreeRows keeps the OU breakdown in its pre-order tree order and resolves
// each row's parent from the depth column.
//
// Hierarchy is a Parent column rather than an indented key: indentation is not
// a cell kind the shared table module has, and inventing one in a report is
// the change that quietly grows the module set (R-1.3, R-9.1). A tree cell
// kind belongs upstream in finops-report-format first.
func ouTreeRows(items []cost.CostBreakdownItem) []costsRow {
	rows := make([]costsRow, 0, len(items))
	var ancestors []string // ancestors[d] is the most recent label at depth d
	for _, item := range items {
		label := item.DisplayLabel(cost.GroupByOU)
		depth := item.OUDepth
		if depth < 0 {
			depth = 0
		}

		parent := sfmt.Absent
		if depth > 0 && depth-1 < len(ancestors) {
			parent = ancestors[depth-1]
		}

		for len(ancestors) <= depth {
			ancestors = append(ancestors, "")
		}
		ancestors[depth] = label
		ancestors = ancestors[:depth+1]

		rows = append(rows, costsRow{key: label, parent: parent, amount: item.Amount})
	}
	return rows
}

// rankedTable is the Account and Service table: key, amount, share, and a
// pinned total row carrying the report total (R-8.4).
func rankedTable(id, keyHead, noun, caption string, rows []costsRow, total float64) shared.Table {
	t := shared.Table{
		ID:   id,
		Name: id,
		Cols: []shared.Col{
			{Head: keyHead},
			{Head: "Amount", Numeric: true},
			{Head: "Share", Numeric: true},
		},
		Caption: caption,
		RowCap:  costsRowCap,
		Zebra:   true,
		Filter:  &shared.Filter{Placeholder: "Filter " + noun + "…", Noun: noun},
	}
	for _, row := range rows {
		t.Rows = append(t.Rows, shared.Row{Cells: []shared.Cell{
			shared.Key(row.key),
			shared.AmountCell(row.amount),
			shareCell(row.amount, total),
		}})
	}
	t.Rows = append(t.Rows, shared.Row{Kind: shared.RowTotal, Cells: []shared.Cell{
		shared.Key("Total"),
		shared.AmountCell(total),
		shared.Num(shareText(total, total)),
	}})
	return t
}

// ouTable carries no total row: the amounts are subtree totals, so summing the
// column would double-count every parent.
func ouTable(items []cost.CostBreakdownItem, total float64, basis string) shared.Table {
	t := shared.Table{
		ID:   "cost-by-ou",
		Name: "cost-by-ou",
		Cols: []shared.Col{
			{Head: "OU"},
			{Head: "Parent"},
			{Head: "Amount", Numeric: true},
			{Head: "Share", Numeric: true},
		},
		Caption: basis + " by organizational unit, in tree order. " +
			"Each amount includes the unit's children, so the shares overlap.",
		Zebra: true,
		// The header note promises tree order and the Parent column only
		// reads correctly in it, so the table does not sort: one click on
		// Amount would destroy the hierarchy and leave the note untrue
		// (R-6.13, R-8.1).
		Unsortable: true,
		Filter:     &shared.Filter{Placeholder: "Filter units…", Noun: "units"},
	}
	for _, row := range ouTreeRows(items) {
		t.Rows = append(t.Rows, shared.Row{Cells: []shared.Cell{
			shared.Key(row.key),
			shared.Quiet(row.parent),
			shared.AmountCell(row.amount),
			shareCell(row.amount, total),
		}})
	}
	return t
}

// shareCell draws the share as a bar with its percentage in the <em> the
// exporter reads. ShareBarCell carries the numeric class itself, which is what
// makes the column sort and export as a number (R-7.7, R-7.8).
func shareCell(amount, total float64) shared.Cell {
	return shared.ShareBarCell(amount, total, shareText(amount, total))
}

// shareText is the one place a share is computed. PercentOfTotal returns 0 for
// a zero total, so a report with no spend renders 0.0% rather than dividing by
// zero.
func shareText(amount, total float64) string {
	return sfmt.Pct(corereport.PercentOfTotal(amount, total), 1)
}

// ── the daily figure ────────────────────────────────────────────────────────

// dailyFigure is the daily line chart and the table carrying the same numbers
// (R-6.17). With no daily points there is no chart and the table renders alone.
func dailyFigure(items []cost.DailyCostItem, window, basis string) shared.Figure {
	table := shared.Table{
		ID:      "daily",
		Name:    "daily",
		Cols:    []shared.Col{{Head: "Date"}, {Head: "Amount", Numeric: true}},
		Caption: basis + " by day" + forWindow(window) + ".",
		RowCap:  costsRowCap,
		Zebra:   true,
	}
	values := make([]float64, 0, len(items))
	for _, item := range items {
		table.Rows = append(table.Rows, shared.Row{Cells: []shared.Cell{
			shared.Key(item.Date),
			shared.AmountCell(item.Amount),
		}})
		values = append(values, item.Amount)
	}

	title := "Daily " + strings.ToLower(basis)
	fig := shared.Figure{
		Title: title,
		Cap:   axisCap(values),
		Table: &table,
	}
	if len(values) == 0 {
		return fig
	}

	fig.Chart = &shared.LineChart{
		Title:   title + forWindow(window),
		XLabels: dailyXLabels(items),
		Series: []shared.Series{{
			Label:  "Daily cost",
			Values: values,
			EndRaw: sfmt.Amount(values[len(values)-1]),
		}},
		YTicks: dailyTicks(values),
		Zero:   true,
	}
	return fig
}

// dailyXLabels labels at most maxLabels points spread evenly across the
// series, always including the first and last date. A month of dates written
// out in full overlaps into an unreadable band; the skipped labels are empty
// strings so the remaining ones stay on their own x positions.
func dailyXLabels(items []cost.DailyCostItem) []string {
	const maxLabels = 8
	labels := make([]string, len(items))
	count := min(maxLabels, len(items))
	for k := range count {
		i := k * (len(items) - 1) / max(count-1, 1)
		labels[i] = items[i].Date
	}
	return labels
}

// dailyBounds is the chart's y-domain: zero to the highest value, extended
// below zero when a day is negative.
//
// Cost Explorer returns refunds and credits unfiltered, so a negative day is
// ordinary data. Zero on the LineChart means "include zero", not "clamp to
// zero", and the domain has to span the lowest value or the point plots
// outside the plot box — which the SVG draws anyway, because it is rendered
// with overflow:visible.
func dailyBounds(values []float64) (low, high float64) {
	for _, v := range values {
		if v < low {
			low = v
		}
		if v > high {
			high = v
		}
	}
	return low, high
}

// dailyTicks puts a tick on zero and spans whatever side of it the data uses,
// so every tick lands inside the plot area. A series that is entirely zero
// gets one tick: five ticks all reading $0 at the same height is noise, not
// an axis.
func dailyTicks(values []float64) []shared.Tick {
	low, high := dailyBounds(values)

	ticks := []shared.Tick{{Value: 0, Label: sfmt.AmountCompact(0)}}
	if high > 0 {
		const steps = 4
		for i := 1; i <= steps; i++ {
			v := high * float64(i) / steps
			ticks = append(ticks, shared.Tick{Value: v, Label: sfmt.AmountCompact(v)})
		}
	}
	if low < 0 {
		const steps = 2
		for i := 1; i <= steps; i++ {
			v := low * float64(i) / steps
			ticks = append(ticks, shared.Tick{Value: v, Label: sfmt.AmountCompact(v)})
		}
	}
	return ticks
}

// axisClause states what the y-axis actually does, which stops being "starts
// at zero" the moment a refund puts a day below the baseline (R-8.3). The
// figure's caption and the footnote are both built from it, so the page
// cannot describe the axis two ways (R-4.17, R-8.7).
func axisClause(values []float64) string {
	if low, _ := dailyBounds(values); low < 0 {
		return "y-axis includes zero; a day below it is a net credit or refund"
	}
	return "y-axis starts at zero"
}

func axisCap(values []float64) string { return "The " + axisClause(values) + "." }

// ── masthead, footnotes and small strings ───────────────────────────────────

// costsAccountSummaryThreshold is the point at which the Costs masthead
// stops naming accounts and states how many there are. A live run put 2,313
// names into the page title and the header; past a dozen the list is not
// information. Only the Costs masthead collapses: the anomaly report and any
// other FormatAccountSummary caller keep naming every account.
const costsAccountSummaryThreshold = 10

// costsMeta is the masthead's report-specific metadata. The reporting window
// is NOT in here: provenanceMeta derives it from Report.Window, and a second
// pair would restate it (R-7.12).
func costsMeta(r corereport.CostsReport) []shared.MetaPair {
	var meta []shared.MetaPair
	summary := formatAccountSummary(r.Accounts)
	if len(r.Accounts) > costsAccountSummaryThreshold {
		summary = sfmt.Count(float64(len(r.Accounts))) + " accounts"
	}
	if summary != "" {
		meta = append(meta, shared.MetaPair{Term: "Accounts", Value: summary})
	}
	return meta
}

// costsFootnotes states the metric basis, the window, the generated-at time in
// UTC and the daily chart's zero baseline (R-8.7, R-4.17).
func costsFootnotes(r corereport.CostsReport, basis, window string) []string {
	notes := []string{
		"Figures are AWS Cost Explorer " + strings.ToLower(basis) + " (" + r.Metric + "), in US dollars.",
	}
	if window != "" {
		notes = append(notes, "Window: "+window+", inclusive of both dates.")
	}

	values := make([]float64, 0, len(r.Daily))
	for _, item := range r.Daily {
		values = append(values, item.Amount)
	}

	return append(notes,
		"Generated "+formatGeneratedAt(r.GeneratedAt)+".",
		"The daily chart's "+axisClause(values)+".",
	)
}

// metricLabel turns a Cost Explorer metric id into prose. An id this does not
// know is printed as it arrived; an absent one returns the empty string, which
// Validate refuses (R-7.12) rather than letting the report ship without a
// stated basis.
func metricLabel(metric string) string {
	switch strings.TrimSpace(metric) {
	case "":
		return ""
	case cost.MetricNetAmortized:
		return "Net amortized cost"
	case "AmortizedCost":
		return "Amortized cost"
	case "UnblendedCost":
		return "Unblended cost"
	case "NetUnblendedCost":
		return "Net unblended cost"
	case "BlendedCost":
		return "Blended cost"
	default:
		return strings.TrimSpace(metric)
	}
}

// noteBasis is a section header note: basis and ordering, never a count
// (R-8.1).
func noteBasis(basis, ordering string) string {
	if basis == "" {
		return ordering
	}
	return basis + " · " + ordering
}

// costsWindow is the reporting window as one string, or "" when the report
// carries no usable dates.
func costsWindow(r corereport.CostsReport) string {
	start, end := strings.TrimSpace(r.StartDate), strings.TrimSpace(r.EndDate)
	switch {
	case start != "" && end != "":
		return start + " – " + end
	case start != "":
		return start
	default:
		return end
	}
}

// forWindow is the " for <window>" clause, dropped when there is no window, so
// a caption never trails off as "by day .".
func forWindow(window string) string {
	if window == "" {
		return ""
	}
	return " for " + window
}

// costsMonth is the YYYY-MM the export filenames carry (R-7.11): the month the
// window ends in, falling back to the month it starts in and then to the run
// time, so the field is never empty.
func costsMonth(r corereport.CostsReport) string {
	for _, d := range []string{r.EndDate, r.StartDate} {
		if t, err := time.Parse(dateLayout, strings.TrimSpace(d)); err == nil {
			return t.Format("2006-01")
		}
	}
	return r.GeneratedAt.UTC().Format("2006-01")
}

func formatGeneratedAt(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}
