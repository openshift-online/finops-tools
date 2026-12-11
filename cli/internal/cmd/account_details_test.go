package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/openshift-online/finops-tools/cli/internal/configstore"
	"github.com/openshift-online/finops-tools/core/accountreview"
	"github.com/spf13/cobra"
)

func TestValidateAccountDetailsSnowflakeAlias(t *testing.T) {
	t.Parallel()
	cfg := configstore.File{
		Snowflake: configstore.SnowflakeConfig{
			AccountAliases: map[string]configstore.SnowflakeAccount{
				"rhprod": {Account: "ORG-ACCT", Warehouse: "WH"},
			},
		},
	}
	if err := validateAccountDetailsSnowflakeAlias(cfg, "", false); err != nil {
		t.Fatalf("omitted alias: %v", err)
	}
	err := validateAccountDetailsSnowflakeAlias(cfg, "", true)
	if err == nil {
		t.Fatal("expected empty explicit alias error")
	}
	if !strings.Contains(err.Error(), "was set but is empty") {
		t.Fatalf("empty explicit alias error = %v", err)
	}
	err = validateAccountDetailsSnowflakeAlias(cfg, "   ", true)
	if err == nil {
		t.Fatal("expected blank explicit alias error")
	}
	if err := validateAccountDetailsSnowflakeAlias(cfg, "rhprod", true); err != nil {
		t.Fatalf("known alias: %v", err)
	}
	err = validateAccountDetailsSnowflakeAlias(cfg, "missing", true)
	if err == nil {
		t.Fatal("expected unknown alias error")
	}
	if !strings.Contains(err.Error(), "unknown snowflake account alias") {
		t.Fatalf("error = %v", err)
	}
	noWH := configstore.File{
		Snowflake: configstore.SnowflakeConfig{
			AccountAliases: map[string]configstore.SnowflakeAccount{
				"nowh": {Account: "ORG-ACCT"},
			},
		},
	}
	err = validateAccountDetailsSnowflakeAlias(noWH, "nowh", true)
	if err == nil {
		t.Fatal("expected warehouse error")
	}
	noAcct := configstore.File{
		Snowflake: configstore.SnowflakeConfig{
			AccountAliases: map[string]configstore.SnowflakeAccount{
				"noacct": {Warehouse: "WH"},
			},
		},
	}
	err = validateAccountDetailsSnowflakeAlias(noAcct, "noacct", true)
	if err == nil {
		t.Fatal("expected account identifier error")
	}
	if !strings.Contains(err.Error(), "no account identifier") {
		t.Fatalf("error = %v", err)
	}
}

