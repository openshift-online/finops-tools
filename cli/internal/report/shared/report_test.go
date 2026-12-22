package shared

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
)

// runGo executes a go command, returning its stdout only. stderr is kept
// separate so that module-download noise ("go: downloading ...") never
// contaminates the package list on a cold module cache, but it is still
// included in diagnostics when the command fails.
func runGo(t *testing.T, name string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String()
}

// TestComparisonDirectionFollowsDelta verifies that Direction() derives
// its result from Delta alone, and that Value is formatted correctly.
func TestComparisonDirectionFollowsDelta(t *testing.T) {
	tests := []struct {
		name      string
		delta     float64
		formatter func(float64) string
		wantValue string
		wantDir   int
	}{
		{
			name:      "negative delta",
			delta:     -1670,
			formatter: sfmt.SUSD,
			wantValue: "−$1,670",
			wantDir:   -1,
		},
		{
			name:      "zero delta",
			delta:     0,
			formatter: sfmt.SUSD,
			wantValue: "$0",
			wantDir:   0,
		},
		{
			name:      "positive delta",
			delta:     250.50,
			formatter: sfmt.SUSD,
			wantValue: "+$251",
			wantDir:   +1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewComparison(tt.delta, tt.formatter)
			if c.Value != tt.wantValue {
				t.Errorf("NewComparison(%v, formatter).Value = %q; want %q", tt.delta, c.Value, tt.wantValue)
			}
			if dir := c.Direction(); dir != tt.wantDir {
				t.Errorf("NewComparison(%v, formatter).Direction() = %d; want %d", tt.delta, dir, tt.wantDir)
			}
		})
	}
}

// TestCoreStaysClean verifies the import-graph constraints (R-2.1, R-2.2):
// no package under core/ may import cli/internal/report, and no package
// under core/ may declare a type named Scope.
func TestCoreStaysClean(t *testing.T) {
	// Find all packages under core/
	coreList := runGo(t, "go", "list", "github.com/openshift-online/finops-tools/core/...")

	corePackages := strings.Fields(coreList)
	if len(corePackages) == 0 {
		t.Fatal("no packages found under core/")
	}

	// Check each core package's dependencies and type declarations.
	// Track how many packages we actually checked to ensure the loop executes.
	checked := 0
	for _, pkg := range corePackages {
		depsList := runGo(t, "go", "list", "-deps", pkg)

		deps := strings.Fields(depsList)
		for _, dep := range deps {
			if strings.Contains(dep, "github.com/openshift-online/finops-tools/cli/internal/report") {
				t.Errorf("R-2.1 violation: package %s imports %s", pkg, dep)
			}
		}

		// Check for Scope type declaration
		docOut := runGo(t, "go", "doc", "-short", pkg)

		if strings.Contains(docOut, "type Scope ") {
			t.Errorf("R-2.2 violation: package %s declares a Scope type", pkg)
		}

		checked++
	}

	// Confirm the check actually ran for every package.
	if checked != len(corePackages) {
		t.Errorf("checked %d packages, expected %d", checked, len(corePackages))
	}
}

