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

	// Checks that run over stripped markup (style and script contents
	// removed). The element counts run here too: a script-shaped string
	// inside the JSON data island is report data, not an element.
	stripped := stripStyleAndScriptContents(doc)
	violations = append(violations, checkElementCounts(stripped)...)
	violations = append(violations, checkRawColour(stripped)...)
	violations = append(violations, checkAmber(stripped)...)

	return violations
}

// stripStyleAndScriptContents removes the contents of <style> and <script>
// elements, leaving the tags themselves intact. This allows colour and amber
// checks to see only markup (inline style attributes, SVG presentation
// attributes, class names) without firing on the vendored stylesheet, and
// keeps the element counts from reading script-shaped or style-shaped strings
// that arrive as report data inside the JSON data island.
//
// The strip handles both <style>...</style> and <script>...</script>, as well
// as <script type="...">...</script>. It preserves the opening and closing tags
// so the element-count check still sees them.
//
// Script contents are removed first: a raw-text context is the only place a
// literal "<style" can appear unescaped, so stripping scripts before styles
// keeps such a string from pairing with the real stylesheet's closing tag and
// excising half the document.
func stripStyleAndScriptContents(doc []byte) []byte {
	// strip replaces each element the regex matches with its opening tag plus
	// closing, contents removed. The replacement is built in fresh storage:
	// the callback receives a subslice of its input, and appending to that
	// would overwrite the caller's bytes in place.
	strip := func(doc []byte, elementRE *regexp.Regexp, closing string) []byte {
		return elementRE.ReplaceAllFunc(doc, func(match []byte) []byte {
			// Find the end of the opening tag
			openEnd := bytes.IndexByte(match, '>')
			if openEnd == -1 {
				return match
			}
			out := make([]byte, 0, openEnd+1+len(closing))
			out = append(out, match[:openEnd+1]...)
			return append(out, closing...)
		})
	}

	// Strip <script>contents</script> → <script></script>
	// and <script type="...">contents</script> → <script type="..."></script>
	stripped := strip(doc, regexp.MustCompile(`(?s)<script[^>]*>.*?</script>`), "</script>")

	// Strip <style>contents</style> → <style></style>
	return strip(stripped, regexp.MustCompile(`(?s)<style[^>]*>.*?</style>`), "</style>")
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
	// Look for src="http..." or href="http...", in either quote style, and
	// the protocol-relative form ("//host/path"): all three fetch at view
	// time. Fragment links and data: URLs do not, and relative URLs are the
	// shell's own fragments, so none of those are matched.
	re := regexp.MustCompile(`(?i)(src|href)=["'](?:https?:)?//[^"']+`)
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
	// Inspect each opening tag's own attributes, so neither attribute order
	// nor attributes on a neighbouring element can hide or invent the
	// combination.
	tagRE := regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9-]*)[^>]*>`)
	titleRE := regexp.MustCompile(`(?i)\btitle\s*=`)
	for _, tag := range tagRE.FindAll(doc, -1) {
		if bytes.Contains(tag, []byte(`class="why"`)) && titleRE.Match(tag) {
			return []string{"R-6.4/R-10.8: the KPI provenance button uses a title attribute"}
		}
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
// The count runs over stripped markup, so a script-shaped or style-shaped
// string carried as report data inside the JSON data island does not count as
// an element.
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
	// or rgb/rgba: rgb(1,2,3), rgba(1,2,3,0.4). CSS allows whitespace after
	// the opening parenthesis, so rgb( 1,2,3) is matched too; a var() inside
	// the parentheses (rgb(var(--token-rgb) / a)) still is not.
	re := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|rgba?\([[:space:]]*[0-9][^)]*\)`)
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

