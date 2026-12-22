package report

import (
	"strings"

	"github.com/openshift-online/finops-tools/core/cost"
)

// FormatAccountSummary returns a display string for a list of account
// targets: their names, falling back to the account id. It is shared with
// the reports that have not moved to the shared render layer yet, including
// the cost-anomalies report, which names every account.
func FormatAccountSummary(accounts []cost.AccountTarget) string {
	return formatAccountSummary(accounts)
}

func formatAccountSummary(accounts []cost.AccountTarget) string {
	if len(accounts) == 0 {
		return ""
	}
	names := make([]string, 0, len(accounts))
	for _, a := range accounts {
		if name := strings.TrimSpace(a.DisplayName); name != "" {
			names = append(names, name)
			continue
		}
		names = append(names, a.AccountID)
	}
	return strings.Join(names, ", ")
}
