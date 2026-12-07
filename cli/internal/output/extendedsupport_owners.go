package output

import (
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/openshift-online/finops-tools/core/accountreview"
	"github.com/openshift-online/finops-tools/core/extendedsupport"
)

type extendedSupportOwners map[string]accountreview.OwnerContact

func listOwners(summary extendedsupport.Summary) extendedSupportOwners {
	if !summary.OwnersIncluded {
		return nil
	}
	if summary.AccountOwners == nil {
		return extendedSupportOwners{}
	}
	return extendedSupportOwners(summary.AccountOwners)
}

func (owners extendedSupportOwners) headers(s styler, values []string) []string {
	if owners != nil {
		return append(values, cell(s, s.bold, "OWNER"))
	}
	return values
}

func (owners extendedSupportOwners) row(accountID string, values []string) []string {
	if owners == nil {
		return values
	}
	contact := owners[accountID]
	value := contact.OwnerEmail
	if value == "" {
		value = "Unknown"
	}
	if contact.OwnerNote != "" {
		value += " *"
	}
	return append(values, SanitizeTerminal(value))
}

func (owners extendedSupportOwners) writeNotes(w io.Writer) error {
	seenNotes := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(owners)) {
		contact := owners[id]
		if contact.OwnerError != "" {
			if _, err := fmt.Fprintf(w, "Owner lookup warning: account %s: %s\n", SanitizeTerminal(id), SanitizeTerminal(contact.OwnerError)); err != nil {
				return err
			}
		}
		if contact.OwnerNote != "" && !seenNotes[contact.OwnerNote] {
			seenNotes[contact.OwnerNote] = true
			if _, err := fmt.Fprintf(w, "* %s\n", SanitizeTerminal(contact.OwnerNote)); err != nil {
				return err
			}
		}
	}
	return nil
}
