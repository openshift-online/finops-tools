package shared

import (
	"bytes"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// ── fixtures ────────────────────────────────────────────────────────────────

// singlePanelReport is the shape every unscoped report has: one panel, two
// sections, no provenance. Sections carry no Partial, which renders a band
// with its heading and lede and no body (the shell is testable before the
// first module partial exists).
func singlePanelReport() Report {
	return Report{
		Org:         "Cloud Financial Operations",
		Title:       "AWS Spend — Costs",
		Slug:        "costs",
		Month:       "2026-07",
		Metric:      "Net amortized cost",
		GeneratedAt: "2026-08-01 00:00:00 UTC",
		Panels: []Panel{{
			Scope: Scope{ID: "all", Label: "All payers"},
			Sections: []Section{
				{ID: "s-summary", Title: "Summary indicators", Note: "Month over month"},
				{ID: "s-account", Title: "Cost by account", Lede: "Linked accounts ranked by spend."},
			},
		}},
		Footnotes: []string{"Net amortized cost, excluding credits."},
	}
}

// twoPanelReport exercises the scope axis: a tab strip, namespaced anchors and
// the shared-section footnote.
func twoPanelReport() Report {
	r := Report{
		Org:         "Cloud Financial Operations",
		Title:       "AWS Spend — Executive Summary",
		Slug:        "exec-summary",
		Month:       "2026-07",
		Metric:      "Net amortized cost",
		GeneratedAt: "2026-08-01 00:00:00 UTC",
		Provenance:  &Banner{Label: "Sample data", Text: "Sanitized run; figures are not production spend."},
		Shared: []Section{
			{ID: "s-fleet", Title: "Fleet composition"},
		},
		Panels: []Panel{
			{Scope: Scope{ID: "prod", Label: "Production"}, Sections: []Section{
				{ID: "s-account", Title: "Cost by account"},
			}},
			{Scope: Scope{ID: "stg", Label: "Staging"}, Sections: []Section{
				{ID: "s-account", Title: "Cost by account"},
			}},
		},
		Footnotes: []string{"Net amortized cost."},
	}
	return r
}

// ── helpers ─────────────────────────────────────────────────────────────────

func renderString(t *testing.T, r Report) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, r); err != nil {
		t.Fatalf("Render returned %v, want nil", err)
	}
	return buf.String()
}

// mustIndex returns the index of needle, failing the test when it is absent.
func mustIndex(t *testing.T, doc, needle string) int {
	t.Helper()
	i := strings.Index(doc, needle)
	if i < 0 {
		t.Fatalf("%q not found in the rendered document", needle)
	}
	return i
}

// region returns the substring of doc from the first occurrence of open up to
// the first occurrence of closing after it, both included. It fails the test
// when either marker is missing.
func region(t *testing.T, doc, open, closing string) string {
	t.Helper()
	start := mustIndex(t, doc, open)
	rest := doc[start:]
	end := strings.Index(rest, closing)
	if end < 0 {
		t.Fatalf("no %q after %q", closing, open)
	}
	return rest[:end+len(closing)]
}

// markup returns the document with the contents of <style> and <script>
// stripped, leaving the tags. An assertion about what the templates emitted
// has to look at markup alone: the behaviour layer necessarily names the very
// attributes and ids the markup carries — data-cap, role="tab", source-data —
// and a bare strings.Contains over the whole document would find the script's
// mention of a thing and call it the thing.
func markup(doc string) string {
	z := html.NewTokenizer(strings.NewReader(doc))
	var out strings.Builder
	var rawText bool
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out.String()
		case html.StartTagToken:
			tag, _ := z.TagName()
			rawText = bytes.Equal(tag, []byte("script")) || bytes.Equal(tag, []byte("style"))
		case html.EndTagToken:
			rawText = false
		case html.TextToken:
			if rawText {
				continue
			}
		}
		out.Write(z.Raw())
	}
}

