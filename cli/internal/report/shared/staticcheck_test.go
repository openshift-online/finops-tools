package shared

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// TestStaticChecksCatchViolations feeds crafted documents and asserts the
// returned slice contains a substring naming the rule.
func TestStaticChecksCatchViolations(t *testing.T) {
	tests := []struct {
		name     string
		doc      string
		contains string
	}{
		{
			name:     "no charset in first 1KB",
			doc:      strings.Repeat("x", 1024) + `<meta charset="utf-8">`,
			contains: "charset",
		},
		{
			name:     "remote reference",
			doc:      `<link href="https://fonts.googleapis.com/css?family=Open+Sans">`,
			contains: "remote reference",
		},
		{
			name:     "remote reference in single-quoted attribute",
			doc:      `<img src='https://example.com/image.png'>`,
			contains: "remote reference",
		},
		{
			name:     "remote reference, protocol-relative URL",
			doc:      `<img src="//example.com/image.png">`,
			contains: "remote reference",
		},
		{
			name:     "title attribute on .why button",
			doc:      `<button class="why" title="Click for details">?</button>`,
			contains: "title attribute",
		},
		{
			name:     "title attribute before class on .why button",
			doc:      `<button title="Click for details" class="why">?</button>`,
			contains: "title attribute",
		},
		{
			name:     "SQL in pre",
			doc:      `<pre>SELECT 1</pre>`,
			contains: "SQL",
		},
		{
			name:     "SQL in code",
			doc:      `<code>SELECT * FROM accounts</code>`,
			contains: "SQL",
		},
		{
			name:     "raw hex colour",
			doc:      `<td style="color: #ff0000">Red text</td>`,
			contains: "raw colour",
		},
		{
			name:     "raw rgba colour",
			doc:      `<div style="background: rgba(1,2,3,.4)">Box</div>`,
			contains: "raw colour",
		},
		{
			name:     "raw rgb colour with whitespace after the parenthesis",
			doc:      `<td style="color:rgb( 255,0,0)">Red text</td>`,
			contains: "raw colour",
		},
		{
			name:     "second y-axis in chart markup",
			doc:      `<div class="chart" data-axis-right="true">`,
			contains: "second y-axis",
		},
		{
			name:     "second y-axis in behavior code after a JSON island",
			doc:      `<script type="application/json">{"label":"primary axis"}</script><script>const y2Axis = true;</script>`,
			contains: "second y-axis",
		},
		{
			name:     "amber outside allowed classes",
			doc:      `<span class="metric" style="color: amber">Warning</span>`,
			contains: "amber",
		},
		{
			// An allowed chip on the same line must not excuse a sibling.
			name:     "amber-styled sibling of an allowed chip",
			doc:      `<span class="chip-open">Open</span><div style="color:var(--amber)">Other</div>`,
			contains: "amber",
		},
		{
			name:     "amber-styled sibling after mixed-case chip tags",
			doc:      `<div class="chip-open">Open</DIV><div style="color:var(--amber)">Other</div>`,
			contains: "amber",
		},
		{
			name:     "amber-styled sibling after uppercase void chip",
			doc:      `<IMG class="chip-open"><div style="color:var(--amber)">Other</div>`,
			contains: "amber",
		},
		{
			// data-class is not class: the hyphen must not let a
			// data attribute count as a chip.
			name:     "data-class attribute impersonating a chip",
			doc:      `<span data-class="chip-open" style="color:var(--amber)">Warning</span>`,
			contains: "amber",
		},
		{
			// A chip is a whole class token, not a prefix of one.
			name:     "amber on an element whose class only prefixes chip",
			doc:      `<span class="metric chipotle" style="color:var(--amber)">Warning</span>`,
			contains: "amber",
		},
		{
			name:     "second style element",
			doc:      `<style>body{}</style><style>.x{}</style>`,
			contains: "one <style>",
		},
		{
			name:     "second script element",
			doc:      `<script>console.log(1)</script><script>console.log(2)</script>`,
			contains: "executable <script>",
		},
		{
			name:     "duplicate decoded element ID",
			doc:      `<div ID='spend&amp;cost'></div><span id="spend&#38;cost"></span>`,
			contains: `duplicate generated id "spend&cost"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			violations := StaticChecks([]byte(tt.doc))
			if len(violations) == 0 {
				t.Fatalf("expected violation mentioning %q, got none", tt.contains)
			}
			found := false
			for _, v := range violations {
				if strings.Contains(v, tt.contains) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected a violation mentioning %q, got: %v", tt.contains, violations)
			}
		})
	}
}

// TestStaticChecksPassCleanReport renders a representative report through
// Render and asserts StaticChecks returns an empty slice. This is the case
// that fails if the checker reads CSS from the vendored stylesheet, which
// contains both a raw rgba() and two amber references.
func TestStaticChecksPassCleanReport(t *testing.T) {
	// Build a minimal valid report
	r := Report{
		Org:         "Cloud Financial Operations",
		Title:       "Test Report",
		Slug:        "test",
		Month:       time.Now().Format("2006-01"),
		Metric:      "Net amortized cost",
		GeneratedAt: "2026-11-01 00:00:00 UTC",
		Meta: []MetaPair{
			{Term: "Report window", Value: "2026-10"},
		},
		Panels: []Panel{
			{
				Scope: Scope{ID: "all", Label: "All payers"},
				Sections: []Section{
					{
						ID:      "s-test",
						Title:   "Test Section",
						Lede:    "This is a test section.",
						Partial: "", // empty partial is valid
					},
				},
			},
		},
		Footnotes: []string{"Test footnote."},
	}

	var buf bytes.Buffer
	if err := Render(&buf, r); err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	violations := StaticChecks(buf.Bytes())
	if len(violations) > 0 {
		t.Errorf("expected no violations on clean report, got: %v", violations)
	}
}

// TestStaticChecksSeeThroughToMarkup verifies that a document carrying the
// real vendored stylesheet plus a raw colour in markup yields exactly one
// violation. A checker that silently skips the markup could pass the clean
// report test while checking nothing at all.
func TestStaticChecksSeeThroughToMarkup(t *testing.T) {
	// Build a minimal valid report to get the stylesheet
	r := Report{
		Org:         "Cloud Financial Operations",
		Title:       "Test Report",
		Slug:        "test",
		Month:       time.Now().Format("2006-01"),
		Metric:      "Net amortized cost",
		GeneratedAt: "2026-11-01 00:00:00 UTC",
		Meta: []MetaPair{
			{Term: "Report window", Value: "2026-10"},
		},
		Panels: []Panel{
			{
				Scope: Scope{ID: "all", Label: "All payers"},
				Sections: []Section{
					{
						ID:      "s-test",
						Title:   "Test Section",
						Lede:    "Clean section.",
						Partial: "",
					},
				},
			},
		},
		Footnotes: []string{"Test footnote."},
	}

	var buf bytes.Buffer
	if err := Render(&buf, r); err != nil {
		t.Fatalf("Render failed: %v", err)
	}

	// Now inject a colour violation into the rendered HTML
	html := buf.String()
	html = strings.Replace(html, "Clean section.", `Clean section. <td style="color:#ff0000">Red</td>`, 1)

	violations := StaticChecks([]byte(html))
	if len(violations) != 1 {
		t.Fatalf("expected exactly one violation, got %d: %v", len(violations), violations)
	}
	if !strings.Contains(violations[0], "#ff0000") {
		t.Errorf("expected violation to mention #ff0000, got: %q", violations[0])
	}
	if !strings.Contains(violations[0], "raw colour") {
		t.Errorf("expected violation to mention 'raw colour', got: %q", violations[0])
	}
}

// TestStaticChecksAllowsAmberInProvenanceAndChips verifies that amber is
// allowed in class="provenance" and class="chip..." contexts, in descendants
// of those elements, and in places that are not colours at all: ordinary
// report text and non-colour attributes.
func TestStaticChecksAllowsAmberInProvenanceAndChips(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{
			name: "amber in provenance",
			doc:  `<div class="provenance" style="color:var(--amber)">notice</div>`,
		},
		{
			name: "amber in chip-open",
			doc:  `<div class="chip-open" style="color:var(--amber)">open</div>`,
		},
		{
			name: "amber in chip-closed",
			doc:  `<div class="chip-closed" style="color:var(--amber)">closed</div>`,
		},
		{
			// A chip token is recognised anywhere in the class list,
			// not only at its start.
			name: "amber in an element with other classes before the chip",
			doc:  `<div class="metric chip-open" style="color:var(--amber)">open</div>`,
		},
		{
			// data-class is not class; it cannot colour anything.
			name: "amber in a data-class attribute",
			doc:  `<span data-class="chip-open" data-style="color:var(--amber)">context</span>`,
		},
		{
			name: "amber in a descendant of the provenance banner",
			doc:  `<div class="provenance"><b style="color:var(--amber)">note</b></div>`,
		},
		{
			// A section title or account name is data, not a colour.
			name: "amber as ordinary report text",
			doc:  `<h2>Amber usage by team</h2><td>Amber squad</td>`,
		},
		{
			name: "amber in a non-colour attribute",
			doc:  `<span data-note="Amber reserves">context</span>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			violations := StaticChecks([]byte(tt.doc))
			for _, v := range violations {
				if strings.Contains(v, "amber") {
					t.Errorf("expected no amber violation in %s, got: %q", tt.name, v)
				}
			}
		})
	}
}

