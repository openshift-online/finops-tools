package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/openshift-online/finops-tools/core/awshealth"
)

func TestUpcomingOwnerOutputKeepsEventsAccountsAndResources(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	result := upcomingFixture()
	result.OwnersIncluded = true
	result.Events[0].Accounts[0].OwnerEmail = "jdoe@redhat.com"
	for _, format := range []Format{FormatPrettyPrint, FormatJSON, FormatCSV} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteUpcomingLifecycleResult(&buf, format, result); err != nil {
				t.Fatal(err)
			}
			text := buf.String()
			for _, want := range []string{"jdoe@redhat.com", "event-1", "2027-01-15T12:30:00Z", "Upgrade this database", "111111111111", "arn:aws:rds:us-east-1:111111111111:db:production"} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q: %s", want, text)
				}
			}
			if strings.Contains(text, "\x1b") {
				t.Fatal("ANSI in nonterminal output:", text)
			}
			switch format {
			case FormatPrettyPrint:
				if !strings.Contains(text, "OWNER") || !strings.Contains(text, "STATUS") || !strings.Contains(text, "PENDING") {
					t.Fatal(text)
				}
			case FormatJSON:
				var decoded awshealth.Result
				if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || !decoded.OwnersIncluded || decoded.Events[0].Accounts[0].Resources[0].Status != "PENDING" {
					t.Fatal(decoded, err)
				}
			case FormatCSV:
				rows, err := csv.NewReader(&buf).ReadAll()
				if err != nil || len(rows) != 2 || len(rows[0]) != 22 {
					t.Fatal(rows, err)
				}
				header, row := rows[0], rows[1]
				if header[13] != "owner_email" || row[13] != "jdoe@redhat.com" || header[19] != "owner_error" || header[21] != "resource_status" || row[21] != "PENDING" {
					t.Fatal(rows)
				}
			}
		})
	}
}

