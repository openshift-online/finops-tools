package output

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"

	"github.com/openshift-online/finops-tools/core/accountreview"
	"github.com/openshift-online/finops-tools/core/extendedsupport"
)

func TestExtendedSupportOwnersKeepCostsResourcesAndFallbackNotes(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	const note = "No operations contact; using account owner tag."
	result := fixtureExtendedSupportResult()
	for _, id := range []string{"222222222222", "333333333333"} {
		record := result.Records[0]
		record.AccountID, record.ResourceID = id, "db-"+id
		result.Records = append(result.Records, record)
		result.Summary.ByAccount = append(result.Summary.ByAccount, extendedsupport.AccountSummary{AccountID: id, Count: 1})
	}
	result.Summary.TotalCount, result.Summary.ByService[0].Count = 3, 3
	amount := 42.5
	result.Summary.Costs = &extendedsupport.ListCostSummary{Metric: "NetUnblendedCost"}
	result.Summary.ByAccount[0].SupportCost = &extendedsupport.SupportCharges{Amount: &amount, Currency: "USD"}
	result.Summary.OwnersIncluded = true
	result.Summary.AccountOwners = map[string]accountreview.OwnerContact{
		"111111111111": {OwnerEmail: "ops@example.com"},
		"222222222222": {OwnerEmail: "jdoe", OwnerNote: note},
		"333333333333": {OwnerError: "contact access denied"},
		"444444444444": {OwnerEmail: "gap-ops@example.com"},
	}
	result.Summary.BillingSelection = &extendedsupport.BillingSelection{SelectedAccounts: []extendedsupport.BillingSelectedAccount{{AccountID: "222222222222", UsageTypes: []string{"ExtendedSupport"}}}}
	result.Summary.ChargesWithoutFindings = &extendedsupport.ChargesWithoutFindingsSummary{Accounts: []extendedsupport.AccountChargesWithoutFindings{{AccountID: "444444444444", Amount: 7.25, Currency: "USD"}}}
	result.Summary.SkippedAccounts = []extendedsupport.AccountWarning{{AccountID: "333333333333", Message: "scan failed"}}
	result.Summary.UnclassifiedResources = []extendedsupport.ResourceWarning{{AccountID: "222222222222", ResourceID: "db-unknown", Message: "unknown version"}}
	result.Summary.PastExtendedSupportResources = result.Records[:1]
	for _, format := range []Format{FormatPrettyPrint, FormatJSON, FormatCSV} {
		t.Run(string(format), func(t *testing.T) {
			var buf bytes.Buffer
			if err := WriteExtendedSupportListResult(&buf, format, result); err != nil {
				t.Fatal(err)
			}
			text := buf.String()
			for _, want := range []string{"ops@example.com", "jdoe", "db-old", "111111111111", "contact access denied", note} {
				if !strings.Contains(text, want) {
					t.Fatalf("missing %q: %s", want, text)
				}
			}
			if strings.Contains(text, "jdoe@redhat.com") || strings.Contains(text, "\x1b") {
				t.Fatal(text)
			}
			switch format {
			case FormatPrettyPrint:
				for _, heading := range []string{"\nBy account\n", "\nAccounts selected for scanning", "\nSkipped accounts\n", "\nSupport status unknown\n", "\nRecent charges with unknown", "\nPast extended support\n", "\nResources in extended support\n"} {
					_, after, found := strings.Cut(text, heading)
					if !found || !strings.Contains(strings.Split(after, "\n\n")[0], "OWNER") {
						t.Fatalf("missing owner column in %q: %s", heading, text)
					}
				}
				if !strings.Contains(text, "USD 42.50") || !strings.Contains(text, "gap-ops@example.com") || !strings.Contains(text, "Unknown") || strings.Count(text, note) != 1 {
					t.Fatal(text)
				}
			case FormatJSON:
				var decoded extendedsupport.Result
				if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil || !decoded.Summary.OwnersIncluded || len(decoded.Records) != 3 || decoded.Summary.TotalCount != 3 {
					t.Fatal(decoded, err)
				}
				if decoded.Summary.AccountOwners["222222222222"].OwnerNote != note || *decoded.Summary.ByAccount[0].SupportCost.Amount != 42.5 {
					t.Fatal(decoded.Summary)
				}
			case FormatCSV:
				rows, err := csv.NewReader(&buf).ReadAll()
				if err != nil || len(rows) != 4 || rows[0][12] != "owner_email" || rows[0][14] != "owner_note" || rows[1][12] != "ops@example.com" || rows[2][12] != "jdoe" || rows[2][14] != note || rows[3][13] != "contact access denied" {
					t.Fatal(rows, err)
				}
			}
		})
	}
}

func TestExtendedSupportOwnersAbsentUnlessRequested(t *testing.T) {
	for _, format := range []Format{FormatPrettyPrint, FormatJSON, FormatCSV} {
		var buf bytes.Buffer
		if err := WriteExtendedSupportListResult(&buf, format, fixtureExtendedSupportResult()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), "OWNER") || strings.Contains(buf.String(), "owner_email") || strings.Contains(buf.String(), "account_owners") {
			t.Fatal(buf.String())
		}
	}
}

func TestExtendedSupportOwnerWarningsWithoutResourcesAndSanitization(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	result := extendedsupport.Result{Summary: extendedsupport.Summary{
		OwnersIncluded: true,
		AccountOwners: map[string]accountreview.OwnerContact{"111111111111": {
			OwnerError: "\x1b[31mcontact denied\x1b[0m", OwnerNote: "\x1b[31mfallback note\x1b[0m",
		}},
	}}
	var buf bytes.Buffer
	if err := WriteExtendedSupportListResult(&buf, FormatPrettyPrint, result); err != nil || !strings.Contains(buf.String(), "contact denied") || !strings.Contains(buf.String(), "fallback note") || strings.Contains(buf.String(), "\x1b") {
		t.Fatal(buf.String(), err)
	}
	result.Records = fixtureExtendedSupportResult().Records
	result.Summary.AccountOwners["111111111111"] = accountreview.OwnerContact{OwnerEmail: "=owner", OwnerError: "=error", OwnerNote: "=note"}
	buf.Reset()
	if err := WriteExtendedSupportListResult(&buf, FormatCSV, result); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(&buf).ReadAll()
	if err != nil || rows[1][12] != "'=owner" || rows[1][13] != "'=error" || rows[1][14] != "'=note" {
		t.Fatal(rows, err)
	}
}