// TestStaticChecksAllowsJSONDataIsland verifies that a JSON data island
// (non-executable script) is exempt from the script count.
func TestStaticChecksAllowsJSONDataIsland(t *testing.T) {
	docs := []string{
		`<script>console.log('behavior')</script><script type="application/json" id="source-data">{"x":1}</script>`,
		`<script>console.log('behavior')</script><SCRIPT TYPE='application/json'>{"x":1}</SCRIPT>`,
		// Script-shaped text inside the island is report data, not an element.
		`<script>console.log('behavior')</script><script type="application/json" id="source-data">{"service":"<script>"}</script>`,
	}
	for _, doc := range docs {
		for _, v := range StaticChecks([]byte(doc)) {
			if strings.Contains(v, "executable <script>") {
				t.Errorf("expected no executable-script violation for %q, got: %q", doc, v)
			}
		}
	}
}

// TestStaticChecksPassScriptShapedSourceData verifies that markup-like text in
// the source data island is not treated as chart markup or behavior code.
// The ID-shaped text also must not conflict with the actual panel.
func TestStaticChecksPassScriptShapedSourceData(t *testing.T) {
	r := singlePanelReport()
	r.SourceJSON = `{"service":"<script>","alias":"<style>","chartLabel":"axis-right","note":"<img id='panel-all' src='//example.com' style='color:#ff0000'>"}`

	var buf bytes.Buffer
	if err := Render(&buf, r); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	violations := StaticChecks(buf.Bytes())
	if len(violations) > 0 {
		t.Errorf("expected no violations, got: %v", violations)
	}
}

