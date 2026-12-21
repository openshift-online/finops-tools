package report

import (
	"strings"

	sfmt "github.com/openshift-online/finops-tools/cli/internal/report/shared/format"
	"github.com/openshift-online/finops-tools/core/cost"
)

// accountSummaryThreshold is the point at which the masthead stops naming
// accounts and states how many there are. A live run put 2,313 names into the
// page title and the header; past a dozen the list is not information.
const accountSummaryThreshold = 10

// FormatAccountSummary returns a display string for a list of account targets:
// the names while there are few enough to read, and the cardinality above
// that. It is shared with the reports that have not moved to the shared render
// layer yet.
func FormatAccountSummary(accounts []cost.AccountTarget) string {
	return formatAccountSummary(accounts)
}

func formatAccountSummary(accounts []cost.AccountTarget) string {
	if len(accounts) == 0 {
		return ""
	}
	if len(accounts) > accountSummaryThreshold {
		return sfmt.Count(float64(len(accounts))) + " accounts"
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