func TestUpcomingOwnerOutputWithResolvedShowsOwnersAndStatuses(t *testing.T) {
	result := upcomingFixture()
	result.OwnersIncluded = true
	account := &result.Events[0].Accounts[0]
	account.OwnerEmail = "jdoe@redhat.com"
	account.Resources = append(account.Resources,
		awshealth.Resource{ResourceID: "resolved-db", Status: "RESOLVED"},
		awshealth.Resource{ResourceID: "unknown-status-db"},
	)
	for _, format := range []Format{FormatPrettyPrint, FormatCSV, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteUpcomingLifecycleResult(&buf, format, result); err != nil {
				t.Fatal(err)
			}
			switch format {
			case FormatPrettyPrint:
				for _, want := range []string{"OWNER", "STATUS", "jdoe@redhat.com", "PENDING", "RESOLVED", "Not reported"} {
					if !strings.Contains(buf.String(), want) {
						t.Fatalf("missing %q: %s", want, buf.String())
					}
				}
			case FormatCSV:
				rows, err := csv.NewReader(&buf).ReadAll()
				if err != nil || len(rows) != 4 {
					t.Fatal(rows, err)
				}
				owner, status := slices.Index(rows[0], "owner_email"), slices.Index(rows[0], "resource_status")
				if owner < 0 || status < 0 {
					t.Fatal(rows[0])
				}
				for i, want := range []string{"PENDING", "RESOLVED", ""} {
					if row := rows[i+1]; row[owner] != account.OwnerEmail || row[status] != want {
						t.Fatal(row)
					}
				}
			case FormatJSON:
				var decoded awshealth.Result
				if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || !decoded.OwnersIncluded || len(decoded.Events) != 1 || len(decoded.Events[0].Accounts) != 1 {
					t.Fatal(decoded, err)
				}
				got := decoded.Events[0].Accounts[0]
				if got.OwnerEmail != account.OwnerEmail || !slices.EqualFunc(got.Resources, account.Resources, func(a, b awshealth.Resource) bool { return a.Status == b.Status }) {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestUpcomingOwnerOutputPreservesMissingOwnersAndEmptyAccounts(t *testing.T) {
	result := upcomingFixture()
	result.OwnersIncluded, result.Complete = true, false
	result.Events[0].Accounts[0].OwnerError = "owner tag missing"
	result.Events[0].Accounts = append(result.Events[0].Accounts, awshealth.AffectedAccount{
		AccountID: "222222222222", OwnerEmail: "other@redhat.com", ResourcesComplete: false,
	})
	result.Events = append(result.Events, awshealth.Event{ARN: "public-event", AccountsComplete: true, Accounts: []awshealth.AffectedAccount{}})
	result.Warnings = []awshealth.Warning{{PayerAccountID: "123456789012", EventARN: "event-1", AccountID: "111111111111", Operation: "account_owner", Message: "owner tag missing"}}
	for _, format := range []Format{FormatPrettyPrint, FormatJSON, FormatCSV} {
		var buf bytes.Buffer
		if err := WriteUpcomingLifecycleResult(&buf, format, result); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"owner tag missing", "111111111111", "222222222222", "other@redhat.com", "public-event", "account_owner"} {
			if !strings.Contains(buf.String(), want) {
				t.Fatalf("format=%s missing %q: %s", format, want, buf.String())
			}
		}
		if format == FormatPrettyPrint && (!strings.Contains(buf.String(), "Unknown") || !strings.Contains(buf.String(), "Resource lookup incomplete") || !strings.Contains(buf.String(), "PENDING")) {
			t.Fatal(buf.String())
		}
		if format == FormatCSV {
			rows, err := csv.NewReader(&buf).ReadAll()
			if err != nil || len(rows) != 5 || rows[1][13] != "" || rows[1][19] != "owner tag missing" || rows[2][13] != "other@redhat.com" || rows[3][13] != "" {
				t.Fatal(rows, err)
			}
			status := slices.Index(rows[0], "resource_status")
			if status < 0 || rows[1][status] != "PENDING" || rows[2][status] != "" || rows[3][status] != "" || rows[4][status] != "" {
				t.Fatal(rows)
			}
		}
	}
}

func TestUpcomingOwnerOutputSanitizesOwnerFields(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	result := upcomingFixture()
	result.OwnersIncluded = true
	result.Events[0].Accounts[0].OwnerEmail = "\x1b[31mjdoe@redhat.com\x1b[0m"
	result.Events[0].Accounts[0].OwnerNote = "\x1b[31mOwner tag fallback\x1b[0m"
	var buf bytes.Buffer
	if err := WriteUpcomingLifecycleResult(&buf, FormatPrettyPrint, result); err != nil || strings.Contains(buf.String(), "\x1b") {
		t.Fatal(buf.String(), err)
	}
	result.Events[0].Accounts[0].OwnerEmail = "=formula"
	result.Events[0].Accounts[0].OwnerError = "=error"
	result.Events[0].Accounts[0].OwnerNote = "=note"
	buf.Reset()
	if err := WriteUpcomingLifecycleResult(&buf, FormatCSV, result); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || rows[1][13] != "'=formula" || rows[1][19] != "'=error" || rows[1][20] != "'=note" {
		t.Fatal(rows, err)
	}
}

func TestUpcomingOwnerFallbackNote(t *testing.T) {
	const note = "No operations contact; using account owner tag."
	result := upcomingFixture()
	result.OwnersIncluded = true
	result.Events[0].Accounts[0].OwnerEmail = "jdoe"
	result.Events[0].Accounts[0].OwnerNote = note
	// A repeated account should have a marker on each row and one shared footnote.
	result.Events[0].Accounts = append(result.Events[0].Accounts, result.Events[0].Accounts[0])
	for _, format := range []Format{FormatPrettyPrint, FormatJSON, FormatCSV} {
		var buf bytes.Buffer
		if err := WriteUpcomingLifecycleResult(&buf, format, result); err != nil {
			t.Fatal(err)
		}
		switch format {
		case FormatPrettyPrint:
			if strings.Count(buf.String(), note) != 1 || strings.Count(buf.String(), "jdoe *") != 2 || strings.Contains(buf.String(), "@redhat.com") {
				t.Fatal(buf.String())
			}
		case FormatJSON:
			var decoded awshealth.Result
			if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || decoded.Events[0].Accounts[0].OwnerNote != note || decoded.Events[0].Accounts[0].OwnerEmail != "jdoe" {
				t.Fatal(decoded, err)
			}
		case FormatCSV:
			rows, err := csv.NewReader(&buf).ReadAll()
			if err != nil || rows[0][20] != "owner_note" || rows[1][20] != note || rows[1][13] != "jdoe" {
				t.Fatal(rows, err)
			}
		}
	}
}
