package shared

import (
	"os/exec"
	"strings"
	"testing"

	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
)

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
	cmd := exec.Command("go", "list", "./core/...")
	cmd.Dir = "/Users/aaronrhoney/Desktop/finops-tools"
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list ./core/...: %v\n%s", err, output)
	}

	corePackages := strings.Fields(string(output))
	if len(corePackages) == 0 {
		t.Fatal("no packages found under core/")
	}

	// Check each core package's dependencies
	for _, pkg := range corePackages {
		cmd := exec.Command("go", "list", "-deps", pkg)
		cmd.Dir = "/Users/aaronrhoney/Desktop/finops-tools"
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("go list -deps %s: %v\n%s", pkg, err, output)
			continue
		}

		deps := strings.Fields(string(output))
		for _, dep := range deps {
			if strings.Contains(dep, "github.com/openshift-online/finops-tools/cli/internal/report") {
				t.Errorf("R-2.1 violation: package %s imports %s", pkg, dep)
			}
		}

		// Check for Scope type declaration
		cmd = exec.Command("go", "doc", "-short", pkg)
		cmd.Dir = "/Users/aaronrhoney/Desktop/finops-tools"
		output, err = cmd.CombinedOutput()
		if err != nil {
			// go doc can fail if package has no exported symbols; that's fine
			continue
		}

		if strings.Contains(string(output), "type Scope ") {
			t.Errorf("R-2.2 violation: package %s declares a Scope type", pkg)
		}
	}
}

// TestValidate verifies the shape checks that can be done without a template set.
// Partial-name validation is Task 4's responsibility.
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
								ID:      "s-summary",
								Title:   "Summary",
								Partial: "section_kpis",
								VM:      struct{ Label string }{Label: "test"},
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
								ID:      "s-bad",
								Title:   "Bad Section",
								Partial: "section_table",
								VM:      map[string]any{"key": "value"},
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
								ID:      "",
								Title:   "No ID",
								Partial: "section_kpis",
								VM:      struct{}{},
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
								ID:      "s-dup",
								Title:   "First",
								Partial: "section_kpis",
								VM:      struct{}{},
							},
							{
								ID:      "s-dup",
								Title:   "Second",
								Partial: "section_table",
								VM:      struct{}{},
							},
						},
					},
				},
			},
			wantErr: true,
			errText: "s-dup",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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
