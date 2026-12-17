package shared

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// reportJS reads the behaviour layer off disk. The tests below assert over the
// source text rather than over InlineJS() where the point is a property of the
// file (the glyph pair, the absence of a render path), so a failure names the
// line a reader can go and fix.
func reportJS(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("assets/report.js")
	if err != nil {
		t.Fatalf("read assets/report.js: %v", err)
	}
	return string(b)
}

func TestInlineJSIsEmbedded(t *testing.T) {
	js := string(InlineJS())
	if js == "" {
		t.Fatal("InlineJS() is empty; the go:embed directive does not name assets/report.js")
	}
	if !strings.Contains(js, "function numOf") {
		t.Error("InlineJS() does not contain function numOf; it is not the behaviour layer")
	}
	if js != reportJS(t) {
		t.Error("InlineJS() is not assets/report.js byte for byte")
	}
}

// TestNodeTestFileIsNotEmbedded is the other half of naming the embedded files
// one by one: widening the directive to assets/* would ship the test file in
// every binary a customer runs.
func TestNodeTestFileIsNotEmbedded(t *testing.T) {
	if _, err := assetFS.ReadFile("assets/report.test.js"); err == nil {
		t.Error("assets/report.test.js is embedded; the go:embed directive was widened to a glob")
	}
}

// TestSortGlyphsMatchTheParser is what keeps the indicator and the parser one
// thing (formatting.md § 7). The indicator writes U+25B4 and U+25BE and numOf
// strips exactly those two; change one without the other and every sort and
// every export on a K/M/B column breaks with nothing on screen to say so.
func TestSortGlyphsMatchTheParser(t *testing.T) {
	js := reportJS(t)

	const (
		asc  = "▴" // ▴
		desc = "▾" // ▾
	)
	// numOf's own body first. The strip expression is found by its shape
	// rather than by a line number so a reformat does not break the test — but
	// searched for inside numOf and nowhere else, because the file's first
	// match is not necessarily the parser's, and a test that asserts on some
	// other function's replace would go on passing while the pair it exists to
	// pin drifts apart.
	body := regexp.MustCompile(`(?s)function numOf\(s\) \{.*?\n  \}`).FindString(js)
	if body == "" {
		t.Fatal("could not find function numOf in report.js")
	}
	strip := regexp.MustCompile(`\.replace\(/\[[^/]*\]/g, ''\)`).FindString(body)
	if strip == "" {
		t.Fatal("could not find numOf's character-class strip expression in report.js")
	}
	if !strings.Contains(strip, asc) || !strings.Contains(strip, desc) {
		t.Errorf("numOf's strip expression %q does not strip both sort glyphs", strip)
	}

	// The indicator is written from those same two characters.
	if !strings.Contains(js, `var ASC_GLYPH = '`+asc+`'`) {
		t.Error("the ascending indicator is not U+25B4")
	}
	if !strings.Contains(js, `var DESC_GLYPH = '`+desc+`'`) {
		t.Error("the descending indicator is not U+25BE")
	}
}

// TestBehaviourLayerRendersNothing guards R-2.11 at the crudest level that
// still bites: the layer sets text and attributes and never assigns markup.
// innerHTML is how a behaviour layer turns into a render layer by accident.
func TestBehaviourLayerRendersNothing(t *testing.T) {
	js := reportJS(t)
	for _, banned := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write"} {
		if strings.Contains(js, banned) {
			t.Errorf("report.js uses %s; the behaviour layer must not write markup (R-2.11)", banned)
		}
	}
}

// TestScopesAreHiddenByAttributeNotStyle covers the half of R-2.13 and R-11.5
// that is decidable without a browser: panels are hidden with the hidden
// attribute, which a print stylesheet can then override. An inline
// display:none could not be overridden by anything.
func TestScopesAreHiddenByAttributeNotStyle(t *testing.T) {
	js := reportJS(t)

	if !strings.Contains(js, `setAttribute('hidden', '')`) {
		t.Error("report.js never sets the hidden attribute; scope panels are hidden some other way (R-2.13)")
	}
	if regexp.MustCompile(`style\.display\s*=`).MatchString(js) {
		t.Error("report.js sets style.display; panels must be hidden with the hidden attribute (R-2.13)")
	}
	for _, ev := range []string{"beforeprint", "afterprint"} {
		if !strings.Contains(js, `window.addEventListener('`+ev+`'`) {
			t.Errorf("report.js registers no %s listener; a PDF would carry one scope (R-11.5)", ev)
		}
	}
}

