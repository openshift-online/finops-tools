package shared

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"unicode"

	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
)

// Table is the view model for the section_table partial: the one table module
// every table on every report goes through (R-6.5).
//
// Two fields are easy to misread and are worth stating plainly:
//
//   - RowCap is a row COUNT bounding the viewport, not a truncation. Every row
//     the query returned is in Rows, in the document, in the sort, reachable by
//     the filter and present in the export. The cap travels to the client as
//     data-cap and the script measures where row N+1 starts and cuts there
//     (R-6.6, R-7.13). Nothing in this file slices Rows.
//   - Unsortable is a table-level override, not a per-column hint. A table with
//     a rowspan in its body sets it implicitly, because sorting shreds a spanned
//     layout (R-6.13).
type Table struct {
	ID         string // optional suffix for the frame's section-scoped element ID
	Cols       []Col
	Rows       []Row
	Caption    string // rendered below the table, bound by aria-describedby (R-6.8)
	Name       string // export filename stem, e.g. "cost-by-account" (R-7.11)
	RowCap     int    // rows shown before the viewport scrolls; 0 = never cap (R-6.6)
	Zebra      bool
	Compact    bool
	Unsortable bool   // disables sorting on every column (R-6.13)
	Class      string // module-level variants only, e.g. "heatgrid"
	Filter     *Filter
}

// Filter is the search box above a table. The counter it renders is left empty:
// the count is measured after filtering, by the same function the action strip
// uses, so the two cannot drift (R-6.14, R-8.1).
type Filter struct{ Placeholder, Noun string }

// Col is one column heading.
//
// The field is NoSort rather than Sortable because sortable is the default and
// a Go zero value is false: inverting it makes the zero value correct, so a
// column literal that says nothing about sorting is sortable.
type Col struct {
	Head    string
	Numeric bool // right-align, mono, tabular-nums
	NoSort  bool // per-column opt-out; Table.Unsortable overrides every column
}

// RowKind selects the row class the sort binder keys on.
type RowKind int

const (
	RowNormal RowKind = iota
	RowTotal          // tr.tot — pinned last, never sorted
	RowSub            // tr.sub — follows a non-detail row with a cell for its disclosure button
)

// Row is one body row.
type Row struct {
	Kind  RowKind
	Cells []Cell
}

// Cell is one body cell. Text is already formatted (R-1.2): nothing in this
// package formats a number for display, and the AmountCell helper is the one
// formatting exception — it exists to keep display text and the DataX sort
// and export value from drifting apart.
//
// HTML carries pre-rendered inner markup for the cell kinds Task 9 draws
// (share bar, bar-only, sparkline, heat cell) and is emitted unescaped, so it
// is the one field a report can use to inject markup the module did not build.
// It is for the drawing helpers in this package, not for report code, and the
// gate is StaticChecks: a raw colour or a second <style> arriving this way
// fails the render test of whichever report introduced it (R-1.1, R-4.1).
type Cell struct {
	Text    string        // already formatted (R-1.2)
	Class   string        // "k" | "n" | "q" | "c" | ""
	Gloss   string        // rendered as <span class="d">, stripped from exports (R-7.8)
	Rank    string        // rendered as <span class="rank num">, stripped from exports (R-7.8)
	DataX   string        // raw decimal value (exponent notation allowed) for a drawn cell (R-7.8)
	Tone    string        // "bad" | "good" | "" — the result of Tone(direction, polarity)
	HTML    template.HTML // pre-rendered inner markup; Text is ignored when set
	RowSpan int           // counts all rows, including RowSub; a detail cell cannot span into a data row
	ColSpan int
}

// Key is the name column of a row.
func Key(text string) Cell { return Cell{Text: text, Class: "k"} }

// KeyGloss is a key with an editorial sub-line. The gloss is a gloss, not data:
// it renders as .d and the exporter strips it (R-7.8).
func KeyGloss(text, gloss string) Cell { return Cell{Text: text, Class: "k", Gloss: gloss} }