func TestValidateAccountDetailsSendFlags(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		send       bool
		yes        bool
		prefix     string
		groupBySet bool
		wantFail   bool
	}{
		{name: "plan only", send: false, yes: false, prefix: ""},
		{name: "send owners", send: true, yes: true, prefix: ""},
		{name: "send redirect", send: true, yes: false, prefix: "finops"},
		{name: "send missing mode", send: true, yes: false, prefix: "", wantFail: true},
		{name: "yes without send", send: false, yes: true, prefix: "", wantFail: true},
		{name: "redirect without send", send: false, yes: false, prefix: "finops", wantFail: true},
		{name: "group-by without send", send: false, groupBySet: true, wantFail: true},
		{name: "group-by with send", send: true, yes: true, groupBySet: true},
		{name: "yes and redirect", send: true, yes: true, prefix: "finops", wantFail: true},
		{name: "crlf prefix", send: true, yes: false, prefix: "finops\r\nBcc:x", wantFail: true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateAccountDetailsSendFlags(tc.send, tc.yes, tc.prefix, tc.groupBySet)
			if tc.wantFail && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantFail && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestAccountDetailsAfterSummary(t *testing.T) {
	t.Parallel()

	writeErr := errors.New("write failed")
	sendFailed := []accountreview.DeliveryResult{{Status: accountreview.StatusSendFailed}}
	twoFailed := []accountreview.DeliveryResult{
		{Status: accountreview.StatusSendFailed},
		{Status: accountreview.StatusSent},
		{Status: accountreview.StatusSendFailed},
	}

	cases := []struct {
		name       string
		summaryErr error
		results    []accountreview.DeliveryResult
		wantErr    error
		wantMsg    string
	}{
		{name: "summary write error with send failures", summaryErr: writeErr, results: sendFailed, wantErr: writeErr},
		{name: "summary write error with no send failures", summaryErr: writeErr, results: []accountreview.DeliveryResult{{Status: accountreview.StatusSent}}, wantErr: writeErr},
		{name: "zero failures sent", results: []accountreview.DeliveryResult{{Status: accountreview.StatusSent}}},
		{name: "zero failures planned", results: []accountreview.DeliveryResult{{Status: accountreview.StatusPlanned}}},
		{name: "owner not found is not send failure", results: []accountreview.DeliveryResult{{Status: accountreview.StatusOwnerNotFound}}},
		{name: "invalid owner is not send failure", results: []accountreview.DeliveryResult{{Status: accountreview.StatusInvalidOwner}}},
		{name: "skipped is not send failure", results: []accountreview.DeliveryResult{{Status: accountreview.StatusSkipped}}},
		{name: "nil results"},
		{name: "one send failed", results: sendFailed, wantMsg: "1 notification failed to send"},
		{name: "two send failed", results: twoFailed, wantMsg: "2 notifications failed to send"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := accountDetailsAfterSummary(tc.summaryErr, tc.results)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantMsg {
				t.Fatalf("error = %v, want %q", err, tc.wantMsg)
			}
		})
	}
}

func TestWriteAccountDetailsDeliverySummaryCounts(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	tests := []struct {
		name                           string
		statuses                       []accountreview.DeliveryStatus
		planned, sent, failed, skipped int
	}{
		{name: "empty"},
		{
			name:     "planned",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusPlanned},
			planned:  1,
		},
		{
			name:     "sent",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusSent},
			sent:     1,
		},
		{
			name:     "owner not found",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusOwnerNotFound},
			failed:   1,
		},
		{
			name:     "invalid owner",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusInvalidOwner},
			failed:   1,
		},
		{
			name:     "send failed",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusSendFailed},
			failed:   1,
		},
		{
			name:     "skipped",
			statuses: []accountreview.DeliveryStatus{accountreview.StatusSkipped},
			skipped:  1,
		},
		{
			name: "planned failed and skipped",
			statuses: []accountreview.DeliveryStatus{
				accountreview.StatusPlanned,
				accountreview.StatusOwnerNotFound,
				accountreview.StatusSkipped,
			},
			planned: 1, failed: 1, skipped: 1,
		},
		{
			name: "mixed with distinct repeated counts",
			statuses: []accountreview.DeliveryStatus{
				accountreview.StatusPlanned,
				accountreview.StatusSent,
				accountreview.StatusOwnerNotFound,
				accountreview.StatusSkipped,
				accountreview.StatusSent,
				accountreview.StatusInvalidOwner,
				accountreview.StatusSkipped,
				accountreview.StatusPlanned,
				accountreview.StatusSendFailed,
				accountreview.StatusSkipped,
				accountreview.StatusSent,
				accountreview.StatusSendFailed,
				accountreview.StatusSkipped,
				accountreview.StatusSkipped,
			},
			planned: 2, sent: 3, failed: 4, skipped: 5,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			results := make([]accountreview.DeliveryResult, len(tc.statuses))
			for i, status := range tc.statuses {
				results[i] = accountreview.DeliveryResult{Status: status}
			}
			var buf strings.Builder
			if err := writeAccountDetailsDeliverySummary(&buf, results); err != nil {
				t.Fatalf("writeAccountDetailsDeliverySummary() error = %v", err)
			}
			lines := strings.Split(buf.String(), "\n")
			for i := range lines {
				lines[i] = strings.Join(strings.Fields(lines[i]), " ")
			}
			for _, want := range []string{
				fmt.Sprintf("Planned: %d", tc.planned),
				fmt.Sprintf("Sent: %d", tc.sent),
				fmt.Sprintf("Failed: %d", tc.failed),
				fmt.Sprintf("Skipped: %d", tc.skipped),
			} {
				if !slices.Contains(lines, want) {
					t.Errorf("missing summary line %q:\n%s", want, buf.String())
				}
			}
		})
	}
}

func TestRunAccountDetailsRequiresSelection(t *testing.T) {
	t.Cleanup(func() {
		detailsSend = false
		detailsYes = false
		detailsRedirectPrefix = ""
		detailsAccount = ""
		detailsPayer = ""
		detailsOutput = ""
	})

	cmd := &cobra.Command{}
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := runAccountDetails(cmd, nil)
	if err == nil {
		t.Fatal("expected error without account selection")
	}
}

func TestAccountDetailsHasNoNotifyOwnerAlias(t *testing.T) {
	if len(accountDetailsCmd.Aliases) != 0 {
		t.Fatalf("aliases = %v, want none", accountDetailsCmd.Aliases)
	}
	cmd, args, err := accountCmd.Find([]string{"notify-owner"})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if cmd == accountDetailsCmd || cmd.Name() == "notify-owner" {
		t.Fatalf("notify-owner should not resolve, got %q args=%v", cmd.Name(), args)
	}
}

func TestAccountDetailsFormatFlagAllowsCSV(t *testing.T) {
	flag := accountDetailsCmd.Flags().Lookup("format")
	if flag == nil {
		t.Fatal("missing --format")
	}
	if !strings.Contains(flag.Usage, "csv") {
		t.Fatalf("format help = %q", flag.Usage)
	}
	if accountDetailsCmd.Flags().Lookup("output") == nil {
		t.Fatal("missing --output")
	}
}

