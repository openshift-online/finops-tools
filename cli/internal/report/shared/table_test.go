package shared

import (
	"html/template"
	"strconv"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

// ── fixtures and helpers ────────────────────────────────────────────────────

// tableReport returns a single-panel report whose only section renders tb
// through the section_table partial, so every assertion below runs against
// the real Render path rather than against a template executed in isolation.
func tableReport(tb Table) Report {
	r := singlePanelReport()
	r.Panels[0].Sections = []Section{{
		ID:      "s-account",
		Title:   "Cost by account",
		Partial: "section_table",
		VM:      tb,
	}}
	return r
}

func renderTable(t *testing.T, tb Table) string {
	t.Helper()
	return renderString(t, tableReport(tb))
}

// divBlock returns the raw markup of the first <div> whose opening tag starts
// with open, from that tag through its matching </div>, counting nested divs.
//
// The raw string is what the assertions need: parsing and re-serialising the
// document normalises a bare attribute (data-sort) into data-sort="", which
// would hide a change to the markup the exporter and the sort binder read.
func divBlock(t *testing.T, doc, open string) string {
	t.Helper()
	start := mustIndex(t, doc, open)
	depth := 0
	for i := start; i < len(doc); {
		switch {
		case strings.HasPrefix(doc[i:], "<div"):
			depth++
			i += len("<div")
		case strings.HasPrefix(doc[i:], "</div>"):
			depth--
			i += len("</div>")
			if depth == 0 {
				return doc[start:i]
			}
		default:
			i++
		}
	}
	t.Fatalf("no matching </div> for %q", open)
	return ""
}

func parseDoc(t *testing.T, doc string) *goquery.Document {
	t.Helper()
	d, err := goquery.NewDocumentFromReader(strings.NewReader(doc))
	if err != nil {
		t.Fatalf("parsing the rendered document: %v", err)
	}
	return d
}

// twoColTable is the smallest table that still has a key column and a numeric
// column, which is the shape most assertions need.
func twoColTable() Table {
	return Table{
		ID:   "t-account",
		Name: "cost-by-account",
		Cols: []Col{{Head: "Account"}, {Head: "Jul", Numeric: true}},
		Rows: []Row{{Cells: []Cell{Key("Production"), Num("$329,549")}}},
	}
}

// ── tests ───────────────────────────────────────────────────────────────────

// TestTableCellKinds covers every row of the modules.md § Cell kinds table
// this module owns. The assertions are on exact markup because the class
// names are an interface: the exporter strips .d and .rank, reads data-x, and
// treats td.n as the numeric branch (R-7.7, R-7.8).
func TestTableCellKinds(t *testing.T) {
	tests := []struct {
		name string
		cell Cell
		want string
	}{
		{
			name: "Key",
			cell: Key("Amazon EC2"),
			want: `<td class="k">Amazon EC2</td>`,
		},
		{
			name: "Key with gloss",
			cell: KeyGloss("871234567890", "Prod payer · App-SRE"),
			want: `<td class="k">871234567890<span class="d">Prod payer · App-SRE</span></td>`,
		},
		{
			name: "Numeric",
			cell: Num("$329,549"),
			want: `<td class="n">$329,549</td>`,
		},
		{
			name: "Quiet",
			cell: Quiet("App-SRE"),
			want: `<td class="q">App-SRE</td>`,
		},
		{
			name: "Ranked key",
			cell: Cell{Text: "Amazon EC2", Class: "k", Rank: "01"},
			want: `<td class="k"><span class="rank num">01</span>Amazon EC2</td>`,
		},
		{
			name: "Status chip",
			cell: Chip("Critical", "crit"),
			want: `<td><span class="chip chip-crit">Critical</span></td>`,
		},
		{
			// AmountCell: whole-dollar text, full-precision data-x, so the
			// client-side sort keys on 10.43 rather than the rounded "$10"
			// text (R-6.10, R-7.8).
			name: "Amount cell, full precision in data-x",
			cell: AmountCell(10.43),
			want: `<td class="n" data-x="10.43">$10</td>`,
		},
		{
			name: "Bar only, value in data-x",
			cell: Cell{Class: "n", DataX: "55.2", HTML: template.HTML(`<span class="sb"><i></i></span>`)},
			want: `<td class="n" data-x="55.2"><span class="sb"><i></i></span></td>`,
		},
		{
			// html/template encodes "+" as &#43; in a text node. The browser
			// decodes it before the exporter ever sees it, so the assertion is
			// on the encoded form the document actually carries.
			name: "Numeric with a tone",
			cell: Cell{Text: "+18.4%", Class: "n", Tone: "bad"},
			want: `<td class="n bad">&#43;18.4%</td>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := twoColTable()
			tb.Rows = []Row{{Cells: []Cell{tt.cell}}}
			doc := renderTable(t, tb)
			if !strings.Contains(doc, tt.want) {
				t.Errorf("cell markup missing %s\ngot table:\n%s", tt.want, divBlock(t, doc, `<div class="tw"`))
			}
			// Whatever the escaper did to the markup, the reader and the
			// exporter see the formatted figure back (R-1.2).
			if tt.cell.Text != "" {
				if got := parseDoc(t, doc).Find("table.t tbody td").First().Text(); !strings.Contains(got, tt.cell.Text) {
					t.Errorf("cell text decodes to %q, want it to contain %q", got, tt.cell.Text)
				}
			}
		})
	}
}

// TestChipKinds covers the chip allow-list: a known kind carries its modifier
// class, an unknown kind degrades to a plain, visibly unstyled chip rather
// than inventing a class the stylesheet does not define, and a hostile label
// is escaped rather than emitted as markup.
func TestChipKinds(t *testing.T) {
	for _, kind := range []string{"crit", "high", "med", "done", "open", "shut", "calc"} {
		t.Run(kind, func(t *testing.T) {
			tb := twoColTable()
			tb.Rows = []Row{{Cells: []Cell{Chip("Label", kind)}}}
			want := `<span class="chip chip-` + kind + `">Label</span>`
			if doc := renderTable(t, tb); !strings.Contains(doc, want) {
				t.Errorf("chip %q markup missing %s", kind, want)
			}
		})
	}

	t.Run("unknown kind", func(t *testing.T) {
		tb := twoColTable()
		tb.Rows = []Row{{Cells: []Cell{Chip("Label", "pink")}}}
		doc := renderTable(t, tb)
		if !strings.Contains(doc, `<span class="chip">Label</span>`) {
			t.Errorf("an unknown chip kind did not degrade to a plain chip:\n%s", divBlock(t, doc, `<div class="tw"`))
		}
		if strings.Contains(doc, "chip-pink") {
			t.Error(`an unknown chip kind emitted class "chip-pink", which no stylesheet defines`)
		}
	})

	t.Run("hostile label", func(t *testing.T) {
		tb := twoColTable()
		tb.Rows = []Row{{Cells: []Cell{Chip(`<script>alert(1)</script>`, "crit")}}}
		doc := renderTable(t, tb)
		block := divBlock(t, doc, `<div class="tw"`)
		if strings.Contains(block, "<script") {
			t.Errorf("a hostile chip label produced live markup:\n%s", block)
		}
		if !strings.Contains(block, "&lt;script&gt;") {
			t.Errorf("a hostile chip label was not escaped:\n%s", block)
		}
	})
}

// TestTableStructureOrder covers R-6.8: the caption is a sibling of the
// scroller, not a child of it, or a capped table scrolls its own note away.
//
// The assertions are structural rather than substring: a strings.Contains for
// both markers passes whatever their nesting, which is the mistake this test
// exists to catch.
func TestTableStructureOrder(t *testing.T) {
	tb := twoColTable()
	tb.Caption = "Share is of total net amortized cost."
	tb.RowCap = 12
	doc := renderTable(t, tb)
	d := parseDoc(t, doc)

	tw := d.Find("div.tw")
	if tw.Length() != 1 {
		t.Fatalf("found %d .tw elements, want 1", tw.Length())
	}

	// The scroller is a child of the frame; the caption and the strip are its
	// siblings, in that order.
	var kids []string
	tw.Children().Each(func(_ int, s *goquery.Selection) {
		cls, _ := s.Attr("class")
		kids = append(kids, cls)
	})
	want := []string{"ts", "tcap", "tact"}
	if len(kids) != len(want) {
		t.Fatalf(".tw children = %v, want %v", kids, want)
	}
	for i := range want {
		if kids[i] != want[i] {
			t.Errorf(".tw child %d = %q, want %q (full order %v)", i, kids[i], want[i], kids)
		}
	}

	// The table is inside the scroller and the caption is not.
	if n := d.Find("div.ts > table.t").Length(); n != 1 {
		t.Errorf("table.t is not a child of the scroller: found %d", n)
	}
	if n := d.Find("div.ts .tcap").Length(); n != 0 {
		t.Errorf("the caption is inside the scroller and will scroll away (R-6.8)")
	}
	if n := d.Find("div.ts .tact").Length(); n != 0 {
		t.Errorf("the action strip is inside the scroller and will scroll away")
	}

	// aria-describedby binds the table to the caption by id (R-6.8).
	capID, ok := d.Find("p.tcap").Attr("id")
	if !ok || capID == "" {
		t.Fatal("the caption has no id for aria-describedby to point at")
	}
	described, ok := d.Find("table.t").Attr("aria-describedby")
	if !ok {
		t.Fatal("table.t has no aria-describedby")
	}
	if described != capID {
		t.Errorf("aria-describedby = %q, caption id = %q", described, capID)
	}
	if got := strings.TrimSpace(d.Find("p.tcap").Text()); got != tb.Caption {
		t.Errorf("caption text = %q, want %q", got, tb.Caption)
	}

	// The frame carries the export stem and the cap for the script to read.
	if name, _ := tw.Attr("data-name"); name != "cost-by-account" {
		t.Errorf("data-name = %q, want %q (R-7.11)", name, "cost-by-account")
	}
	if cap, _ := tw.Attr("data-cap"); cap != "12" {
		t.Errorf("data-cap = %q, want %q", cap, "12")
	}
	if id, _ := tw.Attr("id"); id != "s-account-t-account" {
		t.Errorf("the frame id = %q, want s-account-t-account", id)
	}

	// The action strip is a measured count the script fills, never a Go-side
	// number that can disagree with the rows (R-6.14, R-8.1).
	rows := d.Find("div.tact span.rows")
	if rows.Length() != 1 {
		t.Fatalf("found %d .tact .rows spans, want 1", rows.Length())
	}
	if got := rows.Text(); got != "" {
		t.Errorf(".tact .rows = %q, want empty: the count is measured after filtering (R-6.14, R-8.1)", got)
	}

	// Copy and CSV, on every table (R-7.1).
	for _, act := range []string{"copy", "csv"} {
		if n := d.Find(`div.tact button[data-act="` + act + `"]`).Length(); n != 1 {
			t.Errorf(`found %d buttons with data-act=%q, want 1 (R-7.1)`, n, act)
		}
	}
}

// TestTableWithNoCaption checks that a table without a caption emits no .tcap
// and no dangling aria-describedby pointing at an element that is not there.
func TestTableWithNoCaption(t *testing.T) {
	doc := renderTable(t, twoColTable())
	block := divBlock(t, doc, `<div class="tw"`)
	if strings.Contains(block, "tcap") {
		t.Errorf("a table with no caption emitted a .tcap:\n%s", block)
	}
	if strings.Contains(block, "aria-describedby") {
		t.Errorf("a table with no caption emitted aria-describedby:\n%s", block)
	}
}

// TestSortableHeaders covers R-6.13 and R-10.3: sortable headers are keyboard
// reachable and expose their state, a NoSort column opts out, and a table with
// a rowspan — or Unsortable set — turns sorting off on every column.
func TestSortableHeaders(t *testing.T) {
	base := func() Table {
		return Table{
			ID: "t-sp",
			Cols: []Col{
				{Head: "Account"},
				{Head: "Jul", Numeric: true},
				{Head: "Note", NoSort: true},
			},
			Rows: []Row{{Cells: []Cell{Key("Production"), Num("$1"), Quiet("n/a")}}},
		}
	}

	t.Run("sortable and opted-out columns", func(t *testing.T) {
		doc := renderTable(t, base())
		for _, want := range []string{
			`<th data-sort tabindex="0" aria-sort="none">Account</th>`,
			`<th class="n" data-sort tabindex="0" aria-sort="none">Jul</th>`,
			`<th>Note</th>`,
		} {
			if !strings.Contains(doc, want) {
				t.Errorf("header markup missing %s\ngot:\n%s", want, region(t, doc, "<thead>", "</thead>"))
			}
		}
	})

	// Unsortable and a rowspan each have to clear data-sort from EVERY column,
	// so the assertion counts rather than samples: one surviving header fails.
	for _, tt := range []struct {
		name  string
		table Table
	}{
		{
			name: "Unsortable",
			table: func() Table {
				tb := base()
				tb.Unsortable = true
				return tb
			}(),
		},
		{
			name: "a rowspan in the body",
			table: func() Table {
				tb := base()
				tb.Rows = []Row{
					{Cells: []Cell{spanned(Key("Production"), 2), Num("$1"), Quiet("n/a")}},
					{Cells: []Cell{Num("$2"), Quiet("n/a")}},
				}
				return tb
			}(),
		},
	} {
		t.Run(tt.name+" disables sorting everywhere", func(t *testing.T) {
			doc := renderTable(t, tt.table)
			head := region(t, doc, "<thead>", "</thead>")
			if n := strings.Count(head, "data-sort"); n != 0 {
				t.Errorf("%d columns kept data-sort (R-6.13):\n%s", n, head)
			}
			if n := strings.Count(head, "aria-sort"); n != 0 {
				t.Errorf("%d columns kept aria-sort (R-6.13):\n%s", n, head)
			}
			if n := strings.Count(head, "tabindex"); n != 0 {
				t.Errorf("%d unsortable columns are still in the tab order (R-6.13):\n%s", n, head)
			}
			// The columns are still there; only their sortability is gone.
			if n := strings.Count(head, "</th>"); n != 3 {
				t.Errorf("found %d headers, want 3", n)
			}
		})
	}
}

// spanned returns c with a rowspan, so a test can build a spanned body row
// without restating the whole Cell literal.
func spanned(c Cell, rows int) Cell {
	c.RowSpan = rows
	return c
}

// TestNumericColumnsCarryTheNClass covers R-7.7: the exporter's numeric branch
// finds a cell by td.n, and the header is right-aligned by th.n.
func TestNumericColumnsCarryTheNClass(t *testing.T) {
	tb := Table{
		ID: "t-mc",
		Cols: []Col{
			{Head: "Cluster"},
			{Head: "Jul", Numeric: true},
			{Head: "Aug", Numeric: true},
		},
		Rows: []Row{
			{Cells: []Cell{Key("hs-mc-01"), Num("$1,000"), Num("$1,100")}},
		},
	}
	doc := renderTable(t, tb)

	head := region(t, doc, "<thead>", "</thead>")
	if n := strings.Count(head, `<th class="n"`); n != 2 {
		t.Errorf("%d headers carry class=\"n\", want 2:\n%s", n, head)
	}
	// The key column's header carries no class at all: the literal fails both
	// if the header is missing and if it was marked numeric.
	if !strings.Contains(head, `<th data-sort tabindex="0" aria-sort="none">Cluster</th>`) {
		t.Errorf("the key column header is missing or was marked numeric:\n%s", head)
	}

	body := region(t, doc, "<tbody>", "</tbody>")
	if n := strings.Count(body, `<td class="n">`); n != 2 {
		t.Errorf("%d cells carry class=\"n\", want 2:\n%s", n, body)
	}
}

// TestRowKinds covers the two row classes the sort binder keys on: tr.tot is
// pinned last and never sorted, tr.sub travels with the row above it.
func TestRowKinds(t *testing.T) {
	tb := twoColTable()
	tb.Rows = []Row{
		{Cells: []Cell{Key("Production"), Num("$1")}},
		{Kind: RowSub, Cells: []Cell{{ColSpan: 2, Text: "detail"}}},
		{Kind: RowSub, Cells: []Cell{{ColSpan: 2, Text: "more detail"}}},
		{Kind: RowTotal, Cells: []Cell{Key("Total"), Num("$2")}},
	}
	doc := parseDoc(t, renderTable(t, tb))
	rows := doc.Find("table.t tbody tr")
	if rows.Length() != 4 || !rows.Eq(1).Is(".sub") || !rows.Eq(2).Is(".sub") || !rows.Last().Is(".tot") {
		t.Fatalf("expected a main row, two detail rows, then a total; got %d rows", rows.Length())
	}
	if rows.First().Find(`button.twist[type="button"][aria-expanded="false"][aria-label][hidden]`).Length() != 1 || rows.Slice(1, 4).Find("button.twist").Length() != 0 {
		t.Error("only the parent row should have an initially hidden disclosure control")
	}
	if rows.Filter(".sub[hidden]").Length() != 0 || !strings.Contains(rows.Eq(2).Text(), "more detail") {
		t.Error("the detail rows must be present and readable without JavaScript")
	}
}

func TestRowSubRejectsParentWithoutCells(t *testing.T) {
	tb := twoColTable()
	tb.Rows = []Row{
		{Cells: []Cell{{Text: "Production", RowSpan: 2, ColSpan: 2}}},
		{Kind: RowNormal}, // all columns are covered by the preceding rowspan
		{Kind: RowSub, Cells: []Cell{{Text: "detail", ColSpan: 2}}},
	}
	for _, vm := range []struct {
		partial string
		value   any
	}{
		{"section_table", tb},
		{"section_figure", Figure{Table: &tb}},
	} {
		t.Run(vm.partial, func(t *testing.T) {
			r := tableReport(tb)
			s := &r.Panels[0].Sections[0]
			s.Partial, s.VM = vm.partial, vm.value
			if err := Validate(r); err == nil || !strings.Contains(err.Error(), `section "s-account": table row 3: RowSub requires a parent row with at least one cell`) {
				t.Fatalf("Validate = %v, want an error identifying the unreachable detail row", err)
			}
		})
	}
}

func TestDetailCellSpanCannotContinueIntoDataRow(t *testing.T) {
	tb := twoColTable()
	tb.Rows = []Row{
		{Cells: []Cell{Key("Production"), Num("$1")}},
		{Kind: RowSub, Cells: []Cell{spanned(Key("Detail"), 2), Num("$2")}},
		{Kind: RowSub, Cells: []Cell{Num("$3")}},
		{Cells: []Cell{Key("Staging"), Num("$4")}},
	}
	if err := Validate(tableReport(tb)); err != nil {
		t.Fatalf("span within the detail rows: %v", err)
	}
	tb.Rows[1].Cells[0].RowSpan = 3
	if err := Validate(tableReport(tb)); err == nil || !strings.Contains(err.Error(), "table row 2: a RowSub cell cannot span into a non-detail row") {
		t.Fatalf("Validate = %v, want an error identifying the span from detail into data", err)
	}
}

// TestEmptyTableRendersHeaderAndStrip covers Review Focus 1: a table with no
// rows is a real state, not a panic. The scroller carries neither a max-height
// nor a tabindex: both belong to the script, which sets them only when the
// table is genuinely capped (R-6.9, R-1.1).
func TestEmptyTableRendersHeaderAndStrip(t *testing.T) {
	tb := Table{
		ID:     "t-anomaly",
		Name:   "anomalies",
		RowCap: 10,
		Cols:   []Col{{Head: "Account"}, {Head: "Impact", Numeric: true}},
	}
	doc := renderTable(t, tb)
	block := divBlock(t, doc, `<div class="tw"`)

	if !strings.Contains(block, `<th data-sort tabindex="0" aria-sort="none">Account</th>`) {
		t.Errorf("an empty table dropped its header:\n%s", block)
	}
	if !strings.Contains(block, "<tbody></tbody>") {
		t.Errorf("an empty table did not emit an empty tbody:\n%s", block)
	}
	if !strings.Contains(block, `<div class="tact">`) {
		t.Errorf("an empty table dropped its action strip:\n%s", block)
	}
	// The scroller is bare: no max-height, no tabindex, no style. Both the
	// height and the focusability are the script's, set only once it has
	// measured a genuine cap (R-6.9, R-1.1). The literal is the assertion —
	// any attribute added to that element breaks the match.
	if !strings.Contains(block, `<div class="ts">`) {
		t.Errorf("the scroller is not a bare <div class=\"ts\">:\n%s", block)
	}
	if strings.Contains(block, "max-height") {
		t.Errorf("the scroller carries a max-height; the script measures and sets it (R-6.6):\n%s", block)
	}
}

// TestHostileCellTextIsEscaped covers Review Focus 3: account names and
// recommendation text are strings this report does not control. The CSV-side
// formula guard is Task 8; this is the markup side.
func TestHostileCellTextIsEscaped(t *testing.T) {
	hostile := `=HYPERLINK("http://x")&"<script>alert(1)</script>"`
	tb := twoColTable()
	tb.Rows = []Row{{Cells: []Cell{Key(hostile), Num("$1")}}}
	doc := renderTable(t, tb)
	block := divBlock(t, doc, `<div class="tw"`)

	if strings.Contains(block, "<script") {
		t.Errorf("hostile cell text produced a live script element:\n%s", block)
	}
	if !strings.Contains(block, "&lt;script&gt;") {
		t.Errorf("hostile cell text was not escaped:\n%s", block)
	}
	if !strings.Contains(block, "&amp;") {
		t.Errorf("the ampersand in hostile cell text was not escaped:\n%s", block)
	}

	// The reader still sees the name exactly as the data has it.
	d := parseDoc(t, doc)
	if got := d.Find("table.t td.k").Text(); got != hostile {
		t.Errorf("cell text = %q, want %q", got, hostile)
	}

	// A second executable <script> would be the loudest symptom of an escaping
	// hole, and the static checks are the gate that catches it.
	if v := StaticChecks([]byte(doc)); len(v) != 0 {
		t.Errorf("StaticChecks on a table with hostile text: %v", v)
	}
}

// TestRowCapIsNotTruncation covers R-7.13 and Review Focus 5. RowCap bounds
// the viewport; it never bounds the data. A 2,000-row table ships 2,000rows
// and scrolls ten at a time.
func TestRowCapIsNotTruncation(t *testing.T) {
	const total = 2000
	tb := twoColTable()
	tb.RowCap = 10
	tb.Rows = make([]Row, 0, total)
	for i := range total {
		tb.Rows = append(tb.Rows, Row{Cells: []Cell{
			Key("account-" + strconv.Itoa(i)),
			Num("$" + strconv.Itoa(i)),
		}})
	}

	doc := renderTable(t, tb)
	body := region(t, doc, "<tbody>", "</tbody>")

	if n := strings.Count(body, "<tr"); n != total {
		t.Errorf("tbody holds %d rows, want %d: RowCap must never slice Rows (R-7.13)", n, total)
	}

	// Count the rows a second way, through the parser, so a markup change that
	// fooled the substring count cannot pass.
	d := parseDoc(t, doc)
	if n := d.Find("table.t tbody tr").Length(); n != total {
		t.Errorf("parsed tbody holds %d rows, want %d (R-7.13)", n, total)
	}

	// Both ends are present: a head-slice and a tail-slice each drop one.
	for _, want := range []string{
		`<td class="k">account-0</td>`,
		`<td class="k">account-` + strconv.Itoa(total-1) + `</td>`,
		`<td class="k">account-` + strconv.Itoa(total/2) + `</td>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("row missing from the document: %s (R-7.13)", want)
		}
	}

	// The cap travelled to the client instead (R-6.6).
	if !strings.Contains(doc, `data-cap="10"`) {
		t.Errorf(`the frame does not carry data-cap="10" for the script to apply`)
	}
}

// TestRowCapZeroEmitsNoCap covers the "0 = never cap" half of R-6.6.
func TestRowCapZeroEmitsNoCap(t *testing.T) {
	doc := markup(renderTable(t, twoColTable()))
	if strings.Contains(doc, "data-cap") {
		t.Errorf("RowCap 0 still emitted data-cap:\n%s", divBlock(t, doc, `<div class="tw"`))
	}
}

// TestTableFilterBar covers the filter bar in modules.md § Controls: it sits
// above the frame, names itself for a screen reader (R-10.4), and leaves its
// counter empty for the script to measure (R-6.14, R-8.1).
func TestTableFilterBar(t *testing.T) {
	tb := twoColTable()
	tb.Filter = &Filter{Placeholder: "Filter account, category or owner…", Noun: "accounts"}
	doc := renderTable(t, tb)

	bar := divBlock(t, doc, `<div class="tbar"`)
	if !strings.Contains(bar, `type="search"`) {
		t.Errorf("the filter input is not a search input:\n%s", bar)
	}
	if !strings.Contains(bar, `placeholder="Filter account, category or owner…"`) {
		t.Errorf("the placeholder did not reach the input:\n%s", bar)
	}
	if !strings.Contains(bar, `aria-label="Filter accounts"`) {
		t.Errorf("the filter input has no accessible name (R-10.4):\n%s", bar)
	}
	if !strings.Contains(bar, `id="s-account-t-account-filter"`) {
		t.Errorf("the filter input ID is not section scoped:\n%s", bar)
	}
	if !strings.Contains(bar, `data-noun="accounts"`) {
		t.Errorf("the noun did not reach the markup, so the script cannot write \"3 of 12 accounts\":\n%s", bar)
	}
	if !strings.Contains(bar, `<span class="rc" id="s-account-t-account-count"></span>`) {
		t.Errorf("the filter counter is not empty; the count is measured (R-6.14, R-8.1):\n%s", bar)
	}

	// The bar is above the frame and outside it.
	iBar := mustIndex(t, doc, `<div class="tbar"`)
	iFrame := mustIndex(t, doc, `<div class="tw"`)
	if iBar > iFrame {
		t.Error("the filter bar renders below the table it filters")
	}
	if strings.Contains(divBlock(t, doc, `<div class="tw"`), "tbar") {
		t.Error("the filter bar is inside the frame and will be clipped by it")
	}

	// A table with no filter has no bar at all. The marker is the element, not
	// the class name: the vendored stylesheet names .tbar too.
	if plain := renderTable(t, twoColTable()); strings.Contains(plain, `<div class="tbar"`) {
		t.Error("a table with no Filter still emitted a filter bar")
	}
}

func TestRepeatedTablesKeepScopedReferences(t *testing.T) {
	r := twoPanelReport()
	tb := twoColTable()
	tb.ID = ""
	tb.Caption = "Account spend"
	tb.Filter = &Filter{Noun: "accounts"}
	for i := range r.Panels {
		s := &r.Panels[i].Sections[0]
		s.Partial, s.VM = "section_table", tb
	}
	doc := parseDoc(t, renderString(t, r))
	for _, scope := range []string{"prod", "stg"} {
		panel := doc.Find("#panel-" + scope)
		id, _ := panel.Find(".tw").Attr("id")
		filter, _ := panel.Find(".tbar").Attr("data-filter")
		described, _ := panel.Find("table").Attr("aria-describedby")
		caption, _ := panel.Find(".tcap").Attr("id")
		if id == "" || id != filter || caption == "" || caption != described {
			t.Errorf("scope %s has mismatched frame/filter IDs %q/%q or caption/description IDs %q/%q", scope, id, filter, caption, described)
		}
	}
}

// TestCellHTMLIgnoresText covers the Cell.HTML contract Task 9 depends on:
// pre-rendered inner markup wins, and Text is not emitted beside it.
func TestCellHTMLIgnoresText(t *testing.T) {
	tb := twoColTable()
	tb.Rows = []Row{{Cells: []Cell{Key("Production"), {
		Class: "n",
		Text:  "SHOULD-NOT-RENDER",
		HTML:  template.HTML(`<span class="sb"><i></i><em>6.7%</em></span>`),
	}}}}
	doc := renderTable(t, tb)
	block := divBlock(t, doc, `<div class="tw"`)

	if !strings.Contains(block, `<td class="n"><span class="sb"><i></i><em>6.7%</em></span></td>`) {
		t.Errorf("pre-rendered cell markup did not survive:\n%s", block)
	}
	if strings.Contains(block, "SHOULD-NOT-RENDER") {
		t.Errorf("Text rendered alongside HTML:\n%s", block)
	}
}

// TestCellSpans covers R-7.4's markup side: the exporter walks the table as a
// grid, which it can only do if the spans are in the document.
func TestCellSpans(t *testing.T) {
	tb := twoColTable()
	tb.Rows = []Row{
		{Cells: []Cell{{Text: "Prod", Class: "k", RowSpan: 2}, Num("$1")}},
		{Cells: []Cell{Num("$2")}},
		{Kind: RowSub, Cells: []Cell{{Text: "detail", ColSpan: 2}}},
	}
	doc := renderTable(t, tb)
	block := divBlock(t, doc, `<div class="tw"`)

	if !strings.Contains(block, `<td class="k" rowspan="2">Prod</td>`) {
		t.Errorf("rowspan is missing from the markup (R-7.4):\n%s", block)
	}
	if !strings.Contains(block, `<td colspan="2">detail</td>`) {
		t.Errorf("colspan is missing from the markup (R-7.4):\n%s", block)
	}
	// A span of 1 is the default and carries no attribute.
	tb.Rows = []Row{{Cells: []Cell{{Text: "Prod", Class: "k", RowSpan: 1, ColSpan: 1}}}}
	if block := divBlock(t, renderTable(t, tb), `<div class="tw"`); strings.Contains(block, "span=\"1\"") {
		t.Errorf("a span of 1 emitted an attribute:\n%s", block)
	}
}

// TestTableClassVariants covers the module-level variants: zebra, compact and
// a named variant such as heatgrid, all on table.t and nowhere else.
func TestTableClassVariants(t *testing.T) {
	tb := twoColTable()
	if doc := renderTable(t, tb); !strings.Contains(doc, `<table class="t"`) {
		t.Errorf("a plain table is not <table class=\"t\">:\n%s", divBlock(t, doc, `<div class="tw"`))
	}

	tb.Zebra, tb.Compact, tb.Class = true, true, "heatgrid"
	if doc := renderTable(t, tb); !strings.Contains(doc, `<table class="t zebra compact heatgrid"`) {
		t.Errorf("variant classes are wrong:\n%s", divBlock(t, doc, `<div class="tw"`))
	}
}

// TestTablePassesStaticChecks runs the R-1.1/R-4.1 gate over a table that uses
// every feature this module has, including pre-rendered Cell.HTML. The second
// half proves the gate is live: a raw colour arriving through Cell.HTML is
// caught rather than shipped.
func TestTablePassesStaticChecks(t *testing.T) {
	tb := Table{
		ID:      "t-account",
		Name:    "cost-by-account",
		Caption: "Share is of total net amortized cost.",
		RowCap:  12,
		Zebra:   true,
		Filter:  &Filter{Placeholder: "Filter accounts…", Noun: "accounts"},
		Cols:    []Col{{Head: "Account"}, {Head: "Jul", Numeric: true}, {Head: "State", NoSort: true}},
		Rows: []Row{
			{Cells: []Cell{KeyGloss("871234567890", "Prod payer"), Num("$329,549"), Chip("Critical", "crit")}},
			{Kind: RowTotal, Cells: []Cell{Key("Total"), Num("$329,549"), Quiet("")}},
		},
	}
	if v := StaticChecks([]byte(renderTable(t, tb))); len(v) != 0 {
		t.Errorf("StaticChecks on a full table: %v", v)
	}

	bad := twoColTable()
	bad.Rows = []Row{{Cells: []Cell{
		Key("Production"),
		{Class: "n", HTML: template.HTML(`<span class="sb"><i style="width:40px;background:#C94A28"></i></span>`)},
	}}}
	v := StaticChecks([]byte(renderTable(t, bad)))
	if len(v) == 0 {
		t.Fatal("a raw colour arriving through Cell.HTML passed the static checks (R-1.1, R-4.1)")
	}
	if !strings.Contains(strings.Join(v, " "), "R-1.1/R-4.1") {
		t.Errorf("the static checks fired, but not on the colour: %v", v)
	}
}
