package report

import (
	"encoding/json"
	"time"

	"github.com/openshift-online/finops-tools/core/cost"
)

// exportedAccount is the allowlist DTO for one Accounts entry in the source
// JSON a costs report embeds (R-7.3). It is deliberately NOT cost.AccountTarget:
// that struct carries live AWS credentials in AWSConfig, so the report marshals
// this projection instead of the real thing. Any field added to AccountTarget
// does NOT appear in report JSON unless deliberately copied in here — that is
// the point. Today the allowlist is: AccountID, PayerAccountID, DisplayName,
// DisplayAlias, ScopeAccountOnly.
type exportedAccount struct {
	AccountID        string `json:"AccountID"`
	PayerAccountID   string `json:"PayerAccountID"`
	DisplayName      string `json:"DisplayName"`
	DisplayAlias     string `json:"DisplayAlias"`
	ScopeAccountOnly bool   `json:"ScopeAccountOnly"`
}

// exportedCostsReport mirrors CostsReport field-for-field except Accounts,
// which projects through exportedAccount. Field names and encodings match what
// CostsReport emitted before MarshalJSON existed (tag-less keys, RFC3339
// GeneratedAt), so the JSON a reader downloads does not change shape.
type exportedCostsReport struct {
	GeneratedAt time.Time
	StartDate   string
	EndDate     string
	Currency    string
	Metric      string
	Total       float64
	ByAccount   []cost.CostBreakdownItem
	ByService   []cost.CostBreakdownItem
	ByOU        []cost.CostBreakdownItem
	Daily       []cost.DailyCostItem
	Accounts    []exportedAccount
}

// MarshalJSON serialises CostsReport through the allowlist DTO, so Accounts
// entries carry only the exportedAccount fields and never AWSConfig or any
// other AccountTarget field added later (R-7.3). It implements
// json.Marshaler, so json.Marshal and json.Encoder both go through it, at
// full float64 precision (R-7.2).
func (r CostsReport) MarshalJSON() ([]byte, error) {
	// A nil Accounts stays nil so it encodes as null, and a non-nil empty
	// slice encodes as [], exactly as the tag-less struct did before this
	// method existed (encoding/json distinguishes the two).
	var accounts []exportedAccount
	if r.Accounts != nil {
		accounts = make([]exportedAccount, 0, len(r.Accounts))
		for _, t := range r.Accounts {
			accounts = append(accounts, exportedAccount{
				AccountID:        t.AccountID,
				PayerAccountID:   t.PayerAccountID,
				DisplayName:      t.DisplayName,
				DisplayAlias:     t.DisplayAlias,
				ScopeAccountOnly: t.ScopeAccountOnly,
			})
		}
	}
	return json.Marshal(exportedCostsReport{
		GeneratedAt: r.GeneratedAt,
		StartDate:   r.StartDate,
		EndDate:     r.EndDate,
		Currency:    r.Currency,
		Metric:      r.Metric,
		Total:       r.Total,
		ByAccount:   r.ByAccount,
		ByService:   r.ByService,
		ByOU:        r.ByOU,
		Daily:       r.Daily,
		Accounts:    accounts,
	})
}
