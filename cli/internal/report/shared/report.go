package shared

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode"
)

// Comparison carries a delta and its formatted representation. Direction is
// derived from Delta alone, never passed separately, so the sign in Value
// cannot fall out of step with Direction() (see modules.md "KPI row").
type Comparison struct {
	Delta float64 // the raw change; the single source of the sign
	Value string  // formatted from Delta at construction, never set separately
}

// NewComparison creates a Comparison from a delta and a formatter.
// The formatter is called once at construction; Value is never formatted again.
func NewComparison(delta float64, f func(float64) string) Comparison {
	return Comparison{Delta: delta, Value: f(delta)}
}

// Direction returns the sign of the delta: +1, -1, or 0.
// It is a method so it cannot fall out of step with Delta.
func (c Comparison) Direction() int {
	switch {
	case c.Delta > 0:
		return 1
	case c.Delta < 0:
		return -1
	}
	return 0
}

// Scope identifies one panel in a scoped report (R-2.3).
type Scope struct {
	ID    string // "all", "prod", "stg", "int"
	Label string // "All payers", "Production · payer-prod"
}

// MetaPair is one term-value pair in the report metadata block.
type MetaPair struct {
	Term  string
	Value string
}

// Banner is a coloured run-level notice (provenance, warning).
type Banner struct {
	Label string
	Text  string
}

// Section is one band of the report: a heading, an optional lede, and a
// partial fed by a typed view model (R-2.2).
type Section struct {
	ID      string // stable anchor id, e.g. "s-account"
	Title   string
	Note    string // right-aligned header note; basis and ordering, never a count (R-8.1)
	Lede    string
	Partial string // "section_kpis" | "section_table" | "section_figure"
	VM      any    // a concrete struct, never a map (R-2.6); nil if the section has no view model
}

// Panel is one scope's worth of sections, materialised (R-2.3).
// A report with no scope axis emits exactly one Panel with Scope{ID: "all"}
// and the shell then omits the tab strip entirely (R-2.8).
type Panel struct {
	Scope    Scope
	Sections []Section
}

// Report is the top-level view model for the HTML render layer.
type Report struct {
	Org    string // "Cloud Financial Operations"
	Title  string
	Slug   string // export filename stem, e.g. "costs" (R-7.11)
	Month  string // "2026-07", for export filenames (R-7.11)
	Metric string // measurement basis, e.g. "Net amortized cost"
	// Window is the provenance metadata's reporting window: an inclusive
	// "YYYY-MM-DD – YYYY-MM-DD" span for a multi-month report, or a single
	// "YYYY-MM" month. Empty falls back to Month, so a single-month report
	// needs to set only Month. Month stays authoritative for export
	// filenames (R-7.11) and the shell's data-month attribute.
	Window      string
	GeneratedAt string // formatted UTC run time
	Meta        []MetaPair
	Provenance  *Banner   // nil for a production run; omitted entirely, never empty
	Shared      []Section // sections that do not vary by scope (R-2.9)
	Panels      []Panel
	// Scope is the single-panel scope, filled by the report builder from
	// its actual targets (R-2.3). A one-panel report renders under this
	// scope rather than a hardcoded one, so a costs report can say "All
	// accounts (3 payers)" or name the single account it fetched. A report
	// with a scope axis (more than one panel) ignores it.
	Scope      Scope
	Footnotes  []string
	SourceJSON string // the core struct marshalled once, for the JSON export (R-7.3)
}

// scopedPanels returns the panels a render actually draws. A single-panel
// report takes its scope from Report.Scope — set by the builder from the
// actual targets — falling back to the panel's own scope when the report
// did not set one, and defaulting the ID to "all" so the shell's reserved
// panel id and the single-panel anchors keep their shape (R-2.3).
//
// The default fires only when Report.Scope is set: a builder that left
// Report.Scope AND the panel's scope empty must fail Validate's empty-ID
// check rather than be silently repaired, or the render layer never sees
// the mistake.
func (r Report) scopedPanels() []Panel {
	panels := append([]Panel(nil), r.Panels...)
	if len(panels) == 1 && (strings.TrimSpace(r.Scope.ID) != "" || strings.TrimSpace(r.Scope.Label) != "") {
		s := r.Scope
		if s.ID == "" {
			s.ID = "all"
		}
		panels[0].Scope = s
	}
	return panels
}