func TestAccountReviewBuildHookRejectsMissingTargets(t *testing.T) {
	if accountReviewBuild == nil {
		t.Fatal("accountReviewBuild is nil")
	}
	_, err := accountReviewBuild(context.Background(), accountreview.BuildInput{})
	const want = "at least one account target is required"
	if err == nil || err.Error() != want {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestCachedConfigLoaderCallsOnce(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	load := cachedConfigLoader(func(context.Context) (aws.Config, error) {
		calls.Add(1)
		return aws.Config{Region: "us-east-1"}, nil
	})
	cfg1, err := load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg2, err := load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	if cfg1.Region != "us-east-1" || cfg2.Region != "us-east-1" {
		t.Fatalf("cfg = %+v / %+v", cfg1, cfg2)
	}
}

func TestCachedConfigLoaderCachesError(t *testing.T) {
	t.Parallel()
	want := errors.New("assume-role denied")
	var calls atomic.Int32
	load := cachedConfigLoader(func(context.Context) (aws.Config, error) {
		calls.Add(1)
		return aws.Config{}, want
	})
	_, err1 := load(context.Background())
	_, err2 := load(context.Background())
	if !errors.Is(err1, want) || !errors.Is(err2, want) {
		t.Fatalf("err1=%v err2=%v", err1, err2)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestValidateAccountDetailsEmailTemplateFlags(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		send    bool
		flags   accountDetailsEmailTemplateFlags
		wantMsg string
	}{
		{name: "nothing set without send", send: false},
		{name: "nothing set with send", send: true},
		{
			name:    "intro without send",
			send:    false,
			flags:   accountDetailsEmailTemplateFlags{intro: "hi", introSet: true},
			wantMsg: "--email-intro requires --send",
		},
		{
			name:    "deadline without send",
			send:    false,
			flags:   accountDetailsEmailTemplateFlags{deadline: "by {date}", deadlineSet: true},
			wantMsg: "--email-deadline requires --send",
		},
		{
			name:    "email-reply-by-days without send",
			send:    false,
			flags:   accountDetailsEmailTemplateFlags{replyByDays: 14, replyByDaysSet: true},
			wantMsg: "--email-reply-by-days requires --send",
		},
		{
			name:    "blank subject prefix",
			send:    true,
			flags:   accountDetailsEmailTemplateFlags{subjectPrefix: "  ", subjectPrefixSet: true},
			wantMsg: "--email-subject-prefix was set but is empty",
		},
		{
			name:    "blank email option",
			send:    true,
			flags:   accountDetailsEmailTemplateFlags{options: []string{"Keep", " "}, optionsSet: true},
			wantMsg: "--email-option was set but is empty",
		},
		{
			name: "email-reply-by-days without deadline",
			send: true,
			flags: accountDetailsEmailTemplateFlags{
				replyByDays: 14, replyByDaysSet: true,
			},
			wantMsg: "--email-reply-by-days requires --email-deadline",
		},
		{
			name: "email-reply-by-days not positive",
			send: true,
			flags: accountDetailsEmailTemplateFlags{
				deadline: "by {date}", deadlineSet: true,
				replyByDays: 0, replyByDaysSet: true,
			},
			wantMsg: "--email-reply-by-days must be positive",
		},
		{
			name:    "unknown intro placeholder",
			send:    true,
			flags:   accountDetailsEmailTemplateFlags{intro: "review {acount}", introSet: true},
			wantMsg: "unknown placeholder {acount} in email intro (supported: account, account_id, count)",
		},
		{
			name:    "unknown deadline placeholder",
			send:    true,
			flags:   accountDetailsEmailTemplateFlags{deadline: "by {data}", deadlineSet: true},
			wantMsg: "unknown placeholder {data} in email deadline (supported: date)",
		},
		{
			name: "full valid set",
			send: true,
			flags: accountDetailsEmailTemplateFlags{
				subjectPrefix: "X: ", subjectPrefixSet: true,
				actionTitle: "T", actionTitleSet: true,
				intro: "{account}", introSet: true,
				options: []string{"Keep"}, optionsSet: true,
				deadline: "by {date}", deadlineSet: true,
				replyByDays: 21, replyByDaysSet: true,
			},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := validateAccountDetailsEmailTemplateFlags(tc.send, tc.flags)
			if tc.wantMsg == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantMsg {
				t.Fatalf("error = %v, want %q", err, tc.wantMsg)
			}
		})
	}
}

func TestAccountDetailsEmailTemplateFlagsRegistered(t *testing.T) {
	for _, name := range []string{"email-subject-prefix", "email-action-title", "email-intro", "email-option", "email-deadline", "email-reply-by-days"} {
		if accountDetailsCmd.Flags().Lookup(name) == nil {
			t.Fatalf("missing --%s", name)
		}
	}
}