var (
	hrefRE       = regexp.MustCompile(`href="([^"]*)"`)
	idAttrRE     = regexp.MustCompile(`\bid="([^"]*)"`)
	panelOpenRE  = regexp.MustCompile(`<div class="scope-panel"[^>]*>`)
	bandOpenRE   = regexp.MustCompile(`<section class="band" id="([^"]*)"`)
	tabButtonRE  = regexp.MustCompile(`<button[^>]*role="tab"[^>]*>`)
	scriptOpenRE = regexp.MustCompile(`<script[^>]*>`)
)

func captures(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// ── tests ───────────────────────────────────────────────────────────────────

// TestRenderDocumentShell covers the frame a reader's browser needs before it
// can decode a single minus sign: the doctype, an early charset, and the
// document order of R-5.4. It also checks that the contents rail is generated
// from the section list rather than hand-written.
func TestRenderDocumentShell(t *testing.T) {
	doc := renderString(t, singlePanelReport())

	if !strings.HasPrefix(strings.ToLower(doc), "<!doctype html>") {
		t.Errorf("document does not begin with <!doctype html>; begins %q", doc[:min(40, len(doc))])
	}

	head := doc
	if len(head) > 1024 {
		head = head[:1024]
	}
	if !strings.Contains(strings.ToLower(head), `charset="utf-8"`) {
		t.Error("no charset=\"utf-8\" in the first 1024 bytes (R-3.2)")
	}

	// R-5.4 document order. A single-scope report has no provenance banner and
	// no scope strip; both are asserted absent here and ordered in
	// TestDocumentOrderWithProvenanceAndScopes.
	order := []string{`class="masthead"`, `class="body"`, `<footer`}
	prev := -1
	for _, marker := range order {
		at := mustIndex(t, doc, marker)
		if at <= prev {
			t.Errorf("%s appears at %d, out of document order (R-5.4)", marker, at)
		}
		prev = at
	}
	for _, absent := range []string{`class="provenance"`, `class="scopes"`} {
		if strings.Contains(doc, absent) {
			t.Errorf("%s rendered for a single-scope report with no provenance", absent)
		}
	}

	// The contents rail carries one link per section, in section order.
	nav := region(t, doc, `<nav class="contents"`, `</nav>`)
	got := captures(hrefRE, nav)
	want := []string{"#s-summary", "#s-account"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("contents rail hrefs = %v, want %v", got, want)
	}
	if !strings.Contains(nav, "Summary indicators") || !strings.Contains(nav, "Cost by account") {
		t.Errorf("contents rail is missing a section title:\n%s", nav)
	}

	// The band for each section exists, with its heading, note and lede.
	if !strings.Contains(doc, `<section class="band" id="s-account"`) {
		t.Error("no band for s-account")
	}
	if !strings.Contains(doc, `<span class="hnote">Month over month</span>`) {
		t.Error("section Note is not rendered as .hnote")
	}
	if !strings.Contains(doc, `<p class="lede">Linked accounts ranked by spend.</p>`) {
		t.Error("section Lede is not rendered as .lede")
	}
	// A section with no Note or Lede emits neither element.
	summary := region(t, doc, `<section class="band" id="s-summary"`, `</section>`)
	if strings.Contains(summary, `class="lede"`) {
		t.Errorf("empty Lede rendered an element:\n%s", summary)
	}
}

// TestDocumentOrderWithProvenanceAndScopes checks the full five-step order of
// R-5.4 on a report that has every part.
func TestDocumentOrderWithProvenanceAndScopes(t *testing.T) {
	doc := renderString(t, twoPanelReport())

	order := []string{`class="masthead"`, `class="provenance"`, `class="scopes"`, `class="body"`, `<footer`}
	prev := -1
	for _, marker := range order {
		at := mustIndex(t, doc, marker)
		if at <= prev {
			t.Errorf("%s appears at %d, out of document order (R-5.4)", marker, at)
		}
		prev = at
	}
	// The footnotes precede the brand tag inside the footer (R-5.4).
	footer := region(t, doc, "<footer", "</footer>")
	if fn, brand := strings.Index(footer, `class="fn"`), strings.Index(footer, `class="brand"`); fn < 0 || brand < 0 || fn > brand {
		t.Errorf("footnotes do not precede the brand tag:\n%s", footer)
	}
}

// TestSingleScopeOmitsTabStrip covers R-2.8 and the tablist half of R-10.2.
func TestSingleScopeOmitsTabStrip(t *testing.T) {
	single := markup(renderString(t, singlePanelReport()))
	if n := strings.Count(single, `role="tablist"`); n != 0 {
		t.Errorf("single-scope report emitted %d tablists, want 0 (R-2.8)", n)
	}
	if n := strings.Count(single, `role="tab"`); n != 0 {
		t.Errorf("single-scope report emitted %d tabs, want 0 (R-2.8)", n)
	}

	multi := markup(renderString(t, twoPanelReport()))
	if n := strings.Count(multi, `role="tablist"`); n != 1 {
		t.Errorf("two-scope report emitted %d tablists, want 1 (R-10.2)", n)
	}
	tabs := tabButtonRE.FindAllString(multi, -1)
	if len(tabs) != 2 {
		t.Fatalf("two-scope report emitted %d tabs, want 2:\n%v", len(tabs), tabs)
	}
	for i, want := range []string{"panel-prod", "panel-stg"} {
		if !strings.Contains(tabs[i], `aria-controls="`+want+`"`) {
			t.Errorf("tab %d = %s, want aria-controls=%q (R-10.2)", i, tabs[i], want)
		}
		if !strings.Contains(multi, `id="`+want+`"`) {
			t.Errorf("tab %d points at %q, which is not an element id in the document", i, want)
		}
	}
	if !strings.Contains(tabs[0], `aria-selected="true"`) {
		t.Errorf("first tab is not selected: %s", tabs[0])
	}
	if !strings.Contains(tabs[1], `aria-selected="false"`) {
		t.Errorf("second tab is selected: %s", tabs[1])
	}
}

// TestValidateRejectsUnknownPartials covers the partial-name half of Validate
// (R-2.5): a name that is not in the parsed set is a reported error, and an
// empty name is valid.
func TestValidateRejectsUnknownPartials(t *testing.T) {
	bad := singlePanelReport()
	bad.Panels[0].Sections[0].Partial = "section_nope"
	err := Validate(bad)
	if err == nil {
		t.Fatal("Validate accepted an undefined partial (R-2.5)")
	}
	for _, want := range []string{"s-summary", "section_nope"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}

	// A shared section is checked too.
	badShared := twoPanelReport()
	badShared.Shared[0].Partial = "section_missing"
	if err := Validate(badShared); err == nil || !strings.Contains(err.Error(), "section_missing") {
		t.Errorf("Validate(shared with undefined partial) = %v, want an error naming the partial", err)
	}

	// An empty Partial is valid and renders no body.
	if err := Validate(singlePanelReport()); err != nil {
		t.Errorf("Validate(empty partials) = %v, want nil", err)
	}

	// A defined partial is accepted.
	ok := singlePanelReport()
	ok.Panels[0].Sections[0].Partial = "band"
	ok.Panels[0].Sections[0].VM = bandVM{Section: Section{ID: "s-inner", Title: "Inner"}, AnchorID: "s-inner"}
	if err := Validate(ok); err != nil {
		t.Errorf("Validate(defined partial) = %v, want nil", err)
	}
}

// TestPartialDispatchRendersTheNamedTemplate proves the section → partial
// dispatch actually executes the named template with the section's VM. It uses
// "band" as the partial because it is the only one defined at this task; the
// module tasks exercise their own.
func TestPartialDispatchRendersTheNamedTemplate(t *testing.T) {
	r := singlePanelReport()
	r.Panels[0].Sections[0].Partial = "band"
	r.Panels[0].Sections[0].VM = bandVM{Section: Section{ID: "s-inner", Title: "Inner heading"}, AnchorID: "s-inner"}

	doc := renderString(t, r)
	outer := region(t, doc, `<section class="band" id="s-summary"`, `</section>`)
	if !strings.Contains(outer, `id="s-inner"`) || !strings.Contains(outer, "Inner heading") {
		t.Errorf("partial output is not inside the band:\n%s", outer)
	}

	// Without a Partial the same band has no body beyond its header.
	plain := renderString(t, singlePanelReport())
	body := region(t, plain, `<section class="band" id="s-summary"`, `</section>`)
	if n := strings.Count(body, "<section"); n != 1 {
		t.Errorf("heading-only band contains %d sections, want 1:\n%s", n, body)
	}
	if strings.Contains(body, "<div") || strings.Contains(body, "<table") {
		t.Errorf("heading-only band rendered a body:\n%s", body)
	}
}

func TestRenderRejectsDuplicatePartialIDs(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []string
	}{
		{"partial collides with a panel", []string{"panel-stg"}},
		{"partial collides with its enclosing band", []string{"prod-s-account"}},
		{"partials in different scopes collide", []string{"s-inner", "s-inner"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := twoPanelReport()
			for i, id := range tc.ids {
				s := &r.Panels[i].Sections[0]
				s.Partial = "band"
				s.VM = bandVM{Section: Section{Title: "Inner heading"}, AnchorID: id}
			}
			var buf bytes.Buffer
			err := Render(&buf, r)
			if want := `duplicate generated id "` + tc.ids[0] + `"`; err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("Render error = %v, want %q", err, want)
			}
			if buf.Len() != 0 {
				t.Errorf("Render wrote %d bytes for a report with duplicate IDs, want 0", buf.Len())
			}
		})
	}
}