// Num is a numeric cell: right-aligned, mono, tabular-nums, and the class the
// exporter's numeric branch looks for (R-7.7).
func Num(text string) Cell { return Cell{Text: text, Class: "n"} }

// AmountCell is a numeric cell for a dollar amount: the display text is
// whole-dollar (sfmt.Amount, formatting.md § 4) while the sort and export
// value is the full-precision decimal carried in DataX, so a client-side
// re-sort distinguishes 10.43 from 10.09 instead of tying both at $10
// (R-6.10, R-7.8). The raw decimal is what the exporter reads; the data-x
// path bypasses text parsing entirely.
func AmountCell(v float64) Cell {
	return Cell{
		Text:  sfmt.Amount(v),
		Class: "n",
		DataX: strconv.FormatFloat(v, 'f', -1, 64),
	}
}

// Quiet is a secondary value, set in muted ink.
func Quiet(text string) Cell { return Cell{Text: text, Class: "q"} }

// chipKinds is the full set of chip modifiers the stylesheet defines. A kind
// outside it renders as a plain .chip: an unstyled chip is a visible defect,
// where inventing a class name would be an invisible one.
var chipKinds = map[string]bool{
	"crit": true, "high": true, "med": true,
	"done": true, "open": true, "shut": true, "calc": true,
}

// Chip is a status cell. State is carried by the chip's text, never by its
// colour alone (R-10.7).
//
// The markup is built here rather than in the template because a chip has no
// field of its own on Cell; the label is escaped on the way in, so a hostile
// account or recommendation string cannot become markup.
func Chip(label, kind string) Cell {
	class := "chip"
	if chipKinds[kind] {
		class += " chip-" + kind
	}
	return Cell{
		//nolint:gosec // class is from the allow-list above; label is escaped here
		HTML: template.HTML(`<span class="` + class + `">` + template.HTMLEscapeString(label) + `</span>`),
	}
}

// ── view model ──────────────────────────────────────────────────────────────

// tableVM is what section_table.html executes against. Every presentation
// decision — the class list, the caption id, whether a column is sortable — is
// made here so the template neither computes nor branches on anything it
// cannot see.
type tableVM struct {
	ID        string
	Name      string
	Cap       int
	Class     string // the full class attribute for <table>
	Caption   string
	CaptionID string
	Cols      []colVM
	Rows      []rowVM
	Filter    *filterVM
}

type colVM struct {
	Head     string
	Class    string // "n" or ""
	Sortable bool
}

type rowVM struct {
	Class string // "tot" | "sub" | ""
	Cells []cellVM
}

type cellVM struct {
	Class      string // the kind class and the tone, already joined
	DataX      string
	Rank       string
	Gloss      string
	Text       string
	HTML       template.HTML
	RowSpan    int // 0 and 1 both mean "no attribute"
	ColSpan    int
	Disclosure bool
}

// HasHTML reports whether the cell carries pre-rendered markup, in which case
// Text is not emitted.
func (c cellVM) HasHTML() bool { return c.HTML != "" }

type filterVM struct {
	TableID     string
	InputID     string
	CountID     string
	Placeholder string
	Noun        string
	AriaLabel   string
}