// TestValidate verifies the shape checks that can be done without a template
// set, so its sections name no partial. The partial-name check is covered by
// TestValidateRejectsUnknownPartials in render_test.go.
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		report  Report
		wantErr bool
		errText string
	}{
		{
			name: "well-formed single-panel report",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "s-summary",
								Title: "Summary",
								VM:    struct{ Label string }{Label: "test"},
							},
						},
					},
				},
			},
			wantErr: false,
		},
		{
			// A single-panel report may set its scope only on Report (filled
			// by the builder from its actual targets); the panel's own scope
			// is then optional and the ID defaults to "all".
			name: "single-panel scope on the report, not the panel",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Scope: Scope{Label: "871234567890 (Prod payer)"},
				Panels: []Panel{
					{
						Sections: []Section{
							{
								ID:    "s-summary",
								Title: "Summary",
								VM:    struct{ Label string }{Label: "test"},
							},
						},
					},
				},
			},
			wantErr: false,
		},
		{
			// Window replaces Month in the provenance block only; Month stays
			// required for export filenames (R-7.11).
			name: "multi-month window",
			report: Report{
				Org:    "Cloud Financial Operations",
				Title:  "Test Report",
				Slug:   "test",
				Month:  "2026-11",
				Window: "2026-08-01 – 2026-11-30",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "s-summary",
								Title: "Summary",
								VM:    struct{ Label string }{Label: "test"},
							},
						},
					},
				},
			},
			wantErr: false,
		},

		{
			name: "VM is a map",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "s-bad",
								Title: "Bad Section",
								VM:    map[string]any{"key": "value"},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-bad",
		},
		{
			name: "VM is a scalar",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:      "s-bad",
								Title:   "Bad Section",
								Partial: "section_table",
								VM:      42,
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-bad",
		},
		{
			name: "VM is a struct pointer",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:      "s-bad",
								Title:   "Bad Section",
								Partial: "section_table",
								VM:      &struct{ Label string }{Label: "ptr"},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-bad",
		},
		{
			name: "empty section ID",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "",
								Title: "No ID",
								VM:    struct{}{},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "empty ID",
		},
		{
			name: "zero panels",
			report: Report{
				Org:    "Cloud Financial Operations",
				Title:  "Test Report",
				Slug:   "test",
				Month:  "2026-11",
				Panels: []Panel{},
			},
			wantErr: true,
			errText: "zero panels",
		},
		{
			name: "duplicate section IDs within panel",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "s-dup",
								Title: "First",
								VM:    struct{}{},
							},
							{
								ID:    "s-dup",
								Title: "Second",
								VM:    struct{}{},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-dup",
		},
		{
			name: "duplicate section IDs in shared sections",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Shared: []Section{
					{
						ID:    "s-shared-dup",
						Title: "First Shared",
						VM:    struct{}{},
					},
					{
						ID:    "s-shared-dup",
						Title: "Second Shared",
						VM:    struct{}{},
					},
				},
				Panels: []Panel{
					{
						Scope: Scope{ID: "all", Label: "All"},
						Sections: []Section{
							{
								ID:    "s-panel",
								Title: "Panel Section",
								VM:    struct{}{},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-shared-dup",
		},
		// A scope ID is structural from Task 4 onwards: the shell interpolates
		// it into the panel element id ("panel-<scope>") and, when there is
		// more than one panel, into every section anchor
		// ("<scope>-<section>"). An id that is empty, repeated or carrying
		// whitespace produces exactly the duplicate and unreachable anchors
		// the namespacing rule exists to prevent.
		{
			name: "empty scope ID",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "", Label: "Production"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
				},
			},
			wantErr: true,
			errText: `panel 0 scope "Production"`,
		},
		{
			name: "duplicate scope IDs across panels",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "prod", Label: "Production"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
					{
						Scope:    Scope{ID: "prod", Label: "Production again"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate scope ID "prod"`,
		},
		{
			name: "scope ID carrying whitespace",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all payers", Label: "All payers"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
				},
			},
			wantErr: true,
			errText: "contains whitespace",
		},
		{
			name: "well-formed two-panel report",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "prod", Label: "Production"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
					{
						Scope:    Scope{ID: "stg", Label: "Staging"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
				},
			},
			wantErr: false,
		},
		// Generated ids are checked across groups, not only within them: a
		// shared section and a single-scope panel section share the document,
		// scope-prefixed anchors can collide across panels, and the shell
		// reserves ids of its own (dl-csv, dl-json, source-data, panel-<scope>).
		{
			name: "shared and single-scope panel section share an id",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Shared: []Section{
					{ID: "s-account", Title: "Cost by account"},
				},
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all", Label: "All"},
						Sections: []Section{{ID: "s-account", Title: "Cost by account"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate generated id "s-account"`,
		},
		{
			name: "scope-prefixed anchors collide across panels",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "prod", Label: "Production"},
						Sections: []Section{{ID: "s-account", Title: "Cost by account"}},
					},
					{
						Scope:    Scope{ID: "prod-s", Label: "Production again"},
						Sections: []Section{{ID: "account", Title: "Cost by account"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate generated id "prod-s-account"`,
		},
		{
			name: "section id matches the source-data island",
			report: Report{
				Org:        "Cloud Financial Operations",
				Title:      "Test Report",
				Slug:       "test",
				Month:      "2026-11",
				SourceJSON: `{"x":1}`,
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all", Label: "All"},
						Sections: []Section{{ID: "source-data", Title: "Source"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate generated id "source-data"`,
		},
		{
			name: "section anchor matches a panel element id",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all", Label: "All"},
						Sections: []Section{{ID: "s-a", Title: "A"}},
					},
					{
						Scope:    Scope{ID: "panel", Label: "Panel"},
						Sections: []Section{{ID: "all", Title: "All"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate generated id "panel-all"`,
		},
		{
			name: "section id matches a shell button id",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all", Label: "All"},
						Sections: []Section{{ID: "dl-csv", Title: "Download"}},
					},
				},
			},
			wantErr: true,
			errText: `duplicate generated id "dl-csv"`,
		},
		{
			// The tab strip and its tab ids exist only when there is a scope
			// axis, so a single-scope report may use "scopes" as a section id.
			name: "single-scope section id named scopes",
			report: Report{
				Org:   "Cloud Financial Operations",
				Title: "Test Report",
				Slug:  "test",
				Month: "2026-11",
				Panels: []Panel{
					{
						Scope:    Scope{ID: "all", Label: "All"},
						Sections: []Section{{ID: "scopes", Title: "Scopes"}},
					},
				},
			},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.report.Metric = "Net amortized cost"
			tt.report.GeneratedAt = "2026-12-01 00:00:00 UTC"
			err := Validate(tt.report)
			if tt.wantErr {
				if err == nil {
					t.Errorf("Validate() = nil; want error containing %q", tt.errText)
				} else if !strings.Contains(err.Error(), tt.errText) {
					t.Errorf("Validate() error = %q; want it to contain %q", err.Error(), tt.errText)
				}
			} else {
				if err != nil {
					t.Errorf("Validate() = %v; want nil", err)
				}
			}
		})
	}
}

func TestValidateRejectsInvalidProvenance(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Report)
		want string
	}{
		{"missing generated time", func(r *Report) { r.GeneratedAt = " " }, "GeneratedAt is empty"},
		{"duplicate metric", func(r *Report) { r.Meta = []MetaPair{{Term: " metric ", Value: "Other"}} }, `Meta restates "Metric"`},
		{"restates the reporting window", func(r *Report) {
			r.Meta = []MetaPair{{Term: "Reporting window", Value: "2026-08 – 2026-11"}}
		}, `Meta restates "Reporting window"`},
	} {

		t.Run(tc.name, func(t *testing.T) {
			r := singlePanelReport()
			tc.edit(&r)
			if err := Validate(r); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate = %v, want %q", err, tc.want)
			}
		})
	}
}