// TestEveryPartialHasATest enumerates the parsed template set. A template file
// added without a view model and a test shows up here as a failure rather than
// as an unrendered section.
func TestEveryPartialHasATest(t *testing.T) {
	want := []string{"band", "layout", "section_figure", "section_kpis", "section_table"}

	var got []string
	for _, tmpl := range templates.Templates() {
		if tmpl.Name() == "" || tmpl.Name() == rootTemplateName {
			continue
		}
		got = append(got, tmpl.Name())
	}
	sort.Strings(got)

	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsed templates = %v, want %v; a new template needs a VM and a test", got, want)
	}
	for _, name := range want {
		if templates.Lookup(name) == nil {
			t.Errorf("templates.Lookup(%q) = nil", name)
		}
	}
}

// TestExportButtonsAreOutsideTheTablist covers R-10.2: a control inside a
// tablist breaks it.
func TestExportButtonsAreOutsideTheTablist(t *testing.T) {
	doc := renderString(t, twoPanelReport())

	mact := region(t, doc, `<div class="mact">`, `</div>`)
	for _, id := range []string{`id="dl-csv"`, `id="dl-json"`} {
		if !strings.Contains(mact, id) {
			t.Errorf("%s is not inside .mact:\n%s", id, mact)
		}
	}

	// The scopes element contains tabs and nothing else.
	scopes := region(t, doc, `<div class="scopes"`, `</div>`)
	for _, forbidden := range []string{"mact", "dl-csv", "dl-json"} {
		if strings.Contains(scopes, forbidden) {
			t.Errorf("%q is inside the tablist (R-10.2):\n%s", forbidden, scopes)
		}
	}
	for _, button := range tabButtonRE.FindAllString(scopes, -1) {
		if !strings.Contains(button, `role="tab"`) {
			t.Errorf("non-tab control in the tablist: %s", button)
		}
	}
	if n, want := strings.Count(scopes, "<button"), 2; n != want {
		t.Errorf("tablist holds %d buttons, want %d (R-10.2)", n, want)
	}
	// .mact lives in the masthead, before the scope strip.
	if a, b := mustIndex(t, doc, `class="mact"`), mustIndex(t, doc, `class="scopes"`); a > b {
		t.Errorf(".mact at %d is after the scope strip at %d; it belongs in the masthead", a, b)
	}
}

