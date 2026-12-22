package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/openshift-online/finops-tools/core/cost"
)

// TestCostsReportMarshalAllowlistsAccounts verifies the marshal-time DTO
// (R-7.3): json.Marshal(CostsReport) emits only the allowed AccountTarget
// fields for each Accounts entry — never AWSConfig or any other field added
// to AccountTarget later — while the rest of the report serialises at full
// precision under its existing keys.
func TestCostsReportMarshalAllowlistsAccounts(t *testing.T) {
	r := CostsReport{
		GeneratedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		StartDate:   "2026-11-01",
		EndDate:     "2026-12-01",
		Currency:    "USD",
		Metric:      cost.MetricNetAmortized,
		Total:       1234.5678901234,
		ByAccount:   []cost.CostBreakdownItem{{Account: "111111111111", Amount: 1000.25}},
		Accounts: []cost.AccountTarget{
			{
				AccountID:        "111111111111",
				DisplayName:      "Prod payer",
				DisplayAlias:     "prod",
				ScopeAccountOnly: true,
				// Populated so the assertions below prove the DTO drops
				// AWSConfig by projection, not because the field happened
				// to be zero. A zero value would pass even without
				// MarshalJSON: aws.Config's own json tag would suppress
				// it anyway.
				AWSConfig: awsConfigWithCredentials(),
			},
			{AccountID: "222222222222", PayerAccountID: "111111111111", DisplayAlias: "app-sre"},
		},
	}

	b, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	doc := string(b)

	// The allowlist fields, under the keys AccountTarget itself uses.
	for _, want := range []string{
		`"AccountID":"111111111111"`,
		`"PayerAccountID":"111111111111"`,
		`"DisplayName":"Prod payer"`,
		`"DisplayAlias":"prod"`,
		`"ScopeAccountOnly":true`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("marshalled report is missing %s", want)
		}
	}

	// AWSConfig must be unreachable: no key, and no credentials even though
	// the fixture carries them. This asserts the DTO projection, not the
	// json:"-" tag on AccountTarget.AWSConfig (which guards other marshal
	// paths and stays in place).
	if strings.Contains(doc, "AWSConfig") {
		t.Error("marshalled report carries an AWSConfig key")
	}
	if strings.Contains(doc, "Credentials") || strings.Contains(doc, "credentials") {
		t.Error("marshalled report carries credentials")
	}

	// Full precision on the numeric fields (R-7.2).
	if !strings.Contains(doc, `"Total":1234.5678901234`) {
		t.Errorf("Total was not serialised at full precision: %s", doc)
	}
	if !strings.Contains(doc, `"amount":1000.25`) {
		t.Errorf("breakdown amount was not serialised at full precision: %s", doc)
	}

	// Field names match today's tag-less keys, and GeneratedAt keeps the
	// default time.Time encoding.
	if !strings.Contains(doc, `"GeneratedAt":"2026-12-01T00:00:00Z"`) {
		t.Errorf("GeneratedAt lost its default encoding: %s", doc)
	}
	for _, key := range []string{`"StartDate":"2026-11-01"`, `"Metric":"NetAmortizedCost"`, `"ByAccount":[`, `"Accounts":[`} {
		if !strings.Contains(doc, key) {
			t.Errorf("marshalled report lost key %s", key)
		}
	}

	// Round-trip: the JSON a reader downloads parses as an object with the
	// accounts present.
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("round-trip unmarshal: %v", err)
	}
	accounts, ok := back["Accounts"].([]any)
	if !ok || len(accounts) != 2 {
		t.Fatalf("Accounts = %v, want 2 entries", back["Accounts"])
	}
	first, ok := accounts[0].(map[string]any)
	if !ok {
		t.Fatalf("Accounts[0] = %v, want an object", accounts[0])
	}
	if len(first) != 5 {
		t.Errorf("Accounts[0] has %d keys (%v), want exactly the 5 allowlisted fields", len(first), first)
	}
}

// awsConfigWithCredentials returns a non-zero aws.Config carrying a static
// credential, so the allowlist test exercises a populated AWSConfig rather
// than a zero value that would marshal away even without the DTO.
func awsConfigWithCredentials() aws.Config {
	return aws.Config{
		Region:      "us-east-1",
		Credentials: credentials.NewStaticCredentialsProvider("AKIAFixtureNotReal", "fixture-secret", "fixture-token"),
	}
}

// TestCostsReportMarshalEmptyAccountsKeepsSliceEncoding pins the nil-vs-empty
// distinction the DTO preserves: nil Accounts encodes as null and a non-nil
// empty slice encodes as [].
func TestCostsReportMarshalEmptyAccountsKeepsSliceEncoding(t *testing.T) {
	nilAccounts, err := json.Marshal(CostsReport{Metric: cost.MetricNetAmortized})
	if err != nil {
		t.Fatalf("Marshal nil Accounts: %v", err)
	}
	if !strings.Contains(string(nilAccounts), `"Accounts":null`) {
		t.Errorf("nil Accounts = %s, want null", nilAccounts)
	}

	emptyAccounts, err := json.Marshal(CostsReport{
		Metric:   cost.MetricNetAmortized,
		Accounts: []cost.AccountTarget{},
	})
	if err != nil {
		t.Fatalf("Marshal empty Accounts: %v", err)
	}
	if !strings.Contains(string(emptyAccounts), `"Accounts":[]`) {
		t.Errorf("empty Accounts = %s, want []", emptyAccounts)
	}
}
