// report_exec_summary_test.go tests exec-summary CLI selection validation and payer target wiring.
package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/openshift-online/finops-tools/core/cost"
	"github.com/spf13/cobra"
)

func newExecSummaryTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "create"}
	addPeriodFlags(cmd)
	return cmd
}

func TestValidateExecSummarySelection(t *testing.T) {
	cmd := newExecSummaryTestCmd()

	if err := validateExecSummarySelection(cmd, costTargetSelector{}); err == nil {
		t.Error("missing --payer should fail")
	}
	if err := validateExecSummarySelection(cmd, costTargetSelector{PayerAliases: []string{"example-payer"}}); err != nil {
		t.Errorf("payer-only selection should pass: %v", err)
	}
	if err := validateExecSummarySelection(cmd, costTargetSelector{PayerAliases: []string{"example-payer"}, Aliases: []string{"quay"}}); err == nil {
		t.Error("--account-alias with --payer should fail")
	}
	if err := validateExecSummarySelection(cmd, costTargetSelector{PayerAliases: []string{"example-payer"}, TagKey: "env"}); err == nil {
		t.Error("--tag with --payer should fail")
	}
	if err := validateExecSummarySelection(cmd, costTargetSelector{PayerAliases: []string{"payer-a", "payer-b"}}); err == nil {
		t.Error("multiple --payer values should fail until multi-payer support lands")
	}
}

func TestValidateExecSummarySelectionPeriodFlags(t *testing.T) {
	daysCmd := newExecSummaryTestCmd()
	if err := daysCmd.Flags().Set("days", "30"); err != nil {
		t.Fatal(err)
	}
	if err := validateExecSummarySelection(daysCmd, costTargetSelector{PayerAliases: []string{"example-payer"}}); err == nil {
		t.Error("--days should fail for exec-summary")
	}

	fromCmd := newExecSummaryTestCmd()
	if err := fromCmd.Flags().Set("from", "2026-01-01"); err != nil {
		t.Fatal(err)
	}
	if err := validateExecSummarySelection(fromCmd, costTargetSelector{PayerAliases: []string{"example-payer"}}); err == nil {
		t.Error("--from should fail for exec-summary")
	}

	monthsCmd := newExecSummaryTestCmd()
	if err := monthsCmd.Flags().Set("months", "3"); err != nil {
		t.Fatal(err)
	}
	if err := validateExecSummarySelection(monthsCmd, costTargetSelector{PayerAliases: []string{"example-payer"}}); err != nil {
		t.Errorf("--months should be allowed for exec-summary: %v", err)
	}
}

func execSummaryMemberTargetsFixture(payer string) []cost.AccountTarget {
	return []cost.AccountTarget{
		{AccountID: "111111111111", PayerAccountID: payer, DisplayName: "Member A"},
		{AccountID: "222222222222", PayerAccountID: payer, DisplayName: "Member B"},
	}
}

func TestBuildExecSummaryTargetsPrependsPayer(t *testing.T) {
	payer := "123456789012"
	targets := buildExecSummaryTargets(payer, "example-payer", execSummaryMemberTargetsFixture(payer))

	if len(targets) != 3 {
		t.Fatalf("targets = %d, want 3", len(targets))
	}
	first := targets[0]
	if first.AccountID != payer {
		t.Errorf("first target = %s, want payer %s", first.AccountID, payer)
	}
	if first.IsLinked() {
		t.Error("payer target must not be linked")
	}
	if first.DisplayAlias != "example-payer" {
		t.Errorf("payer display alias = %q, want example-payer", first.DisplayAlias)
	}
	for i, tgt := range targets[1:] {
		if !tgt.IsLinked() || tgt.PayerAccountID != payer {
			t.Errorf("member target %d = %+v, want linked to %s", i, tgt, payer)
		}
	}
}

func TestBuildExecSummaryTargetsPayerOnly(t *testing.T) {
	targets := buildExecSummaryTargets("123456789012", "example-payer", nil)
	if len(targets) != 1 || targets[0].AccountID != "123456789012" {
		t.Fatalf("targets = %+v, want single payer target", targets)
	}
}

// TestReportCreateHelpShowsExecSummary ensures the template is discoverable in CLI help.
func TestReportCreateHelpShowsExecSummary(t *testing.T) {
	previousOut := reportCreateCmd.OutOrStdout()
	previousErr := reportCreateCmd.ErrOrStderr()
	t.Cleanup(func() {
		reportCreateCmd.SetOut(previousOut)
		reportCreateCmd.SetErr(previousErr)
	})

	var out bytes.Buffer
	reportCreateCmd.SetOut(&out)
	reportCreateCmd.SetErr(&out)
	if err := reportCreateCmd.Help(); err != nil {
		t.Fatal(err)
	}
	const want = "finops report create exec-summary --payer rh-control"
	if !strings.Contains(out.String(), want) {
		t.Fatalf("help missing %q:\n%s", want, out.String())
	}
}

func TestExecSummaryMonthsOnlyWhenFlagChanged(t *testing.T) {
	cmd := newExecSummaryTestCmd()
	if got := execSummaryMonthsFromFlags(cmd, 12); got != 0 {
		t.Errorf("unchanged flag: months = %d, want 0 (template default)", got)
	}
	if err := cmd.Flags().Set("months", "3"); err != nil {
		t.Fatal(err)
	}
	if got := execSummaryMonthsFromFlags(cmd, 3); got != 3 {
		t.Errorf("changed flag: months = %d, want 3", got)
	}
}
