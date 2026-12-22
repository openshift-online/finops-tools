package report

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/openshift-online/finops-tools/cli/internal/report/shared"
	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
	"github.com/openshift-online/finops-tools/core/cost"
	corereport "github.com/openshift-online/finops-tools/core/report"
)

// costsFixture is the report every test below starts from: one window, a
// total that does not have to equal the sum of any column, and a small
// breakdown in each axis.
func costsFixture() corereport.CostsReport {
	return corereport.CostsReport{
		GeneratedAt: time.Date(2026, 5, 26, 10, 0, 0, 0, time.UTC),
		StartDate:   "2026-04-25",
		EndDate:     "2026-05-24",
		Currency:    "USD",
		Metric:      cost.MetricNetAmortized,
		Total:       1000,
		ByAccount: []cost.CostBreakdownItem{
			{Account: "111111111111", AccountName: "Member", Amount: 600},
			{Account: "222222222222", AccountName: "Other", Amount: 400},
		},
		ByService: []cost.CostBreakdownItem{
			{Service: "Amazon EC2", Amount: 700},
			{Service: "Amazon S3", Amount: 300},
		},
		ByOU: []cost.CostBreakdownItem{
			{OUID: "r-root", OUName: "Root", OUDepth: 0, Amount: 1000},
			{OUID: "ou-prod", OUName: "Production", OUDepth: 1, Amount: 600},
			{OUID: "ou-team", OUName: "Team A", OUDepth: 2, Amount: 250},
			{OUID: "ou-stg", OUName: "Staging", OUDepth: 1, Amount: 400},
		},
		Daily: []cost.DailyCostItem{
			{Date: "2026-05-22", Amount: 20},
			{Date: "2026-05-23", Amount: 30},
			{Date: "2026-05-24", Amount: 40},
		},
		Accounts: []cost.AccountTarget{{
			AccountID:   "123456789012",
			DisplayName: "RH Control Production",
		}},
	}
}

func mustCostsReport(t *testing.T, r corereport.CostsReport) shared.Report {
	t.Helper()
	doc, err := costsReport(r)
	if err != nil {
		t.Fatalf("costsReport: %v", err)
	}
	return doc
}

// sectionIDs returns the ids of the one panel's sections, in document order.
func sectionIDs(doc shared.Report) []string {
	if len(doc.Panels) == 0 {
		return nil
	}
	ids := make([]string, 0, len(doc.Panels[0].Sections))
	for _, s := range doc.Panels[0].Sections {
		ids = append(ids, s.ID)
	}
	return ids
}

func findSection(t *testing.T, doc shared.Report, id string) shared.Section {
	t.Helper()
	for _, p := range doc.Panels {
		for _, s := range p.Sections {
			if s.ID == id {
				return s
			}
		}
	}
	t.Fatalf("section %q not found; have %v", id, sectionIDs(doc))
	return shared.Section{}
}

func sectionTable(t *testing.T, doc shared.Report, id string) shared.Table {
	t.Helper()
	s := findSection(t, doc, id)
	switch vm := s.VM.(type) {
	case shared.Table:
		return vm
	case shared.Figure:
		if vm.Table == nil {
			t.Fatalf("section %q figure has no table", id)
		}
		return *vm.Table
	}
	t.Fatalf("section %q VM is %T, not a table", id, s.VM)
	return shared.Table{}
}

// totalRow returns the pinned total row of a table.
func totalRow(t *testing.T, tbl shared.Table) shared.Row {
	t.Helper()
	for _, row := range tbl.Rows {
		if row.Kind == shared.RowTotal {
			return row
		}
	}
	t.Fatalf("table %q has no total row", tbl.ID)
	return shared.Row{}
}