// TestPrintRevealsEveryScopeWithoutTheScript is the other half of R-11.5, and
// the half that actually covers a PDF.
//
// beforeprint and afterprint do not fire under Chrome's Page.printToPDF —
// which is how verification.md § 6 makes a PDF — so the script's reveal
// cannot be the only mechanism. The stylesheet carries it too, and because
// hidden is a UA rule rather than an inline style, a stylesheet can override
// it.
func TestPrintRevealsEveryScopeWithoutTheScript(t *testing.T) {
	css := string(InlineCSS())

	block := regexp.MustCompile(`(?s)@media print \{[^}]*\.scope-panel\[hidden\][^}]*\}[^}]*\}`).FindString(css)
	if block == "" {
		t.Fatal("no @media print rule reveals hidden scope panels; a headless PDF would carry one scope (R-11.5)")
	}
	if !strings.Contains(block, "display: block !important") {
		t.Errorf("the print reveal does not override the UA hidden rule:\n%s", block)
	}
	if !regexp.MustCompile(`\.scopes \{[^}]*display: none !important`).MatchString(css) {
		t.Error("the print stylesheet does not hide the tab strip; a PDF would show tabs that do nothing (R-11.5)")
	}

	// It is appended after the vendored stylesheet, never inside it: both
	// vendored files are pinned by digest in assets_test.go and must stay
	// byte-identical to their source.
	reportCSS, err := assetFS.ReadFile("assets/report.css")
	if err != nil {
		t.Fatalf("read report.css: %v", err)
	}
	if !strings.Contains(string(reportCSS), "@media print") {
		t.Fatal("report.css has no @media print block; this test is checking the wrong thing")
	}
	if strings.Contains(string(reportCSS), ".scope-panel") {
		t.Error("the local print rule was written into the vendored report.css instead of appended after it")
	}
	if i, j := strings.Index(css, string(reportCSS)), strings.Index(css, ".scope-panel[hidden]"); i < 0 || j < i {
		t.Error("the local addition does not come after report.css, so a later vendored rule could win on specificity")
	}
}

// TestCapExcludesFilteredRows covers Fix 1. applyCap must measure only rows
// that are actually laid out: a filtered-out row has no box, its
// getBoundingClientRect().top is 0, and cutting there drops the cap
// entirely or produces garbage.
//
// This is a textual check because the behaviour needs real layout — Task 11
// owns that. What it pins is the agreement between applyCap and refreshRows,
// which is where the bug was: modules.md's own snippet filters applyCap's
// rows on class alone while refreshRows has always respected r.hidden.
func TestCapExcludesFilteredRows(t *testing.T) {
	js := reportJS(t)

	if !strings.Contains(js, "return isDataRow(r) && !r.hidden;") {
		t.Error("applyCap does not exclude filtered-out rows; it would measure a row with no box (R-6.6)")
	}
	// One definition of "a data row", called from both places, so the cap and
	// the count cannot drift apart again.
	if n := strings.Count(js, "function isDataRow"); n != 1 {
		t.Errorf("isDataRow is defined %d times, want 1", n)
	}
	if !strings.Contains(js, "if (!isDataRow(r)) return;") {
		t.Error("refreshRows does not use isDataRow; the cap and the row count can drift apart")
	}
}

// TestDownloadRoutesThroughExportBody closes the one untested link in the BOM
// chain: exportBody is covered by the Node tests, but a download that stopped
// calling it would pass every one of them.
func TestDownloadRoutesThroughExportBody(t *testing.T) {
	js := reportJS(t)
	if !strings.Contains(js, "new Blob([exportBody(mime, text)]") {
		t.Error("download does not build its blob from exportBody; the CSV BOM rule would be bypassed (R-7.6)")
	}
}

// TestRenderedReportCarriesTheScript covers R-3.1 from the output end: the
// behaviour is in the document, not fetched from anywhere.
func TestRenderedReportCarriesTheScript(t *testing.T) {
	doc := renderString(t, singlePanelReport())

	if !strings.Contains(doc, "function numOf") {
		t.Fatal("the rendered report does not carry the behaviour layer; the {{.JS}} slot is still empty")
	}

	// Byte for byte, not merely present. html/template treats a template.JS
	// value as trusted and must pass it through untouched; were it to escape
	// anything, the regexp character classes and the U+2212 and glyph
	// literals are what would come out mangled, and the page would still
	// render and still be wrong.
	open := strings.LastIndex(doc, "<script>")
	end := strings.LastIndex(doc, "</script>")
	if open < 0 || end < open {
		t.Fatal("no executable <script> element in the rendered report")
	}
	if body := doc[open+len("<script>") : end]; body != reportJS(t) {
		t.Error("the rendered script is not assets/report.js byte for byte; html/template altered it")
	}

	// The one executable script element has no src: it is inline (R-3.1).
	for _, tag := range scriptOpenRE.FindAllString(doc, -1) {
		if strings.Contains(tag, "src=") {
			t.Errorf("script element %q has a src attribute; the report must fetch nothing (R-3.1)", tag)
		}
	}

	// Rendering the script must not have broken the element counts: exactly
	// one <style> and exactly one executable <script>.
	if v := StaticChecks([]byte(doc)); len(v) != 0 {
		t.Errorf("rendered report has %d static-check violations: %v", len(v), v)
	}
}

// TestRenderedReportWithSourceDataStillPasses checks the two-script case: the
// JSON island plus the behaviour layer, which is where an element-count check
// that did not exempt the island would fire.
func TestRenderedReportWithSourceDataStillPasses(t *testing.T) {
	r := twoPanelReport()
	r.SourceJSON = `{"meta":{"report":"exec-summary"},"rows":[]}`
	doc := renderString(t, r)

	if !strings.Contains(doc, `<script type="application/json" id="source-data">`) {
		t.Fatal("the source-data island is missing")
	}
	if v := StaticChecks([]byte(doc)); len(v) != 0 {
		t.Errorf("rendered report has %d static-check violations: %v", len(v), v)
	}
}

// TestNodeUnitTests is the whole JS gate. `make test` runs it, so there is no
// separate target to remember and no second way to run the same assertions.
//
// It runs the file on disk, not an embedded copy: node reads the working tree,
// and nothing in the binary needs the tests.
func TestNodeUnitTests(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the behaviour layer's unit tests did not run")
	}

	out, err := exec.Command(node, "--test", "assets/report.test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("node --test assets/report.test.js failed: %v\n%s", err, out)
	}
}
