package shared

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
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
	violations = append(violations, checkCharsetInFirst1KB(doc)...)
	violations = append(violations, checkMarkup(doc)...)
	violations = append(violations, checkSQLInMarkup(doc)...)
	violations = append(violations, checkSecondYAxis(doc)...)
	return violations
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

// checkMarkup checks actual elements and attributes, not HTML-like text in
// comments, the vendored stylesheet, or the JSON data island.
func checkMarkup(doc []byte) []string {
	var checks markupChecks
	z := html.NewTokenizer(bytes.NewReader(doc))
	for {
		switch tt := z.Next(); tt {
		case html.ErrorToken:
			return checks.violations()
		case html.StartTagToken, html.SelfClosingTagToken:
			checks.startTag(z, tt)
		case html.EndTagToken:
			name, _ := z.TagName()
			checks.endTag(string(name))
		}
	}
}

type markupChecks struct {
	remoteReferences []string
	rawColours       []string
	styleCount       int
	scriptCount      int
	titleOnWhy       bool
	invalidAmber     bool
	stack            []amberElement
}

type amberElement struct {
	name    string
	allowed bool
}

func (c *markupChecks) startTag(z *html.Tokenizer, tt html.TokenType) {
	name, more := z.TagName() // HTML tag and attribute names are lowercased by the tokenizer.
	tag := string(name)
	var nonJavaScript, title, why, allowedAmber, usesAmber bool
	if len(c.stack) > 0 {
		allowedAmber = c.stack[len(c.stack)-1].allowed
	}
	for more {
		var key, val []byte
		key, val, more = z.TagAttr()
		switch string(key) {
		case "src", "href":
			if len(c.remoteReferences) < 3 && remoteURLRE.Match(bytes.TrimSpace(val)) {
				c.remoteReferences = append(c.remoteReferences, fmt.Sprintf("%s=%q", key, val))
			}
		case "type":
			if tag == "script" {
				nonJavaScript = !isJavaScriptType(string(val))
			}
		case "title":
			title = true
		case "class":
			usesAmber = usesAmber || amberWordRE.Match(val)
			for class := range bytes.FieldsSeq(val) {
				why = why || bytes.Equal(class, []byte("why"))
				allowedAmber = allowedAmber || bytes.EqualFold(class, []byte("provenance")) ||
					bytes.EqualFold(class, []byte("chip")) || bytes.HasPrefix(class, []byte("chip-"))
			}
		case "style", "fill", "stroke", "stop-color", "flood-color", "lighting-color", "color":
			usesAmber = usesAmber || amberWordRE.Match(val)
			if len(c.rawColours) < 3 {
				for _, match := range rawColourRE.FindAll(val, -1) {
					if colour := string(match); !slices.Contains(c.rawColours, colour) {
						c.rawColours = append(c.rawColours, colour)
						if len(c.rawColours) == 3 {
							break
						}
					}
				}
			}
		}
	}
	c.titleOnWhy = c.titleOnWhy || (title && why)
	c.invalidAmber = c.invalidAmber || (usesAmber && !allowedAmber)
	if tt != html.SelfClosingTagToken && !voidElements[tag] {
		c.stack = append(c.stack, amberElement{tag, allowedAmber})
	}
	switch tag {
	case "style":
		c.styleCount++
	case "script":
		if !nonJavaScript {
			c.scriptCount++
		}
	}
}

func (c *markupChecks) endTag(tag string) {
	for i := len(c.stack) - 1; i >= 0; i-- {
		if c.stack[i].name == tag {
			c.stack = c.stack[:i]
			return
		}
	}
}

func (c *markupChecks) violations() []string {
	var violations []string
	if len(c.remoteReferences) > 0 {
		violations = append(violations, "R-3.1/R-3.5: remote reference: "+strings.Join(c.remoteReferences, ", "))
	}
	if c.titleOnWhy {
		violations = append(violations, "R-6.4/R-10.8: the KPI provenance button uses a title attribute")
	}
	if c.styleCount != 1 {
		violations = append(violations, "R-1.1/R-3.1: exactly one <style> element required, found "+strconv.Itoa(c.styleCount))
	}
	if c.scriptCount != 1 {
		violations = append(violations, "R-1.1/R-3.1: exactly one executable <script> element required, found "+strconv.Itoa(c.scriptCount))
	}
	if len(c.rawColours) > 0 {
		violations = append(violations, "R-1.1/R-4.1: raw colour in CSS context: "+strings.Join(c.rawColours, ", "))
	}
	if c.invalidAmber {
		violations = append(violations, "R-4.2a/R-4.4: amber appears outside the banner and status chips")
	}
	return violations
}

func isJavaScriptType(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "", "text/javascript", "application/javascript", "module":
		return true
	}
	return false
}

var (
	remoteURLRE = regexp.MustCompile(`(?i)^(?:https?:)?//`)
	amberWordRE = regexp.MustCompile(`(?i)\bamber\b`)
	// A var() inside rgb(), unlike a numeric first component, is not a literal.
	rawColourRE = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|rgba?\([[:space:]]*[0-9][^)]*\)`)
)

// Void elements never take a closing tag and do not become amber ancestors.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}