// ViewModel converts a Table into the shape the partial renders.
func (t Table) ViewModel(anchorID string) tableVM {
	// R-6.13 is enforced structurally, not by trusting the caller to set the
	// flag: a spanned body disables sorting whether or not Unsortable is set.
	unsortable := t.Unsortable || hasRowSpan(t.Rows)
	suffix := slugID(t.ID)
	if suffix == "" {
		suffix = "table"
	}

	vm := tableVM{
		ID:      anchorID + "-" + suffix,
		Name:    t.Name,
		Cap:     t.RowCap,
		Class:   tableClass(t),
		Caption: t.Caption,
	}
	if t.Caption != "" {
		vm.CaptionID = vm.ID + "-cap"
	}

	vm.Cols = make([]colVM, len(t.Cols))
	for i, c := range t.Cols {
		col := colVM{Head: c.Head, Sortable: !unsortable && !c.NoSort}
		if c.Numeric {
			col.Class = "n"
		}
		vm.Cols[i] = col
	}

	// Every row, always: this loop has no bound other than len(t.Rows), and
	// RowCap is not consulted here or anywhere else in this file (R-7.13).
	vm.Rows = make([]rowVM, len(t.Rows))
	for i, r := range t.Rows {
		row := rowVM{Class: rowClass(r.Kind), Cells: make([]cellVM, len(r.Cells))}
		for j, c := range r.Cells {
			row.Cells[j] = cellVM{
				Class:   cellClass(c),
				DataX:   c.DataX,
				Rank:    c.Rank,
				Gloss:   c.Gloss,
				Text:    c.Text,
				HTML:    c.HTML,
				RowSpan: spanAttr(c.RowSpan),
				ColSpan: spanAttr(c.ColSpan),
			}
		}
		if len(row.Cells) > 0 && r.Kind != RowSub && i+1 < len(t.Rows) && t.Rows[i+1].Kind == RowSub {
			row.Cells[0].Disclosure = true
		}
		vm.Rows[i] = row
	}

	if t.Filter != nil {
		vm.Filter = newFilterVM(vm.ID, *t.Filter)
	}
	return vm
}

func validateTableRows(rows []Row) error {
	parentHasCells := false
	detailSpanEnd, detailSpanRow := 0, 0
	for i, row := range rows {
		if row.Kind != RowSub {
			if i < detailSpanEnd {
				return fmt.Errorf("table row %d: a RowSub cell cannot span into a non-detail row", detailSpanRow+1)
			}
			parentHasCells = len(row.Cells) > 0
			continue
		}
		if !parentHasCells {
			return fmt.Errorf("table row %d: RowSub requires a parent row with at least one cell", i+1)
		}
		for _, cell := range row.Cells {
			if cell.RowSpan > 1 {
				end := i + min(cell.RowSpan, len(rows)-i)
				if end > detailSpanEnd {
					detailSpanEnd, detailSpanRow = end, i
				}
			}
		}
	}
	return nil
}

// hasRowSpan reports whether any body cell spans rows (R-6.13).
func hasRowSpan(rows []Row) bool {
	for _, r := range rows {
		for _, c := range r.Cells {
			if c.RowSpan > 1 {
				return true
			}
		}
	}
	return false
}

// tableClass builds the class attribute for <table>: the module class first,
// then the variants, in a fixed order so two identical tables render
// byte-identically (R-3.6).
func tableClass(t Table) string {
	class := "t"
	if t.Zebra {
		class += " zebra"
	}
	if t.Compact {
		class += " compact"
	}
	if t.Class != "" {
		class += " " + t.Class
	}
	return class
}

// rowClass maps a RowKind to its class.
func rowClass(k RowKind) string {
	switch k {
	case RowTotal:
		return "tot"
	case RowSub:
		return "sub"
	case RowNormal:
		return ""
	}
	return ""
}

// cellClass joins the kind class and the tone. Tone is the result of
// Tone(direction, polarity) and says worse or better and nothing else (R-4.2a).
func cellClass(c Cell) string {
	switch {
	case c.Class != "" && c.Tone != "":
		return c.Class + " " + c.Tone
	case c.Class != "":
		return c.Class
	default:
		return c.Tone
	}
}

// spanAttr normalises a span: 0 and 1 both mean "no attribute", because
// rowspan="1" is the default and only adds noise to the export walk.
func spanAttr(n int) int {
	if n > 1 {
		return n
	}
	return 0
}

func newFilterVM(tableID string, f Filter) *filterVM {
	label := "Filter rows"
	if f.Noun != "" {
		label = "Filter " + f.Noun
	}
	return &filterVM{
		TableID:     tableID,
		InputID:     tableID + "-filter",
		CountID:     tableID + "-count",
		Placeholder: f.Placeholder,
		Noun:        f.Noun,
		AriaLabel:   label,
	}
}

// slugID reduces a string to characters that are safe in an HTML id and in a
// querySelector: lowercase letters, digits and single hyphens.
func slugID(s string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
			hyphen = false
		case b.Len() > 0 && !hyphen:
			b.WriteRune('-')
			hyphen = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
