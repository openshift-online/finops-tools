package shared

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// StaticChecks runs all static verification checks over a generated report
// document and returns one human-readable violation string per failed check.
// An empty slice means the document passes all checks.
//
// This is the gate for R-1.1, R-3.1, R-3.2, R-3.5, R-4.1, R-4.2a, R-4.4, R-4.14,
// R-6.4, and R-10.8: every later task's render tests call it on their output,
// so a violation fails `make test` on the commit that introduces it.
func StaticChecks(doc []byte) []string {
	var violations []string

	// Checks that run over the whole document, unstripped
	violations = append(violations, checkCharsetInFirst1KB(doc)...)
	violations = append(violations, checkRemoteReferences(doc)...)
	violations = append(violations, checkTitleOnWhyButton(doc)...)
	violations = append(violations, checkSQLInMarkup(doc)...)
	violations = append(violations, checkSecondYAxis(doc)...)
	violations = append(violations, checkElementCounts(doc)...)

	// Checks that run over stripped markup (style and script contents removed)
	stripped := stripStyleAndScriptContents(doc)
	violations = append(violations, checkRawColour(stripped)...)
	violations = append(violations, checkAmber(stripped)...)

	return violations
}

// stripStyleAndScriptContents removes the contents of <style> and <script>
// elements, leaving the tags themselves intact. This allows colour and amber
// checks to see only markup (inline style attributes, SVG presentation
// attributes, class names) without firing on the vendored stylesheet.
//
// The strip handles both <style>...</style> and <script>...</script>, as well
// as <script type="...">...</script>. It preserves the opening and closing tags
// so the element-count check still sees them.
func stripStyleAndScriptContents(doc []byte) []byte {
	// Strip <style>contents</style> → <style></style>
	styleRE := regexp.MustCompile(`(?s)<style[^>]*>.*?</style>`)
	stripped := styleRE.ReplaceAllFunc(doc, func(match []byte) []byte {
		// Find the end of the opening tag
		openEnd := bytes.IndexByte(match, '>')
		if openEnd == -1 {
			return match
		}
		// Return opening tag + closing tag with contents removed
		return append(match[:openEnd+1], []byte("</style>")...)
	})

	// Strip <script>contents</script> → <script></script>
	// and <script type="...">contents</script> → <script type="..."></script>
	scriptRE := regexp.MustCompile(`(?s)<script[^>]*>.*?</script>`)
	stripped = scriptRE.ReplaceAllFunc(stripped, func(match []byte) []byte {
		// Find the end of the opening tag
		openEnd := bytes.IndexByte(match, '>')
		if openEnd == -1 {
			return match
		}
		// Return opening tag + closing tag with contents removed
		return append(match[:openEnd+1], []byte("</script>")...)
	})

	return stripped
}

// checkCharsetInFirst1KB verifies that charset=utf-8 appears in the first 1024
// bytes (R-3.2). The browser needs it early to avoid re-parsing the page.
func checkCharsetInFirst1KB(doc []byte) []string {
	head := doc
	if len(doc) > 1024 {
		head = doc[:1024]
	}
	// Accept charset="utf-8", charset='utf-8', or charset=utf-8
	if !regexp.MustCompile(`(?i)charset=["']?utf-8`).Match(head) {
		return []string{"R-3.2: no charset=utf-8 in the first 1 KB"}
	}
	return nil
}

// checkRemoteReferences verifies the document is self-contained: nothing is
// fetched at view time (R-3.1, R-3.5). Fonts, stylesheets and scripts must all
// be inlined.
func checkRemoteReferences(doc []byte) []string {
	// Look for src="http..." or href="http..."
	re := regexp.MustCompile(`(?i)(src|href)="https?://[^"]+`)
	matches := re.FindAll(doc, -1)
	if len(matches) > 0 {
		examples := make([]string, 0, 3)
		for i, m := range matches {
			if i >= 3 {
				break
			}
			examples = append(examples, string(m))
		}
		return []string{"R-3.1/R-3.5: remote reference: " + strings.Join(examples, ", ")}
	}
	return nil
}

// checkTitleOnWhyButton verifies that the KPI provenance button uses prose in
// a popover, not a native title attribute (R-6.4, R-10.8). A title tooltip is
// not keyboard-accessible and cannot hold the amount of text the provenance
// needs.
func checkTitleOnWhyButton(doc []byte) []string {
	// Look for class="why" with a title attribute anywhere in the tag
	if regexp.MustCompile(`(?i)class="why"[^>]*\btitle=`).Match(doc) {
		return []string{"R-6.4/R-10.8: the KPI provenance button uses a title attribute"}
	}
	return nil
}

// checkSQLInMarkup verifies that no SQL appears in the report (R-6.4).
// The provenance is prose, not queries.
func checkSQLInMarkup(doc []byte) []string {
	// Look for SELECT in <pre> or <code> tags (case-insensitive)
	if regexp.MustCompile(`(?i)<(pre|code)[^>]*>[[:space:]]*SELECT\b`).Match(doc) {
		return []string{"R-6.4: SQL appears in the report"}
	}
	return nil
}

// checkSecondYAxis verifies there is no second y-axis anywhere (R-4.14). A
// second axis requires the reader to hold two scales in memory and is banned.
func checkSecondYAxis(doc []byte) []string {
	if regexp.MustCompile(`(?i)y2Axis|secondAxis|axis-right`).Match(doc) {
		return []string{"R-4.14: document contains a second y-axis"}
	}
	return nil
}

