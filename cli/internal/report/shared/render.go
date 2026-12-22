package shared

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"strings"

	"golang.org/x/net/html"
)

//go:embed templates/*.html
var templateFS embed.FS

// rootTemplateName is the name of the set's container template. It holds no
// body; every real template is one of the files under templates/.
const rootTemplateName = "report"

// templates is the parsed template set, the single source of truth for which
// partials exist. Validate asks it directly rather than consulting a registry
// that would have to be kept in step with it (R-2.5).
//
// A template is named after its file with the .html suffix dropped, so
// templates/section_kpis.html is the partial "section_kpis" and that is the
// string a Section.Partial carries. Parsing happens in init so a malformed or
// missing template panics on every build and every test run, not on a
// customer's report.
var templates *template.Template

func init() {
	templates = parseTemplates()
}

// parseTemplates reads every templates/*.html file into one set. It panics on
// any failure: a template that does not parse is a build defect.
func parseTemplates() *template.Template {
	set := template.New(rootTemplateName).Funcs(template.FuncMap{"partial": renderPartial})

	// fs.Glob returns sorted names, so the set is built in a fixed order (R-3.6).
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		panic("report templates: " + err.Error())
	}
	if len(names) == 0 {
		panic("report templates: templates/*.html matched nothing")
	}
	for _, name := range names {
		text, err := fs.ReadFile(templateFS, name)
		if err != nil {
			panic("report templates: " + err.Error())
		}
		template.Must(set.New(strings.TrimSuffix(path.Base(name), ".html")).Parse(string(text)))
	}
	return set
}

// renderPartial executes the named partial with its section anchor and typed
// view model. The anchor lets a reused partial namespace its own IDs. Go
// templates require a constant name in {{template}}, so dispatch is a function.
// The partial escapes its own data; marking the result HTML avoids escaping it
// twice.
func renderPartial(name, anchorID string, vm any) (template.HTML, error) {
	if name == "" {
		return "", nil
	}
	t := templates.Lookup(name)
	if t == nil {
		// Validate rejects this before Render reaches a template, so arriving
		// here means a section bypassed validation.
		return "", fmt.Errorf("undefined partial %q (R-2.5)", name)
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, partialContext{AnchorID: anchorID, VM: vm}); err != nil {
		return "", fmt.Errorf("partial %q: %w", name, err)
	}
	return template.HTML(buf.String()), nil //nolint:gosec // the partial escaped its own data
}

// shellVM is the view model layout.html executes against. It is built from a
// Report by newShellVM and holds nothing a Report does not imply.
type shellVM struct {
	Org        string
	Title      string
	Slug       string
	Month      string
	Brand      string
	Meta       []MetaPair
	Provenance *Banner

	// Multi is true when the report has a scope axis: more than one panel.
	// It drives the tab strip, the scope headings and the anchor namespacing.
	Multi bool

	Shared    []bandVM
	Panels    []panelVM
	Rail      []railItem
	Footnotes []string

	CSS template.CSS
	JS  template.JS

	// SourceJSON is the report's own data for the JSON export (R-7.3),
	// already escaped so it cannot close its <script> element.
	SourceJSON template.JS
}

// bandVM is one Section plus the anchor id the shell computed for it.
type bandVM struct {
	Section
	AnchorID string
}

// partialContext carries the enclosing section anchor and partial-specific data.
type partialContext struct {
	AnchorID string
	VM       any
}

func (b bandVM) Context() partialContext {
	return partialContext{AnchorID: b.AnchorID, VM: b}
}

// panelVM is one scope's panel: the tab that controls it and its bands.
type panelVM struct {
	Scope    Scope
	ID       string // element id, always "panel-<scope>"
	TabID    string // id of the tab that controls it
	Selected bool   // aria-selected on the tab; the first scope on load
	Bands    []bandVM
	Rail     []railItem
}

// railItem is one link in the contents rail.
type railItem struct {
	Href  string
	Label string
}

// sectionAnchorID returns the document-unique anchor id for a section.
//
// Every panel is in the document at once (R-2.13) and the same sections repeat
// under each scope, so bare ids would collide document-wide and break the
// contents rail, aria-controls and getElementById. With one panel there is no
// collision and the id stays as the report wrote it, which keeps single-scope
// reports on the spec's own examples (s-account).
func sectionAnchorID(scopeID, sectionID string, multi bool) string {
	if multi {
		return scopeID + "-" + sectionID
	}
	return sectionID
}

// scopeFootnote is the R-8.7 sentence naming the sections that ignore the
// scope axis. It is generated rather than written by each report, because a
// hand-written one goes stale the moment the section list changes.
func scopeFootnote(shared []Section) string {
	titles := make([]string, 0, len(shared))
	for _, s := range shared {
		titles = append(titles, s.Title)
	}
	return "These sections do not vary by scope and are shown once: " + strings.Join(titles, ", ") + "."
}