func TestCostsReportSections(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())

	if len(doc.Panels) != 1 {
		t.Fatalf("panels = %d, want 1 (single scope, no tab strip)", len(doc.Panels))
	}
	if got := doc.Panels[0].Scope; got.ID != "accounts" || got.Label != "RH Control Production" {
		t.Errorf("scope = {ID: %q, Label: %q}, want the report's single account (R-2.3)", got.ID, got.Label)
	}

	want := []string{"s-totals", "s-account", "s-ou", "s-service", "s-daily"}
	got := sectionIDs(doc)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("section ids = %v, want %v", got, want)
	}

	// s-ou is emitted only when there is an OU breakdown.
	noOU := costsFixture()
	noOU.ByOU = nil
	for _, id := range sectionIDs(mustCostsReport(t, noOU)) {
		if id == "s-ou" {
			t.Error("s-ou present with an empty ByOU")
		}
	}

	// The partials each section names.
	for id, partial := range map[string]string{
		"s-totals":  "section_kpis",
		"s-account": "section_table",
		"s-ou":      "section_table",
		"s-service": "section_table",
		"s-daily":   "section_figure",
	} {
		if p := findSection(t, doc, id).Partial; p != partial {
			t.Errorf("section %q partial = %q, want %q", id, p, partial)
		}
	}

	row, ok := findSection(t, doc, "s-totals").VM.(shared.KPIRow)
	if !ok {
		t.Fatalf("s-totals VM is %T, want shared.KPIRow", findSection(t, doc, "s-totals").VM)
	}
	wantKPIs := []struct {
		label    string
		polarity shared.Polarity
	}{
		{"Total net amortized cost", shared.HigherIsWorse},
		{"Daily average", shared.HigherIsWorse},
		{"Linked accounts", shared.Neutral},
		{"Services", shared.Neutral},
	}
	if len(row.KPIs) != len(wantKPIs) {
		t.Fatalf("KPIs = %d, want %d", len(row.KPIs), len(wantKPIs))
	}
	for i, w := range wantKPIs {
		got := row.KPIs[i]
		if got.Label != w.label {
			t.Errorf("KPI %d label = %q, want %q", i, got.Label, w.label)
		}
		if got.Polarity != w.polarity {
			t.Errorf("KPI %q polarity = %v, want %v", got.Label, got.Polarity, w.polarity)
		}
		if strings.TrimSpace(got.Why) == "" {
			t.Errorf("KPI %q has no Why (R-6.4)", got.Label)
		}
	}

	if err := shared.Validate(doc); err != nil {
		t.Errorf("Validate: %v", err)
	}
}

func TestCostsHeaderNotesCarryBasisNotCounts(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())
	if note := findSection(t, doc, "s-account").Note; note != "Linked accounts · ranked by spend" {
		t.Errorf("s-account note = %q", note)
	}
	if note := findSection(t, doc, "s-service").Note; note != "Services · ranked by spend" {
		t.Errorf("s-service note = %q", note)
	}
	// R-8.1: a note states basis and ordering and carries no typed quantity.
	for _, s := range doc.Panels[0].Sections {
		if strings.ContainsAny(s.Note, "0123456789") {
			t.Errorf("section %q note contains a count: %q", s.ID, s.Note)
		}
	}
}

func TestCostsTablesHaveDistinctIDs(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())
	want := map[string]string{
		"s-account": "cost-by-account",
		"s-ou":      "cost-by-ou",
		"s-service": "cost-by-service",
		"s-daily":   "daily",
	}
	seen := map[string]bool{}
	for id, name := range want {
		tbl := sectionTable(t, doc, id)
		if tbl.ID != name || tbl.Name != name {
			t.Errorf("section %q table id/name = %q/%q, want %q", id, tbl.ID, tbl.Name, name)
		}
		if seen[tbl.ID] {
			t.Errorf("duplicate table id %q", tbl.ID)
		}
		seen[tbl.ID] = true
	}
}

func TestCostsReportRejectsNonUSD(t *testing.T) {
	r := costsFixture()
	r.Currency = "EUR"

	if _, err := costsReport(r); err == nil {
		t.Fatal("costsReport accepted a EUR report")
	} else if !strings.Contains(err.Error(), "EUR") {
		t.Errorf("error does not name the currency: %v", err)
	}

	var buf bytes.Buffer
	if err := RenderCostsHTML(&buf, r); err == nil {
		t.Error("RenderCostsHTML accepted a EUR report")
	}
	if buf.Len() != 0 {
		t.Errorf("RenderCostsHTML wrote %d bytes for a rejected report", buf.Len())
	}
}