func (r Report) provenanceMeta() [3]MetaPair {
	window := strings.TrimSpace(r.Window)
	if window == "" {
		window = r.Month
	}
	return [3]MetaPair{
		{Term: "Reporting window", Value: window},
		{Term: "Metric", Value: r.Metric},
		{Term: "Generated", Value: r.GeneratedAt},
	}
}

// Validate reports every structural violation it can see, as a joined error:
// the shape of the panels, scopes and sections, and the existence of every
// partial a section names, including the contracts for tables and charts.
func Validate(r Report) error {
	var errs []error

	for _, f := range []struct{ name, value string }{
		{"Title", r.Title}, {"Slug", r.Slug}, {"Month", r.Month},
		{"Metric", r.Metric}, {"GeneratedAt", r.GeneratedAt},
	} {
		if strings.TrimSpace(f.value) == "" {
			errs = append(errs, fmt.Errorf("report %s is empty (R-7.12)", f.name))
		}
	}
	derivedMeta := r.provenanceMeta()
	for _, p := range r.Meta {
		for _, derived := range derivedMeta {
			if strings.EqualFold(strings.TrimSpace(p.Term), derived.Term) {
				errs = append(errs, fmt.Errorf("report Meta restates %q (R-7.12)", derived.Term))
			}
		}
	}

	// A report must have at least one panel (R-2.8).
	if len(r.Panels) == 0 {
		errs = append(errs, errors.New("report has zero panels"))
	}

	// Validate the panels the render will actually draw: a single-panel
	// report takes its scope from Report.Scope (see scopedPanels), so a
	// report that sets only Report.Scope and leaves the panel's scope
	// empty must still pass the scope checks rather than fail on an ID
	// the render never uses.
	panels := r.scopedPanels()

	// Check all panels (scoped sections + shared sections).
	// Copy r.Shared to avoid slice aliasing.
	allSections := append([]Section{}, r.Shared...)
	for _, panel := range panels {
		allSections = append(allSections, panel.Sections...)
	}

	// A scope ID is structural: the shell interpolates it into the panel
	// element id ("panel-<scope>") and, when there is more than one panel,
	// into every section anchor ("<scope>-<section>"). An id that is empty,
	// repeated or carrying whitespace produces the duplicate and unreachable
	// anchors the namespacing rule exists to prevent (R-2.3, R-10.2).
	seenScopes := make(map[string]bool)
	for pi, panel := range panels {
		switch id := panel.Scope.ID; {
		case id == "":
			errs = append(errs, fmt.Errorf("panel %d scope %q has empty ID", pi, panel.Scope.Label))
		case strings.ContainsFunc(id, unicode.IsSpace):
			errs = append(errs, fmt.Errorf("panel %d scope ID %q contains whitespace", pi, id))
		case seenScopes[id]:
			errs = append(errs, fmt.Errorf("panel %d has duplicate scope ID %q", pi, id))
		}
		seenScopes[panel.Scope.ID] = true
	}

	// Track IDs within each panel to detect duplicates.
	for pi, panel := range panels {
		seen := make(map[string]bool)
		for _, s := range panel.Sections {
			if s.ID == "" {
				errs = append(errs, fmt.Errorf("panel %d section %q has empty ID", pi, s.Title))
			}
			if seen[s.ID] {
				errs = append(errs, fmt.Errorf("panel %d has duplicate section ID %q", pi, s.ID))
			}
			seen[s.ID] = true
		}
	}

	// Check shared sections for empty IDs and duplicates.
	seen := make(map[string]bool)
	for _, s := range r.Shared {
		if s.ID == "" {
			errs = append(errs, fmt.Errorf("shared section %q has empty ID", s.Title))
		}
		if seen[s.ID] {
			errs = append(errs, fmt.Errorf("shared section has duplicate ID %q", s.ID))
		}
		seen[s.ID] = true
	}

	// Every id the shell writes must be unique document-wide (R-2.3, R-10.2).
	// The per-group checks above cannot see across groups: a shared section
	// and a single-scope panel section can share an id, scope-prefixed
	// anchors can collide ("prod" + "s-account" vs "prod-s" + "account"), and
	// a generated anchor can match an id the shell reserves for itself
	// ("source-data", "panel-all"). Collect the complete set the render will
	// emit directly — under the same conditions layout.html emits it. Render
	// also checks the buffered markup for IDs emitted by partial templates.
	multi := len(panels) > 1
	ids := make(map[string]string) // generated id -> first place it comes from
	addID := func(id, where string) {
		if id == "" {
			return // empty ids are reported by the checks above
		}
		if prev, dup := ids[id]; dup {
			errs = append(errs, fmt.Errorf("duplicate generated id %q: %s and %s both produce it", id, prev, where))
			return
		}
		ids[id] = where
	}

	// Ids the shell reserves for its own elements, on the terms layout.html
	// renders them: the masthead buttons always, the source-data island only
	// when there is data, the tab strip only when there is a scope axis.
	addID("dl-csv", "the CSV export button")
	addID("dl-json", "the JSON export button")
	if r.SourceJSON != "" {
		addID("source-data", "the source-data island")
	}
	if multi {
		addID("scopes", "the scope tab strip")
	}

	for _, s := range r.Shared {
		addID(s.ID, fmt.Sprintf("shared section %q", s.ID))
	}
	for _, p := range panels {
		if p.Scope.ID == "" {
			continue // already reported above
		}
		addID("panel-"+p.Scope.ID, fmt.Sprintf("the panel for scope %q", p.Scope.ID))
		if multi {
			addID("tab-"+p.Scope.ID, fmt.Sprintf("the tab for scope %q", p.Scope.ID))
		}
		for _, s := range p.Sections {
			addID(sectionAnchorID(p.Scope.ID, s.ID, multi), fmt.Sprintf("section %q in scope %q", s.ID, p.Scope.ID))
		}
	}

	// Check all sections for non-struct VMs (R-2.6). A nil VM is allowed
	// (not every section has a view model), but a non-nil VM must be a
	// concrete struct — never a map, scalar, slice, or pointer. A Partial
	// must name a template in the parsed set (R-2.5).
	for _, s := range allSections {
		if s.VM != nil && reflect.ValueOf(s.VM).Kind() != reflect.Struct {
			errs = append(errs, fmt.Errorf("section %q VM must be a struct, got %s (R-2.6)", s.ID, reflect.ValueOf(s.VM).Kind()))
		}
		// A Partial must name a template in the parsed set (R-2.5). The set
		// is asked directly, so there is no registry to keep in step with it.
		// An empty Partial is valid: the band renders its heading and lede
		// and no body.
		if s.Partial != "" && templates.Lookup(s.Partial) == nil {
			errs = append(errs, fmt.Errorf("section %q names undefined partial %q (R-2.5)", s.ID, s.Partial))
		}
		var rows []Row
		switch vm := s.VM.(type) {
		case Table:
			rows = vm.Rows
		case Figure:
			if vm.Table == nil {
				errs = append(errs, fmt.Errorf("section %q Figure has nil Table (R-6.17)", s.ID))
			} else {
				rows = vm.Table.Rows
			}
			if vm.Chart != nil {
				if err := ValidateLineChart(*vm.Chart); err != nil {
					errs = append(errs, fmt.Errorf("section %q: %w", s.ID, err))
				}
			}
		}
		if err := validateTableRows(rows); err != nil {
			errs = append(errs, fmt.Errorf("section %q: %w", s.ID, err))
		}
	}

	return errors.Join(errs...)
}