// newShellVM converts a validated Report into the shell's view model.
func newShellVM(r Report) shellVM {
	panels := r.scopedPanels()
	multi := len(panels) > 1
	provenance := r.provenanceMeta()
	meta := make([]MetaPair, 0, len(provenance)+len(r.Meta))
	meta = append(meta, provenance[:]...)
	meta = append(meta, r.Meta...)

	vm := shellVM{
		Org:        r.Org,
		Title:      r.Title,
		Slug:       r.Slug,
		Month:      r.Month,
		Brand:      brandTag(r.Slug),
		Meta:       meta,
		Provenance: r.Provenance,
		Multi:      multi,
		Footnotes:  append([]string(nil), r.Footnotes...),
		CSS:        InlineCSS(),
		JS:         InlineJS(),
		SourceJSON: escapeSourceJSON(r.SourceJSON),
	}

	// Shared sections render once, outside the scope axis (R-2.9), so their
	// anchors are never namespaced.
	for _, s := range r.Shared {
		vm.Shared = append(vm.Shared, bandVM{Section: s, AnchorID: s.ID})
	}

	for i, p := range panels {
		panel := panelVM{
			Scope:    p.Scope,
			ID:       "panel-" + p.Scope.ID,
			TabID:    "tab-" + p.Scope.ID,
			Selected: i == 0,
		}
		for _, s := range p.Sections {
			panel.Bands = append(panel.Bands, bandVM{
				Section:  s,
				AnchorID: sectionAnchorID(p.Scope.ID, s.ID, multi),
			})
		}
		vm.Panels = append(vm.Panels, panel)
	}

	// Build each rail link from its band; the client shows shared links and
	// the active panel's links without reconstructing anchors.
	for _, b := range vm.Shared {
		vm.Rail = append(vm.Rail, railItem{Href: "#" + b.AnchorID, Label: b.Title})
	}
	for i := range vm.Panels {
		p := &vm.Panels[i]
		for _, b := range p.Bands {
			p.Rail = append(p.Rail, railItem{Href: "#" + b.AnchorID, Label: b.Title})
		}
	}

	// R-8.7: say which sections ignore the scope axis. With one scope there is
	// no axis to be exempt from.
	if multi && len(r.Shared) > 0 {
		vm.Footnotes = append(vm.Footnotes, scopeFootnote(r.Shared))
	}

	return vm
}

// brandTag is the footer's command line, so a reader can regenerate the report.
func brandTag(slug string) string {
	if slug == "" {
		return "FinOps"
	}
	return "FinOps · report create " + slug
}

// escapeSourceJSON makes a JSON document safe to embed in a <script> element.
//
// Two sequences matter, and both can arrive inside a service or account name
// this report does not control:
//
//   - "</" would close the block early and turn the rest of the data into
//     markup. "<\/" is the same string to a JSON parser.
//   - "<!--" puts the HTML tokenizer into the script-data-escaped state, where
//     the element's own closing tag no longer ends it and the rest of the
//     document is swallowed as script text. `<!--` is the same string to
//     a JSON parser.
//
// Both replacements are JSON escapes that are only legal inside a string, and
// "<" is only legal inside a string, so valid JSON stays valid. The result is
// marked JS because html/template would otherwise re-encode the whole document
// as one JavaScript string literal.
func escapeSourceJSON(j string) template.JS {
	j = strings.ReplaceAll(j, "</", `<\/`)
	j = strings.ReplaceAll(j, "<!--", "<\\u0021--")
	return template.JS(j) //nolint:gosec // escaped above
}

// Render writes the report as one self-contained HTML document (R-3.1).
//
// It validates the model first, then checks the buffered document for duplicate
// IDs (including IDs emitted by partials), without writing incomplete or invalid
// output to w.
func Render(w io.Writer, r Report) error {
	if err := Validate(r); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, "layout", newShellVM(r)); err != nil {
		return fmt.Errorf("render %q: %w", r.Slug, err)
	}
	if err := checkRenderedIDs(buf.Bytes()); err != nil {
		return fmt.Errorf("render %q: %w", r.Slug, err)
	}
	_, err := w.Write(buf.Bytes())
	return err
}

// checkRenderedIDs sees the IDs templates actually emit, including IDs that
// depend on a partial's data, rather than maintaining a parallel list of them.
func checkRenderedIDs(doc []byte) error {
	var seen elementIDs
	z := html.NewTokenizer(bytes.NewReader(doc))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return nil // The byte reader has reached EOF.
		case html.StartTagToken, html.SelfClosingTagToken:
			_, more := z.TagName()
			for more {
				var key, val []byte
				key, val, more = z.TagAttr()
				if !bytes.Equal(key, []byte("id")) {
					continue
				}
				if err := seen.add(val); err != nil {
					return err
				}
				break
			}
		}
	}
}

type elementIDs map[string]struct{}

func (ids *elementIDs) add(id []byte) error {
	if len(id) == 0 {
		return nil
	}
	if _, exists := (*ids)[string(id)]; exists {
		return fmt.Errorf("duplicate generated id %q", id)
	}
	if *ids == nil {
		*ids = make(elementIDs)
	}
	(*ids)[string(id)] = struct{}{}
	return nil
}