func TestRenderCostsHTMLRequiresMetric(t *testing.T) {
	r := costsFixture()
	r.Metric = ""

	var buf bytes.Buffer
	err := RenderCostsHTML(&buf, r)
	if err == nil {
		t.Fatal("RenderCostsHTML rendered a report with no metric (R-7.12)")
	}
	if !strings.Contains(err.Error(), "Metric") {
		t.Errorf("error does not name the missing field: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("RenderCostsHTML wrote %d bytes for a rejected report", buf.Len())
	}
}

// TestRenderCostsHTMLRefusesUnserialisableData covers the JSON export guard:
// R-7.2 wants the report's own data embedded, so a report whose figures cannot
// be marshalled has no honest export and is refused rather than shipped with a
// Source data button that hands over nothing.
func TestRenderCostsHTMLRefusesUnserialisableData(t *testing.T) {
	r := costsFixture()
	r.Total = math.Inf(1)

	var buf bytes.Buffer
	err := RenderCostsHTML(&buf, r)
	if err == nil {
		t.Fatal("RenderCostsHTML rendered a report it could not marshal")
	}
	if !strings.Contains(err.Error(), "JSON export") {
		t.Errorf("error does not say what failed: %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("RenderCostsHTML wrote %d bytes for a rejected report", buf.Len())
	}
}

func TestCostsReportZeroTotal(t *testing.T) {
	r := costsFixture()
	r.Total = 0
	for i := range r.ByAccount {
		r.ByAccount[i].Amount = 0
	}
	for i := range r.ByService {
		r.ByService[i].Amount = 0
	}
	for i := range r.ByOU {
		r.ByOU[i].Amount = 0
	}
	for i := range r.Daily {
		r.Daily[i].Amount = 0
	}

	doc := mustCostsReport(t, r)

	kpis := findSection(t, doc, "s-totals").VM.(shared.KPIRow).KPIs
	// A real zero is not an absent value (formatting.md § 5).
	if kpis[0].Value != "$0" {
		t.Errorf("total KPI = %q, want $0", kpis[0].Value)
	}
	if kpis[1].Value != "$0" {
		t.Errorf("daily average KPI = %q, want $0", kpis[1].Value)
	}

	for _, id := range []string{"s-account", "s-ou", "s-service"} {
		tbl := sectionTable(t, doc, id)
		for _, row := range tbl.Rows {
			share := row.Cells[len(row.Cells)-1]
			text := share.Text + string(share.HTML)
			if !strings.Contains(text, "0.0%") {
				t.Errorf("%s share cell = %q, want 0.0%%", id, text)
			}
		}
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	// The report body only: the inlined behaviour layer says "isNaN".
	body := between(buf.String(), "<main>", "</main>")
	if body == "" {
		t.Fatal("no <main> in the output")
	}
	if strings.Contains(body, "NaN") || strings.Contains(body, "Inf") {
		t.Error("a zero total produced NaN or Inf in the output")
	}
}

func TestCostsReportEmptyBreakdowns(t *testing.T) {
	r := costsFixture()
	r.Total = 0
	r.ByAccount = nil
	r.ByService = nil
	r.ByOU = nil
	r.Daily = nil

	doc := mustCostsReport(t, r)

	for _, id := range []string{"s-account", "s-service", "s-daily"} {
		tbl := sectionTable(t, doc, id)
		if len(tbl.Cols) == 0 {
			t.Errorf("section %q renders no column headers", id)
		}
	}
	// The daily figure renders its table and no chart.
	fig := findSection(t, doc, "s-daily").VM.(shared.Figure)
	if fig.Chart != nil {
		t.Error("daily figure carries a chart with no data points")
	}
	if fig.Table == nil {
		t.Fatal("daily figure has no table (R-6.17)")
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if v := shared.StaticChecks(buf.Bytes()); len(v) != 0 {
		t.Errorf("StaticChecks: %v", v)
	}
	if strings.Contains(buf.String(), "<svg viewBox") {
		t.Error("an empty daily series still drew an SVG")
	}
}

func TestCostsMastheadDoesNotDumpAccounts(t *testing.T) {
	r := costsFixture()
	r.Accounts = make([]cost.AccountTarget, 2313)
	for i := range r.Accounts {
		r.Accounts[i] = cost.AccountTarget{
			AccountID:   "1111111111" + string(rune('0'+i%10)) + "1",
			DisplayName: "Account number " + string(rune('A'+i%26)),
		}
	}

	doc := mustCostsReport(t, r)

	var accounts string
	for _, m := range doc.Meta {
		if m.Term == "Accounts" {
			accounts = m.Value
		}
	}
	if accounts != "2,313 accounts" {
		t.Errorf("accounts meta = %q, want \"2,313 accounts\"", accounts)
	}
	if len(doc.Title) >= 120 {
		t.Errorf("title is %d characters", len(doc.Title))
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	title := between(buf.String(), "<title>", "</title>")
	if title == "" {
		t.Fatal("no <title> in the output")
	}
	if len(title) >= 120 {
		t.Errorf("<title> is %d characters: %q", len(title), title)
	}

	// Below the threshold the names are still listed.
	few := costsFixture()
	few.Accounts = []cost.AccountTarget{
		{AccountID: "111111111111", DisplayName: "One"},
		{AccountID: "222222222222", DisplayName: "Two"},
	}
	small := mustCostsReport(t, few)
	for _, m := range small.Meta {
		if m.Term == "Accounts" && m.Value != "One, Two" {
			t.Errorf("accounts meta = %q, want \"One, Two\"", m.Value)
		}
	}
}

func TestCostsTotalsReconcile(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())

	kpi := findSection(t, doc, "s-totals").VM.(shared.KPIRow).KPIs[0].Value
	account := cellText(totalRow(t, sectionTable(t, doc, "s-account")).Cells[1])
	service := cellText(totalRow(t, sectionTable(t, doc, "s-service")).Cells[1])

	if kpi != account || kpi != service {
		t.Errorf("totals disagree (R-8.4): KPI %q, account table %q, service table %q",
			kpi, account, service)
	}
	if kpi != "$1,000" {
		t.Errorf("total = %q, want $1,000", kpi)
	}
}

func cellText(c shared.Cell) string {
	if c.HTML != "" {
		return string(c.HTML)
	}
	return c.Text
}

func TestCostsOUTableUsesParentColumn(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())
	tbl := sectionTable(t, doc, "s-ou")

	if len(tbl.Cols) != 4 || tbl.Cols[1].Head != "Parent" {
		t.Fatalf("OU columns = %v, want OU · Parent · Amount · Share", tbl.Cols)
	}
	// Hierarchy is a column, never leading whitespace in the key (R-1.3). The
	// parent is written exactly as the key column writes it, so a filter on an
	// OU name matches both.
	wantParents := []string{"—", "Root (r-root)", "Production (ou-prod)", "Root (r-root)"}
	for i, row := range tbl.Rows {
		if strings.HasPrefix(row.Cells[0].Text, " ") {
			t.Errorf("OU row %d key is indented: %q", i, row.Cells[0].Text)
		}
		if i < len(wantParents) && row.Cells[1].Text != wantParents[i] {
			t.Errorf("OU row %d parent = %q, want %q", i, row.Cells[1].Text, wantParents[i])
		}
	}
}

func TestCostsBreakdownsAreRankedBySpend(t *testing.T) {
	r := costsFixture()
	// Arrive out of order; the note promises "ranked by spend".
	r.ByService = []cost.CostBreakdownItem{
		{Service: "Amazon S3", Amount: 300},
		{Service: "Amazon EC2", Amount: 700},
	}
	tbl := sectionTable(t, mustCostsReport(t, r), "s-service")
	if tbl.Rows[0].Cells[0].Text != "Amazon EC2" {
		t.Errorf("first service row = %q, want Amazon EC2", tbl.Rows[0].Cells[0].Text)
	}
}

func TestCostsFootnotesStateBasisWindowAndZeroAxis(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())
	joined := strings.Join(doc.Footnotes, "\n")
	for _, want := range []string{
		"net amortized",
		"2026-04-25",
		"2026-05-24",
		"2026-05-26 10:00:00 UTC",
		"zero",
	} {
		if !strings.Contains(strings.ToLower(joined), strings.ToLower(want)) {
			t.Errorf("footnotes missing %q:\n%s", want, joined)
		}
	}
}

// TestCostsProseFollowsTheMetric covers R-8.1 for the words as well as the
// numbers: a report run on unblended cost must not describe its total as
// amortized anywhere on the page.
func TestCostsProseFollowsTheMetric(t *testing.T) {
	r := costsFixture()
	r.Metric = "UnblendedCost"

	doc := mustCostsReport(t, r)

	if doc.Metric != "Unblended cost" {
		t.Errorf("report metric = %q, want \"Unblended cost\"", doc.Metric)
	}
	kpi := findSection(t, doc, "s-totals").VM.(shared.KPIRow).KPIs[0].Label
	if kpi != "Total unblended cost" {
		t.Errorf("total KPI label = %q", kpi)
	}
	if caption := sectionTable(t, doc, "s-account").Caption; !strings.HasPrefix(caption, "Unblended cost") {
		t.Errorf("account caption = %q", caption)
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	body := between(buf.String(), "<main>", "</main>")
	if strings.Contains(strings.ToLower(body), "amortized") {
		t.Error("an unblended-cost report says amortized in its body")
	}
}

func TestCostsSourceJSONIsTheReportAtFullPrecision(t *testing.T) {
	r := costsFixture()
	r.Total = 1234.5678901234
	doc := mustCostsReport(t, r)

	var back corereport.CostsReport
	if err := json.Unmarshal([]byte(doc.SourceJSON), &back); err != nil {
		t.Fatalf("SourceJSON does not parse: %v", err)
	}
	if back.Total != r.Total {
		t.Errorf("SourceJSON total = %v, want %v (R-7.2)", back.Total, r.Total)
	}
	if len(back.ByAccount) != len(r.ByAccount) {
		t.Errorf("SourceJSON truncated the account breakdown (R-7.2)")
	}
	if strings.Contains(doc.SourceJSON, "AWSConfig") {
		t.Error("SourceJSON carries AWS credentials")
	}
}

func TestRenderCostsHTMLPassesStaticChecks(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderCostsHTML(&buf, costsFixture()); err != nil {
		t.Fatal(err)
	}
	if v := shared.StaticChecks(buf.Bytes()); len(v) != 0 {
		t.Errorf("StaticChecks: %v", v)
	}
	meta := between(buf.String(), "<dl>", "</dl>")
	for _, want := range []string{
		"<dt>Reporting window</dt><dd>2026-04-25 – 2026-05-24</dd>",
		"<dt>Metric</dt><dd>Net amortized cost</dd>",
		"<dt>Generated</dt><dd>2026-05-26 10:00:00 UTC</dd>",
	} {
		if strings.Count(meta, want) != 1 {
			t.Errorf("expected exactly one provenance pair %s", want)
		}
	}
}

func TestRenderCostsHTMLIsByteStable(t *testing.T) {
	var a, b bytes.Buffer
	if err := RenderCostsHTML(&a, costsFixture()); err != nil {
		t.Fatal(err)
	}
	if err := RenderCostsHTML(&b, costsFixture()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two renders of one fixture differ (R-3.6)")
	}
}

func between(s, open, close string) string {
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	rest := s[i+len(open):]
	j := strings.Index(rest, close)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// TestCostsKeepsTheSignOnNegativeAmounts covers the one trap formatting.md
// § 3.1 hands to review by name. Cost Explorer applies no RECORD_TYPE filter
// anywhere in core/cost, so refunds, credits and Savings Plans negations
// reach the renderer in an ordinary per-service breakdown. USD is
// magnitude-only: routed through it, a −$120 refund printed as $120 beside a
// share of −12.0%, a row contradicting itself.
func TestCostsKeepsTheSignOnNegativeAmounts(t *testing.T) {
	r := costsFixture()
	r.ByService = append(r.ByService, cost.CostBreakdownItem{Service: "Refund", Amount: -120})
	r.Daily = append(r.Daily, cost.DailyCostItem{Date: "2026-05-25", Amount: -50})

	doc := mustCostsReport(t, r)
	tbl := sectionTable(t, doc, "s-service")

	var found bool
	for _, row := range tbl.Rows {
		if row.Cells[0].Text != "Refund" {
			continue
		}
		found = true
		amount, share := row.Cells[1].Text, string(row.Cells[2].HTML)
		if amount != "−$120" {
			t.Errorf("refund amount = %q, want −$120", amount)
		}
		// The two columns are the same quantity seen two ways; they cannot
		// disagree about its sign.
		if strings.Contains(amount, sfmt.Minus) != strings.Contains(share, sfmt.Minus) {
			t.Errorf("amount %q and share %q disagree in sign", amount, share)
		}
	}
	if !found {
		t.Fatal("the refund row is missing from the service table")
	}

	// The daily table and the chart's direct label carry the sign too.
	if last := sectionTable(t, doc, "s-daily").Rows[3].Cells[1].Text; last != "−$50" {
		t.Errorf("negative daily amount = %q, want −$50", last)
	}
	fig := findSection(t, doc, "s-daily").VM.(shared.Figure)
	if fig.Chart.Series[0].EndRaw != "−$50" {
		t.Errorf("chart end label = %q, want −$50", fig.Chart.Series[0].EndRaw)
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	body := between(buf.String(), "<main>", "</main>")

	// A bar cannot have negative length.
	if strings.Contains(body, "width:-") {
		t.Error("a negative share drew a negative-width bar")
	}
	// Every marker stays inside the plot box: the SVG is overflow:visible, so
	// a point below a clamped baseline would draw over the page.
	for _, m := range regexp.MustCompile(`cy="([-0-9.]+)"`).FindAllStringSubmatch(body, -1) {
		cy, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatalf("unparseable cy %q", m[1])
		}
		if cy < 20 || cy > 360 {
			t.Errorf("a daily marker at cy=%v is outside the plot box", cy)
		}
	}
	// And the page says what the axis actually does (R-4.17, R-8.3).
	if !strings.Contains(strings.Join(doc.Footnotes, "\n"), "includes zero") {
		t.Errorf("footnotes still claim the axis starts at zero:\n%v", doc.Footnotes)
	}
	if v := shared.StaticChecks(buf.Bytes()); len(v) != 0 {
		t.Errorf("StaticChecks: %v", v)
	}

	// A refund changes no figure between two renders of one fixture (R-3.6).
	var again bytes.Buffer
	if err := shared.Render(&again, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.Equal(buf.Bytes(), again.Bytes()) {
		t.Error("two renders of the negative fixture differ")
	}
}

// TestCostsDailyChartAllNegativeKeepsZeroInsideThePlot asserts a net-refund
// month — every daily value negative — still gets a domain that includes zero.
// The old Zero clamp only reached down from positive data; an all-negative
// series left yMax below zero, so the zero tick rendered outside the plot box
// and, with overflow:visible, over the page (review finding on this branch).
func TestCostsDailyChartAllNegativeKeepsZeroInsideThePlot(t *testing.T) {
	r := costsFixture()
	r.Daily = []cost.DailyCostItem{
		{Date: "2026-05-22", Amount: -20},
		{Date: "2026-05-23", Amount: -30},
		{Date: "2026-05-24", Amount: -40},
	}

	doc := mustCostsReport(t, r)
	fig := findSection(t, doc, "s-daily").VM.(shared.Figure)
	if fig.Chart == nil {
		t.Fatal("all-negative daily data produced no chart")
	}
	if fig.Chart.Zero != true {
		t.Fatal("the daily chart no longer asks for a zero axis")
	}

	svg := string(shared.LineChartSVG(*fig.Chart))

	// The plot box spans y 20..360 (width 800, height 400, padTop 20, padBot
	// 40). Every gridline — including the zero tick — must land inside it.
	for _, m := range regexp.MustCompile(`y1="([-0-9.]+)"`).FindAllStringSubmatch(svg, -1) {
		y, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatalf("unparseable tick y %q", m[1])
		}
		if y < 20 || y > 360 {
			t.Errorf("a tick at y=%v is outside the plot box", y)
		}
	}
	// Zero is the top of the domain now, so its label is present and the
	// negative markers sit inside the box.
	if !strings.Contains(svg, ">$0</text>") {
		t.Error("the zero tick label is missing from the all-negative chart")
	}
	for _, m := range regexp.MustCompile(`cy="([-0-9.]+)"`).FindAllStringSubmatch(svg, -1) {
		cy, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatalf("unparseable cy %q", m[1])
		}
		if cy < 20 || cy > 360 {
			t.Errorf("a daily marker at cy=%v is outside the plot box", cy)
		}
	}
}

// TestCostsOUTableDoesNotSort: the note says tree order and the Parent column
// only reads correctly in it, so sorting is off (R-6.13, R-8.1).
func TestCostsOUTableDoesNotSort(t *testing.T) {
	doc := mustCostsReport(t, costsFixture())
	if !sectionTable(t, doc, "s-ou").Unsortable {
		t.Error("the OU table sorts, which destroys the tree order its note promises")
	}

	var buf bytes.Buffer
	if err := shared.Render(&buf, doc); err != nil {
		t.Fatalf("Render: %v", err)
	}
	ou := between(buf.String(), `<div class="tw" id="s-ou-cost-by-ou"`, "</table>")
	if ou == "" {
		t.Fatal("missing OU table in rendered report")
	}
	if strings.Contains(ou, "data-sort") {
		t.Error("the OU table's headers are still sortable in the markup")
	}
}

// TestWindowDaysUsesTheWindowNotTheSeries: Cost Explorer drops zero-cost
// days from the daily series, so a $0/$30/$0 window must still divide by 3.
func TestWindowDaysUsesTheWindowNotTheSeries(t *testing.T) {
	r := costsFixture()
	r.StartDate = "2026-05-22"
	r.EndDate = "2026-05-24"
	r.Daily = []cost.DailyCostItem{{Date: "2026-05-23", Amount: 30}}
	if got := windowDays(r); got != 3 {
		t.Errorf("windowDays = %d, want 3 (window length, not the 1-day series)", got)
	}

	// The KPI states the average over the whole window.
	kpis := mustCostsReport(t, r).Panels[0].Sections[0].VM.(shared.KPIRow).KPIs
	if kpis[1].Value != "$333" || kpis[1].Sub != "3 days" {
		t.Errorf("daily average = %q / %q, want $333 / 3 days", kpis[1].Value, kpis[1].Sub)
	}
}

func TestWindowDaysFallsBackToSeriesWhenDatesUnreadable(t *testing.T) {
	r := costsFixture()
	r.StartDate = "not-a-date"
	r.EndDate = "2026-05-24"
	if got := windowDays(r); got != len(r.Daily) {
		t.Errorf("windowDays = %d, want %d (series length)", got, len(r.Daily))
	}

	r.StartDate = "2026-05-24"
	r.EndDate = "2026-05-22" // end before start
	if got := windowDays(r); got != len(r.Daily) {
		t.Errorf("windowDays = %d, want %d (series length)", got, len(r.Daily))
	}

	// Neither dates nor series: no average at all.
	r.Daily = nil
	if got := windowDays(r); got != 0 {
		t.Errorf("windowDays = %d, want 0", got)
	}
}

// TestCostsMetaCollapsesAboveTenAccounts: only the Costs masthead collapses;
// formatAccountSummary (shared with the anomalies report) keeps naming.
func TestCostsMetaCollapsesAboveTenAccounts(t *testing.T) {
	accounts := make([]cost.AccountTarget, 11)
	for i := range accounts {
		accounts[i] = cost.AccountTarget{
			AccountID:   "1111111111" + string(rune('0'+i%10)) + "1",
			DisplayName: "Account " + string(rune('A'+i)),
		}
	}

	r := costsFixture()
	r.Accounts = accounts
	if s := costsMeta(r); s[0].Value != "11 accounts" {
		t.Errorf("costsMeta accounts = %q, want \"11 accounts\"", s[0].Value)
	}
	if s := formatAccountSummary(accounts); strings.Contains(s, "11 accounts") || !strings.Contains(s, "Account K") {
		t.Errorf("formatAccountSummary = %q, want every account named", s)
	}

	r.Accounts = accounts[:10]
	if s := costsMeta(r); s[0].Value != formatAccountSummary(accounts[:10]) {
		t.Errorf("costsMeta accounts = %q, want the joined names", s[0].Value)
	}
}
