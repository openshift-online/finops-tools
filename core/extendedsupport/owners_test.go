package extendedsupport

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	coreaccount "github.com/openshift-online/finops-tools/core/account"
	"github.com/openshift-online/finops-tools/core/accountreview"
	"github.com/openshift-online/finops-tools/core/cost"
)

func TestListOwnersReusePayerCredentialsAndPreserveCosts(t *testing.T) {
	const payer = "123456789012"
	amount := 25.5
	charges := &SupportCharges{Amount: &amount, Currency: "USD"}
	input := Result{
		Records: []Record{{AccountID: "111111111111", ResourceID: "db-one"}, {AccountID: "111111111111", ResourceID: "db-two"}, {AccountID: "222222222222", ResourceID: "cluster"}},
		Summary: Summary{TotalCount: 3, Costs: &ListCostSummary{Metric: "NetUnblendedCost"}, ByAccount: []AccountSummary{{AccountID: "111111111111", Count: 2, SupportCost: charges}}},
	}
	q := ListOwnerQuery{Workers: 1, Targets: []cost.AccountTarget{
		{AccountID: "111111111111", PayerAccountID: payer},
		{AccountID: "222222222222", PayerAccountID: payer},
		{AccountID: "333333333333"}, // direct account, including when it has no findings
		{AccountID: "111111111111", PayerAccountID: payer},
	}}
	var loaded, queried []string
	q.LoadConfig = func(_ context.Context, id string) (aws.Config, error) {
		loaded = append(loaded, id)
		return aws.Config{Region: id}, nil
	}
	q.Resolver = accountreview.OwnerContactResolver{
		GetOperationsContactEmail: func(_ context.Context, cfg aws.Config, id string) (string, error) {
			queried = append(queried, id)
			switch id {
			case "111111111111", "222222222222":
				if cfg.Region != payer {
					t.Fatal("loaded member discovery credentials:", cfg.Region)
				}
			case "":
				if cfg.Region != "333333333333" {
					t.Fatal("wrong direct-account credentials:", cfg.Region)
				}
			default:
				t.Fatal("unexpected account:", id)
			}
			if id == "222222222222" {
				return "", coreaccount.ErrOperationsContactNotFound
			}
			return "ops@example.com", nil
		},
		ListTags: func(_ context.Context, cfg aws.Config, id string) ([]coreaccount.Tag, error) {
			if cfg.Region != payer || id != "222222222222" {
				t.Fatal("unexpected tag lookup:", cfg.Region, id)
			}
			return []coreaccount.Tag{{Key: "owner", Value: "Platform Team"}}, nil
		},
	}
	result, err := EnrichListOwners(context.Background(), q, input)
	if err != nil || !result.Summary.OwnersIncluded || len(result.Summary.AccountOwners) != 3 || !reflect.DeepEqual(loaded, []string{payer, "333333333333"}) || len(queried) != 3 {
		t.Fatal(result.Summary, loaded, queried, err)
	}
	if !reflect.DeepEqual(result.Records, input.Records) || result.Summary.TotalCount != 3 || result.Summary.Costs.Metric != "NetUnblendedCost" || *result.Summary.ByAccount[0].SupportCost.Amount != 25.5 {
		t.Fatal("owner enrichment changed inventory or charges:", result)
	}
	if result.Summary.AccountOwners["111111111111"].OwnerEmail != "ops@example.com" || result.Summary.AccountOwners["333333333333"].OwnerEmail != "ops@example.com" {
		t.Fatal(result.Summary.AccountOwners)
	}
	fallback := result.Summary.AccountOwners["222222222222"]
	if fallback.OwnerEmail != "Platform Team" || fallback.OwnerError != "" || fallback.OwnerNote != "No operations contact; using account owner tag." {
		t.Fatal(fallback)
	}
}

func TestListOwnerFailuresKeepOtherContactsAndFindings(t *testing.T) {
	q := ListOwnerQuery{Workers: 1, Targets: []cost.AccountTarget{
		{AccountID: "111111111111", PayerAccountID: "123456789012"},
		{AccountID: "222222222222", PayerAccountID: "987654321098"},
		{AccountID: "333333333333", PayerAccountID: "987654321098"},
		{AccountID: "444444444444", PayerAccountID: "123456789012"},
	}}
	loads := make(map[string]int)
	q.LoadConfig = func(_ context.Context, id string) (aws.Config, error) {
		loads[id]++
		if id == "987654321098" {
			return aws.Config{}, errors.New("session expired")
		}
		return aws.Config{}, nil
	}
	q.Resolver.GetOperationsContactEmail = func(_ context.Context, _ aws.Config, id string) (string, error) {
		if id == "111111111111" {
			return "", errors.New("contact access denied")
		}
		if id != "444444444444" {
			t.Fatal("queried contact after credential failure:", id)
		}
		return "ops@example.com", nil
	}
	q.Resolver.ListTags = func(context.Context, aws.Config, string) ([]coreaccount.Tag, error) {
		t.Fatal("permission failure triggered fallback")
		return nil, nil
	}
	input := Result{Records: []Record{{AccountID: "111111111111", ResourceID: "db-old"}}, Summary: Summary{TotalCount: 1}}
	result, err := EnrichListOwners(context.Background(), q, input)
	if err != nil || len(result.Records) != 1 || result.Summary.TotalCount != 1 || loads["987654321098"] != 1 || len(result.Summary.AccountOwners) != 4 {
		t.Fatal(result, loads, err)
	}
	for id, contact := range result.Summary.AccountOwners {
		switch id {
		case "111111111111":
			if !strings.Contains(contact.OwnerError, "contact access denied") {
				t.Fatal(contact)
			}
		case "444444444444":
			if contact.OwnerEmail != "ops@example.com" || contact.OwnerError != "" {
				t.Fatal(contact)
			}
		default:
			if !strings.Contains(contact.OwnerError, "session expired") {
				t.Fatal(contact)
			}
		}
	}
}

func TestListOwnersEmptyAndCanceled(t *testing.T) {
	result, err := EnrichListOwners(context.Background(), ListOwnerQuery{LoadConfig: func(context.Context, string) (aws.Config, error) {
		t.Fatal("empty list loaded credentials")
		return aws.Config{}, nil
	}}, Result{})
	if err != nil || !result.Summary.OwnersIncluded || len(result.Summary.AccountOwners) != 0 {
		t.Fatal(result, err)
	}
	for _, failure := range []error{context.Canceled, context.DeadlineExceeded} {
		q := ListOwnerQuery{Targets: []cost.AccountTarget{{AccountID: "111111111111"}}}
		q.LoadConfig = func(context.Context, string) (aws.Config, error) { return aws.Config{}, failure }
		if _, err := EnrichListOwners(context.Background(), q, Result{}); !errors.Is(err, failure) {
			t.Fatal(err)
		}
		q.LoadConfig = nil
		q.Resolver.GetOperationsContactEmail = func(context.Context, aws.Config, string) (string, error) { return "", failure }
		if _, err := EnrichListOwners(context.Background(), q, Result{}); !errors.Is(err, failure) {
			t.Fatal(err)
		}
	}
}