// checkAmber verifies that the amber colour appears only in the banner
// (class="provenance") and status chips (class="chip...") (R-4.2a, R-4.4).
// Amber is the warning colour and is reserved for those two contexts.
//
// The check walks elements, not lines: a line can carry an allowed chip and an
// unrelated amber-styled sibling, and ordinary report text — an account named
// "Amber", a section titled "Amber" — is not a colour at all. Amber is examined
// only where it can carry colour (the class list, style and the SVG
// presentation attributes) and only on an element whose own class, or an
// ancestor's class, is not one of the two reserved contexts.
//
// This check runs over stripped markup, so it sees class names and inline
// styles, not the vendored stylesheet.
func checkAmber(doc []byte) []string {
	// The stack of open elements; each records whether the element, or an
	// ancestor of it, is a context the amber reservation allows.
	var stack []struct {
		name    string
		allowed bool
	}

	for _, m := range amberTagRE.FindAllSubmatch(doc, -1) {
		name := string(m[2])
		if len(m[1]) > 0 {
			// A closing tag: pop to its matching opening tag. The markup the
			// shell emits is balanced, so the match is always on the stack.
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].name == name {
					stack = stack[:i]
					break
				}
			}
			continue
		}
		parsed := parseAttrs(m[3])
		allowed := hasAllowedAmberClass(parsed)
		for _, el := range stack {
			allowed = allowed || el.allowed
		}
		if !allowed && amberInColourBearingAttrs(parsed) {
			return []string{"R-4.2a/R-4.4: amber appears outside the banner and status chips"}
		}
		if !voidElements[name] && !bytes.HasSuffix(m[3], []byte("/")) {
			stack = append(stack, struct {
				name    string
				allowed bool
			}{name, allowed})
		}
	}
	return nil
}

var (
	amberWordRE = regexp.MustCompile(`(?i)\bamber\b`)
	// amberTagRE matches one opening or closing tag, keeping the attribute
	// text (including quoted values, which may contain ">") in group 3.
	amberTagRE  = regexp.MustCompile(`(?s)<(/?)([a-zA-Z][a-zA-Z0-9-]*)((?:"[^"]*"|'[^']*'|[^>"'])*)>`)
	// attrRE matches one attribute of an opening tag: a name, =, and a
	// quoted value. Names are matched exactly, so data-class does not
	// impersonate class.
	attrRE = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*("[^"]*"|'[^']*')`)
	// amberAttrNames lists the attributes that can colour an element: the
	// class list (a routes to a stylesheet rule), style and the SVG
	// presentation attributes.
	amberAttrNames = [][]byte{
		[]byte("class"), []byte("style"), []byte("fill"), []byte("stroke"),
		[]byte("stop-color"), []byte("flood-color"), []byte("lighting-color"),
		[]byte("color"),
	}
	provenanceClass = []byte("provenance")
	chipClass       = []byte("chip")
	chipPrefix      = []byte("chip-")
)

// voidElements are the HTML elements that never take a closing tag, so the
// amber walk does not stack them.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

// attr is one parsed attribute of an opening tag.
type attr struct {
	name  []byte
	value []byte
}

// parseAttrs splits an opening tag's attribute text into name/value pairs.
// The shell quotes every attribute value, so anything without a quoted value
// is not an attribute and is dropped.
func parseAttrs(attrs []byte) []attr {
	parsed := make([]attr, 0, 4)
	for _, m := range attrRE.FindAllSubmatch(attrs, -1) {
		value := m[2]
		if len(value) >= 2 {
			value = value[1 : len(value)-1] // drop the quotes
		}
		parsed = append(parsed, attr{name: m[1], value: value})
	}
	return parsed
}

// hasAllowedAmberClass reports whether the element's class list carries the
// provenance token or a chip token — chip or chip-… — the two contexts the
// amber reservation allows. The class list is examined token by token, so a
// chip is still recognised when other classes surround it.
func hasAllowedAmberClass(attrs []attr) bool {
	for _, a := range attrs {
		if !bytes.EqualFold(a.name, []byte("class")) {
			continue
		}
		for _, tok := range bytes.Fields(a.value) {
			if bytes.EqualFold(tok, provenanceClass) || chipToken(tok) {
				return true
			}
		}
	}
	return false
}

// chipToken reports whether a class token is one of the status chips the
// stylesheet defines: chip itself, or a chip-… variant. A token that merely
// starts with "chip", such as chipotle, is not a chip.
func chipToken(tok []byte) bool {
	return bytes.EqualFold(tok, chipClass) || bytes.HasPrefix(tok, chipPrefix)
}

// amberInColourBearingAttrs reports whether the word amber appears in an
// attribute that can colour the element. Other attributes — an aria-label
// reading "Amber", or data-class, say — cannot carry colour and are not
// the check's business.
func amberInColourBearingAttrs(attrs []attr) bool {
	for _, a := range attrs {
		for _, name := range amberAttrNames {
			if bytes.EqualFold(a.name, name) && amberWordRE.Match(a.value) {
				return true
			}
		}
	}
	return false
}