// TestScopePanelsAreVisibleByDefault covers R-2.13: panels are rendered open
// and hidden by script, never the other way round.
func TestScopePanelsAreVisibleByDefault(t *testing.T) {
	doc := renderString(t, twoPanelReport())

	opens := panelOpenRE.FindAllString(doc, -1)
	if len(opens) != 2 {
		t.Fatalf("found %d scope panels, want 2: %v", len(opens), opens)
	}
	for _, open := range opens {
		if strings.Contains(open, "hidden") {
			t.Errorf("panel is hidden in the markup (R-2.13): %s", open)
		}
		if strings.Contains(open, "display:none") || strings.Contains(open, "display: none") {
			t.Errorf("panel is hidden by inline style (R-2.13): %s", open)
		}
	}

	// Each panel carries its own heading naming the scope.
	main := region(t, doc, "<main>", "</main>")
	parts := panelOpenRE.Split(main, -1)
	if len(parts) != 3 { // the text before the first panel, then one per panel
		t.Fatalf("splitting main on the panel tag gave %d parts, want 3", len(parts))
	}
	for i, label := range []string{"Production", "Staging"} {
		if !strings.Contains(parts[i+1], `<h2 class="scopehead">`+label+`</h2>`) {
			t.Errorf("panel %d has no scope heading for %q:\n%s", i, label, parts[i+1])
		}
	}
}