// checkElementCounts verifies the document contains exactly one <style> element
// and exactly one executable <script> element (R-1.1, R-3.1). A second one means
// a report template grew its own, which R-1.1 forbids and is the only way a raw
// colour could hide behind the strip.
//
// Executable means: no type attribute, or a JavaScript type. A
// <script type="application/json"> data island is not executable and is exempt
// from the count.
func checkElementCounts(doc []byte) []string {
	var violations []string

	// Count <style> elements
	styleCount := bytes.Count(doc, []byte("<style"))
	if styleCount != 1 {
		violations = append(violations, "R-1.1/R-3.1: exactly one <style> element required, found "+strconv.Itoa(styleCount))
	}

	// Count executable <script> elements
	// Find all <script tags and check their type attribute
	scriptRE := regexp.MustCompile(`<script\b[^>]*>`)
	scriptTags := scriptRE.FindAll(doc, -1)
	executableCount := 0
	for _, tag := range scriptTags {
		// Check if it has type="application/json" or similar non-JS type
		if bytes.Contains(tag, []byte(`type="`)) {
			// Extract the type value
			typeRE := regexp.MustCompile(`type="([^"]+)"`)
			matches := typeRE.FindSubmatch(tag)
			if len(matches) > 1 {
				typeVal := string(matches[1])
				// If it's not a JavaScript type, skip it
				if !isJavaScriptType(typeVal) {
					continue
				}
			}
		}
		// No type attribute, or JavaScript type -> executable
		executableCount++
	}

	if executableCount != 1 {
		violations = append(violations, "R-1.1/R-3.1: exactly one executable <script> element required, found "+strconv.Itoa(executableCount))
	}

	return violations
}

// isJavaScriptType returns true if the given type attribute value represents
// an executable JavaScript script.
func isJavaScriptType(t string) bool {
	t = strings.ToLower(strings.TrimSpace(t))
	// Common JavaScript MIME types
	jsTypes := []string{
		"text/javascript",
		"application/javascript",
		"module",
	}
	for _, jt := range jsTypes {
		if t == jt {
			return true
		}
	}
	return false
}

// checkRawColour verifies no raw colour literals appear in CSS contexts
// (R-1.1, R-4.1). Every emitter writes var(--token) or rgb(var(--token-rgb) / a),
// so this check is absolute: if it fires, the code is wrong.
//
// This check runs over stripped markup and searches only where colours can
// actually be used: inside style="..." attributes and SVG presentation attributes
// (fill, stroke, stop-color, flood-color, lighting-color, color). Text content,
// href values, and class names cannot carry colours and are not searched.
func checkRawColour(doc []byte) []string {
	var violations []string
	seen := make(map[string]bool)

	// Search in style="..." attributes
	styleAttrRE := regexp.MustCompile(`style="([^"]*)"`)
	styleMatches := styleAttrRE.FindAllSubmatch(doc, -1)
	for _, m := range styleMatches {
		if len(m) > 1 {
			attrValue := m[1]
			violations = append(violations, findColoursInCSS(attrValue, seen)...)
		}
	}

	// Search in SVG presentation attributes
	svgAttrs := []string{"fill", "stroke", "stop-color", "flood-color", "lighting-color", "color"}
	for _, attr := range svgAttrs {
		// Match attr="value" where value might contain a colour
		attrRE := regexp.MustCompile(attr + `="([^"]*)"`)
		attrMatches := attrRE.FindAllSubmatch(doc, -1)
		for _, m := range attrMatches {
			if len(m) > 1 {
				attrValue := m[1]
				violations = append(violations, findColoursInCSS(attrValue, seen)...)
			}
		}
	}

	if len(violations) > 0 {
		examples := violations
		if len(examples) > 3 {
			examples = examples[:3]
		}
		return []string{"R-1.1/R-4.1: raw colour in CSS context: " + strings.Join(examples, ", ")}
	}
	return nil
}

// findColoursInCSS searches a CSS value for raw colour literals (hex or rgb/rgba)
// and returns any found, deduplicated via the seen map.
func findColoursInCSS(css []byte, seen map[string]bool) []string {
	var colours []string
	// Look for hex colours: #fff, #ffffff, #ffffffff
	// or rgb/rgba: rgb(1,2,3), rgba(1,2,3,0.4)
	re := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|rgba?\([0-9][^)]*\)`)
	matches := re.FindAll(css, -1)
	for _, m := range matches {
		s := string(m)
		if !seen[s] {
			colours = append(colours, s)
			seen[s] = true
		}
	}
	return colours
}

// checkAmber verifies that amber appears only in the banner (class="provenance")
// and status chips (class="chip...") (R-4.2a, R-4.4). Amber is the warning colour
// and is reserved for those two contexts.
//
// This check runs over stripped markup, so it only sees class names and inline
// styles, not the vendored stylesheet.
func checkAmber(doc []byte) []string {
	// Split by newlines and filter out lines containing allowed classes
	lines := bytes.Split(doc, []byte("\n"))
	for _, line := range lines {
		// Skip lines with class="provenance" or class="chip...
		if bytes.Contains(line, []byte(`class="provenance"`)) {
			continue
		}
		if bytes.Contains(line, []byte(`class="chip`)) {
			continue
		}
		// Check if amber appears on this line
		if regexp.MustCompile(`(?i)\bamber\b`).Match(line) {
			return []string{"R-4.2a/R-4.4: amber appears outside the banner and status chips"}
		}
	}
	return nil
}
