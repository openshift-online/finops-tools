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
			name:     "title attribute on .why button",
			doc:      `<button class="why" title="Click for details">?</button>`,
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
			name:     "second y-axis",
			doc:      `<div class="chart" data-axis-right="true">`,
			contains: "second y-axis",
		},
		{
			name:     "amber outside allowed classes",
			doc:      `<span class="metric" style="color: amber">Warning</span>`,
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
			contains: "one <script>",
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
// that fails if the strip is implemented wrong, because the vendored
// stylesheet contains both a raw rgba() and two amber references.
func TestStaticChecksPassCleanReport(t *testing.T) {
	// Build a minimal valid report
	r := Report{
		Org:   "Cloud Financial Operations",
		Title: "Test Report",
		Slug:  "test",
		Month: time.Now().Format("2006-01"),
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

// TestStaticChecksSeeThroughToMarkup is the other half: a document carrying
// the real vendored stylesheet plus one <td style="color:#ff0000"> must yield
// exactly one violation, naming #ff0000. A strip that silently swallowed the
// markup too would pass TestStaticChecksPassCleanReport while checking nothing
// at all.
func TestStaticChecksSeeThroughToMarkup(t *testing.T) {
	// Build a report with a raw colour violation in the markup
	r := Report{
		Org:   "Cloud Financial Operations",
		Title: "Test Report",
		Slug:  "test",
		Month: time.Now().Format("2006-01"),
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
						Lede:    `This section has a <span style="color:#ff0000">red span</span>.`,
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

	violations := StaticChecks(buf.Bytes())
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
// allowed in class="provenance" and class="chip..." contexts.
func TestStaticChecksAllowsAmberInProvenanceAndChips(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{
			name: "amber in provenance",
			doc:  `<div class="provenance"><style>:root{--amber:#f90} .provenance{color:var(--amber)}</style></div>`,
		},
		{
			name: "amber in chip-open",
			doc:  `<div class="chip-open"><style>:root{--amber:#f90} .chip-open{border:1px solid var(--amber)}</style></div>`,
		},
		{
			name: "amber in chip-closed",
			doc:  `<div class="chip-closed"><style>:root{--amber:#f90} .chip-closed{background:var(--amber)}</style></div>`,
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
	doc := `<script>console.log('behavior')</script><script type="application/json" id="source-data">{"x":1}</script>`
	violations := StaticChecks([]byte(doc))
	for _, v := range violations {
		if strings.Contains(v, "one <script>") {
			t.Errorf("expected no violation for JSON data island, got: %q", v)
		}
	}
}