// TestSingleScopePanelCarriesNoScopeHeading is the other side of R-2.8: with
// no scope axis there is nothing to label, and a lone "All payers" heading
// above every section is noise.
func TestSingleScopePanelCarriesNoScopeHeading(t *testing.T) {
	doc := renderString(t, singlePanelReport())
	if strings.Contains(markup(doc), "scopehead") {
		t.Error("single-scope report emitted a scope heading")
	}
	if strings.Contains(doc, `role="tabpanel"`) {
		t.Error("single-scope report emitted a tabpanel with no tablist to control it")
	}
	if n := strings.Count(doc, `id="panel-all"`); n != 1 {
		t.Errorf("found %d panel-all elements, want 1", n)
	}
}

// TestSinglePanelScopeComesFromReportScope covers R-2.3: a single-panel
// report's scope is filled by the report builder from its actual targets
// (Report.Scope), overriding the panel's own scope; multi-panel reports
// ignore Report.Scope because the axis is the panels.
func TestSinglePanelScopeComesFromReportScope(t *testing.T) {
	r := singlePanelReport()
	r.Scope = Scope{ID: "acct", Label: "871234567890 (Prod payer)"}
	doc := renderString(t, r)
	if !strings.Contains(doc, `data-scope="acct"`) {
		t.Error("panel does not carry the Report.Scope ID")
	}
	if !strings.Contains(doc, `data-scope-label="871234567890 (Prod payer)"`) {
		t.Error("panel does not carry the Report.Scope label")
	}
	if strings.Contains(doc, "All payers") {
		t.Error("panel kept the panel's own scope label instead of Report.Scope")
	}
	if n := strings.Count(doc, `id="panel-acct"`); n != 1 {
		t.Errorf("found %d panel-acct elements, want 1", n)
	}

	// Multi-panel reports ignore Report.Scope: the axis is the panels.
	two := twoPanelReport()
	two.Scope = Scope{ID: "ignored", Label: "Ignored"}
	doc = renderString(t, two)
	if strings.Contains(doc, "ignored") || strings.Contains(doc, "Ignored") {
		t.Error("multi-panel report used Report.Scope, which only names a single-panel scope")
	}
}

// TestProvenanceMetaShowsReportingWindow covers the masthead provenance block:
// the term is "Reporting window" and the value is Report.Window, falling back
// to Month so a single-month report needs only Month.
func TestProvenanceMetaShowsReportingWindow(t *testing.T) {
	r := singlePanelReport()
	doc := renderString(t, r)
	if !strings.Contains(doc, "<dt>Reporting window</dt><dd>2026-07</dd>") {
		t.Error("single-month report does not show Month as the reporting window")
	}

	r.Window = "2026-08-01 – 2026-11-30"
	doc = renderString(t, r)
	if !strings.Contains(doc, "<dt>Reporting window</dt><dd>2026-08-01 – 2026-11-30</dd>") {
		t.Error("report does not show its multi-month reporting window")
	}
	if !strings.Contains(doc, `data-month="2026-07"`) {
		t.Error("data-month no longer carries Month for export filenames (R-7.11)")
	}
}