// TestStaticChecksAllowLocalReferences verifies fragment links, data: URLs
// and relative URLs pass the remote-reference check: the rail and tabs use
// fragments, and a data: URL is inlined by definition.
func TestStaticChecksAllowLocalReferences(t *testing.T) {
	docs := []string{
		`<a href="#s-account">Cost by account</a>`,
		`<img src="data:image/png;base64,iVBORw0KGgo=">`,
		`<a href="sections/account.html">Cost by account</a>`,
	}
	for _, doc := range docs {
		for _, v := range StaticChecks([]byte(doc)) {
			if strings.Contains(v, "remote reference") {
				t.Errorf("expected no remote-reference violation for %q, got: %q", doc, v)
			}
		}
	}
}

// TestStaticChecksDoNotMutateInput verifies the report bytes remain reusable
// after checking them.
func TestStaticChecksDoNotMutateInput(t *testing.T) {
	doc := []byte(`<style>body{color:red}</style><script>console.log("hello world")</script><p>text</p>`)
	want := string(doc)
	_ = StaticChecks(doc)
	if string(doc) != want {
		t.Errorf("StaticChecks mutated its input:\n got %q\nwant %q", doc, want)
	}
}

// TestRawColourDoesNotFireOnOrdinaryText verifies that the colour check does
// not fire on hex-shaped strings in text content, hrefs, or other non-CSS
// contexts. These are legitimate data values, not colour literals.
func TestRawColourDoesNotFireOnOrdinaryText(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{
			name: "account alias with hex pattern",
			doc:  `<td class="k">team#1234ab</td>`,
		},
		{
			name: "service name with hex pattern",
			doc:  `<td class="k">Amazon EC2 #abc</td>`,
		},
		{
			name: "ticket number in footnote",
			doc:  `<p>see ticket #4521 for detail</p>`,
		},
		{
			name: "anchor href",
			doc:  `<a href="#abcdef">jump</a>`,
		},
		{
			name: "hex in class name",
			doc:  `<div class="item-#ff00aa">content</div>`,
		},
		{
			name: "colour literals in data attributes",
			doc:  `<span data-style="color:#ff0000" data-color="#112233" data-fill="rgb(1,2,3)">context</span>`,
		},
		{
			name: "token-based RGB in a style attribute",
			doc:  `<span style="color:rgb(var(--accent-rgb) / .5)">context</span>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			violations := StaticChecks([]byte(tt.doc))
			for _, v := range violations {
				if strings.Contains(v, "raw colour") {
					t.Errorf("expected no colour violation for %s, got: %q", tt.name, v)
				}
			}
		})
	}
}

// TestRawColourFiresOnCSSContexts verifies that the colour check fires on
// raw colour literals in CSS contexts: style attributes and SVG presentation
// attributes.
func TestRawColourFiresOnCSSContexts(t *testing.T) {
	tests := []struct {
		name     string
		doc      string
		contains string
	}{
		{
			name:     "hex in style attribute",
			doc:      `<td style="color:#ff0000">Red</td>`,
			contains: "#ff0000",
		},
		{
			name:     "rgba in style attribute",
			doc:      `<td style="background:rgba(1,2,3,.4)">Box</td>`,
			contains: "rgba(1,2,3,.4)",
		},
		{
			name:     "hex in SVG fill",
			doc:      `<rect fill="#112233" width="10"/>`,
			contains: "#112233",
		},
		{
			name:     "hex in SVG stroke",
			doc:      `<line stroke="#aabbcc" x1="0"/>`,
			contains: "#aabbcc",
		},
		{
			name:     "rgb in color attribute",
			doc:      `<text color="rgb(100,200,50)">Label</text>`,
			contains: "rgb(100,200,50)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			violations := StaticChecks([]byte(tt.doc))
			found := false
			for _, v := range violations {
				if strings.Contains(v, "raw colour") && strings.Contains(v, tt.contains) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("expected violation mentioning %q for %s, got: %v", tt.contains, tt.name, violations)
			}
		})
	}
}