// TestProvenanceOmittedWhenNil covers R-8.6 and the "omit, never empty" rule.
func TestProvenanceOmittedWhenNil(t *testing.T) {
	r := singlePanelReport()
	// The stylesheet carries a .provenance rule, so the markup is what is
	// asserted, not the bare word.
	if doc := renderString(t, r); strings.Contains(doc, `class="provenance"`) {
		t.Error("provenance banner rendered for a production run")
	}

	r.Provenance = &Banner{Label: "Sample data", Text: "Sanitized run."}
	doc := renderString(t, r)
	banner := region(t, doc, `<div class="provenance">`, `</div>`)
	if !strings.Contains(banner, "<b>Sample data</b>") {
		t.Errorf("banner label is not in <b>:\n%s", banner)
	}
	if !strings.Contains(banner, "Sanitized run.") {
		t.Errorf("banner text is missing:\n%s", banner)
	}
}

// TestSharedSectionsRenderOnceAndAreFootnoted covers R-2.9 and R-8.7.
func TestSharedSectionsRenderOnceAndAreFootnoted(t *testing.T) {
	doc := renderString(t, twoPanelReport())

	if n := strings.Count(doc, `<section class="band" id="s-fleet"`); n != 1 {
		t.Errorf("shared section rendered %d times, want 1 (R-2.9)", n)
	}
	footer := region(t, doc, "<footer", "</footer>")
	if !strings.Contains(footer, "do not vary by scope") {
		t.Errorf("footnotes do not say which sections ignore the scope axis (R-8.7):\n%s", footer)
	}
	if !strings.Contains(footer, "Fleet composition") {
		t.Errorf("the scope-axis footnote does not name the shared section (R-8.7):\n%s", footer)
	}
	if !strings.Contains(footer, "Net amortized cost.") {
		t.Error("the report's own footnotes were dropped")
	}

	// The shared section is in the contents rail once, ahead of the scoped ones.
	nav := region(t, doc, `<nav class="contents"`, `</nav>`)
	if got, want := captures(hrefRE, nav), []string{"#s-fleet", "#prod-s-account", "#stg-s-account"}; !reflect.DeepEqual(got, want) {
		t.Errorf("contents rail hrefs = %v, want %v", got, want)
	}

	// With one panel there is no scope axis to be exempt from, so no footnote.
	single := singlePanelReport()
	single.Shared = []Section{{ID: "s-fleet", Title: "Fleet composition"}}
	if doc := renderString(t, single); strings.Contains(doc, "do not vary by scope") {
		t.Error("single-scope report emitted the scope-axis footnote")
	}
}

// TestSectionAnchorIDsAreUniqueAndReachable covers the carry-forward from Task
// 2's review: Validate checks section-ID uniqueness within a panel only, but
// every panel is in the document at once (R-2.13), so the shell namespaces
// anchors by scope when there is more than one.
func TestSectionAnchorIDsAreUniqueAndReachable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		r     Report
		bands []string
	}{
		{"single scope keeps bare ids", singlePanelReport(), []string{"s-summary", "s-account"}},
		{"two scopes namespace by scope", twoPanelReport(), []string{"s-fleet", "prod-s-account", "stg-s-account"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := renderString(t, tc.r)

			if got := captures(bandOpenRE, doc); !reflect.DeepEqual(got, tc.bands) {
				t.Errorf("band ids = %v, want %v", got, tc.bands)
			}

			// Every id in the document is unique.
			seen := map[string]int{}
			for _, id := range captures(idAttrRE, doc) {
				seen[id]++
			}
			for id, n := range seen {
				if n > 1 {
					t.Errorf("id %q appears %d times; duplicate ids break the rail, aria-controls and getElementById", id, n)
				}
			}

			// Every rail href resolves to an id in the document.
			nav := region(t, doc, `<nav class="contents"`, `</nav>`)
			for _, href := range captures(hrefRE, nav) {
				frag := strings.TrimPrefix(href, "#")
				if seen[frag] == 0 {
					t.Errorf("rail href %q has no target; the rail and the bands have drifted", href)
				}
			}
		})
	}
}

// TestSourceDataIsEscaped covers the decision that a service name the report
// does not control cannot break out of the data block.
func TestSourceDataIsEscaped(t *testing.T) {
	r := singlePanelReport()
	r.SourceJSON = `{"service":"</script><script>alert(1)</script>","note":"<!--<script>"}`
	doc := renderString(t, r)

	block := region(t, doc, `<script type="application/json" id="source-data">`, `</script>`)
	if !strings.Contains(block, `<\/script><script>alert(1)<\/script>`) {
		t.Errorf("source data is not escaped:\n%s", block)
	}
	// "<!--" opens the script-data-escaped state, where the element's own
	// closing tag stops ending it and the rest of the document is swallowed.
	if strings.Contains(block, "<!--") {
		t.Errorf("source data carries a live comment opener:\n%s", block)
	}
	if !strings.Contains(block, "<\\u0021--") {
		t.Errorf("the comment opener was not escaped:\n%s", block)
	}
	if n := strings.Count(doc, "</script>"); n != 2 {
		t.Errorf("document holds %d script end tags, want 2; the data block escaped out", n)
	}
	// Two script elements, counting only tags the data block did not carry as
	// text: the data block itself and the behaviour script.
	outside := strings.Replace(doc, block, `<script type="application/json" id="source-data"></script>`, 1)
	if n := len(scriptOpenRE.FindAllString(outside, -1)); n != 2 {
		t.Errorf("document holds %d script elements, want 2 (the data block and the behaviour script)", n)
	}

	// No source data, no element.
	if doc := markup(renderString(t, singlePanelReport())); strings.Contains(doc, "source-data") {
		t.Error("an empty SourceJSON rendered an empty data block")
	}
}

// TestRenderEmitsOneStyleAndOneScript covers R-1.1 and R-3.1 at the shell: the
// stylesheet is inlined once, nothing is linked, and the behaviour slot is one
// element whether or not Task 8 has filled it.
func TestRenderEmitsOneStyleAndOneScript(t *testing.T) {
	doc := renderString(t, singlePanelReport())

	if n := strings.Count(doc, "<style"); n != 1 {
		t.Errorf("document holds %d style elements, want 1 (R-1.1)", n)
	}
	if n := len(scriptOpenRE.FindAllString(doc, -1)); n != 1 {
		t.Errorf("document holds %d script elements, want 1 when there is no source data", n)
	}
	if strings.Contains(doc, "<link") || strings.Contains(doc, "http://") || strings.Contains(doc, "https://") {
		t.Error("document references something it would have to fetch at view time (R-3.5)")
	}
	if !strings.Contains(doc, "@font-face") {
		t.Error("the inline stylesheet is missing; <style> did not receive InlineCSS()")
	}
}

// TestRenderRejectsInvalidReport covers the contract that Render validates
// first and writes nothing when validation fails.
func TestRenderRejectsInvalidReport(t *testing.T) {
	r := singlePanelReport()
	r.Panels[0].Sections[0].Partial = "section_nope"

	var buf bytes.Buffer
	err := Render(&buf, r)
	if err == nil {
		t.Fatal("Render accepted a report with an undefined partial")
	}
	if !strings.Contains(err.Error(), "section_nope") {
		t.Errorf("error %q does not name the partial", err)
	}
	if buf.Len() != 0 {
		t.Errorf("Render wrote %d bytes for an invalid report, want 0", buf.Len())
	}

	// A report with no panels is rejected by the shape checks Task 2 wrote.
	buf.Reset()
	if err := Render(&buf, Report{}); err == nil || buf.Len() != 0 {
		t.Errorf("Render(empty report) = %v with %d bytes written, want an error and 0 bytes", err, buf.Len())
	}
}

// TestRenderEscapesReportText covers the fact that every string on a Report
// comes from data: a service or account name carrying markup must not become
// markup.
func TestRenderEscapesReportText(t *testing.T) {
	r := singlePanelReport()
	r.Panels[0].Sections[1].Title = `Cost by <script>alert(1)</script>`
	r.Footnotes = []string{`a & b <b>bold</b>`}

	doc := renderString(t, r)
	if strings.Contains(doc, "<script>alert(1)</script>") {
		t.Error("a section title injected live markup")
	}
	if !strings.Contains(doc, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("the section title was not escaped")
	}
	if !strings.Contains(doc, "a &amp; b &lt;b&gt;bold&lt;/b&gt;") {
		t.Error("a footnote was not escaped")
	}
}
