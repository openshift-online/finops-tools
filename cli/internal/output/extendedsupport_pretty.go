// extendedsupport_pretty.go renders extended-support results as summary lines and a detail table.
package output

import (
	"fmt"
	"io"

	"github.com/olekukonko/tablewriter"
	"github.com/openshift-online/finops-tools/core/extendedsupport"
)

func writeExtendedSupportPretty(w io.Writer, r extendedsupport.Result) error {
	s := newStyler(w)
	owners := listOwners(r.Summary)
	if err := writeExtendedSupportSummary(w, s, r); err != nil {
		return err
	}
	if err := writeExtendedSupportRegionWarnings(w, s, r.Summary.SkippedRegions, owners); err != nil {
		return err
	}
	if err := writeExtendedSupportAccountWarnings(w, s, r.Summary.SkippedAccounts, owners); err != nil {
		return err
	}
	if err := writeExtendedSupportResourceWarnings(w, s, r.Summary.UnclassifiedResources, owners); err != nil {
		return err
	}
	if err := writeChargesWithoutFindings(w, s, r.Summary.ChargesWithoutFindings, owners); err != nil {
		return err
	}
	if len(r.Summary.PastExtendedSupportResources) > 0 {
		if err := writeExtendedSupportResourceTable(w, s, "Past extended support", r.Summary.PastExtendedSupportResources, owners); err != nil {
			return err
		}
	}
	if len(r.Records) > 0 {
		if err := writeExtendedSupportResourceTable(w, s, "Resources in extended support", r.Records, owners); err != nil {
			return err
		}
	}
	return owners.writeNotes(w)
}

func writeChargesWithoutFindings(w io.Writer, s styler, check *extendedsupport.ChargesWithoutFindingsSummary, owners extendedSupportOwners) error {
	if check == nil || (len(check.Accounts) == 0 && len(check.Warnings) == 0) {
		return nil
	}
	title := "Recent charges with unknown Extended Support resources"
	if s.enabled {
		title = s.bold(s.yellow(title))
	}
	if _, err := fmt.Fprintf(w, "\n%s\n  Billing window: %s to %s (end exclusive), %s\n  %s\n", title, check.Start, check.EndExclusive, check.Metric, check.Notice); err != nil {
		return err
	}
	for _, warning := range check.Warnings {
		if _, err := fmt.Fprintf(w, "  Billing check warning: %s\n", warning); err != nil {
			return err
		}
	}
	if len(check.Accounts) == 0 {
		return nil
	}
	table := newExtendedSupportTable(w)
	table.SetHeader(owners.headers(s, []string{cell(s, s.bold, "ACCOUNT"), cell(s, s.bold, "ALIAS"), cell(s, s.bold, "LAST 5 DAYS CHARGES"), cell(s, s.bold, "SCAN WARNINGS")}))
	for _, account := range check.Accounts {
		warnings := "None"
		if account.ScanIncomplete {
			warnings = "See scan warnings"
		}
		table.Append(owners.row(account.AccountID, []string{account.AccountID, account.DisplayAlias, supportCostMoney(account.Amount, account.Currency), warnings}))
	}
	table.Render()
	return nil
}

func writeExtendedSupportSummary(w io.Writer, s styler, r extendedsupport.Result) error {
	owners := listOwners(r.Summary)
	if err := writeExcludedRegions(w, r.Summary.ExcludedRegions); err != nil {
		return err
	}
	if costs := r.Summary.Costs; costs != nil {
		if _, err := fmt.Fprintf(w, "  Extended Support charges: %s to %s (end exclusive), %s\n  %s\n\n",
			costs.Start, costs.EndExclusive, costs.Metric, costs.Notice); err != nil {
			return err
		}
		for _, warning := range costs.Warnings {
			if _, err := fmt.Fprintf(w, "  Cost warning: %s\n\n", warning); err != nil {
				return err
			}
		}
	}
	if selection := r.Summary.BillingSelection; selection != nil {
		if _, err := fmt.Fprintf(w, "  Account selection: Cost Explorer, %d of %d eligible members selected\n  Billing window: %s to %s (end exclusive)\n  %s\n\n",
			selection.SelectedAccountCount, selection.EligibleAccountCount, selection.Start, selection.EndExclusive, selection.Notice); err != nil {
			return err
		}
		if err := writeBillingSelectionDetails(w, s, selection, owners); err != nil {
			return err
		}
	}
	label := "Resources in extended support:"
	for _, warning := range r.Summary.LifecycleWarnings {
		if _, err := fmt.Fprintf(w, "  Lifecycle catalog warning: %s\n\n", warning); err != nil {
			return err
		}
	}
	value := fmt.Sprintf("%d", r.Summary.TotalCount)
	if s.enabled {
		label = s.dim(label)
		value = s.bold(s.yellow(value))
	}
	if _, err := fmt.Fprintf(w, "  %-*s  %s\n", len("Resources in extended support:"), label, value); err != nil {
		return err
	}
	if count := len(r.Summary.PastExtendedSupportResources); count > 0 {
		if _, err := fmt.Fprintf(w, "  Resources past extended support:  %d\n", count); err != nil {
			return err
		}
	}

	if len(r.Summary.ByService) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		title := "By service"
		if s.enabled {
			title = s.bold(s.cyan(title))
		}
		if _, err := fmt.Fprintln(w, title); err != nil {
			return err
		}
		if r.Summary.Costs != nil {
			table := newExtendedSupportTable(w)
			table.SetHeader([]string{cell(s, s.bold, "SERVICE"), cell(s, s.bold, "RESOURCES"), cell(s, s.bold, "EXT SUPPORT CHARGES")})
			for _, summary := range r.Summary.ByService {
				table.Append([]string{string(summary.Service), fmt.Sprint(summary.Count), supportChargesLabel(summary.SupportCost)})
			}
			table.Render()
		} else {
			for _, summary := range r.Summary.ByService {
				if _, err := fmt.Fprintf(w, "  %-24s  %4d\n", summary.Service, summary.Count); err != nil {
					return err
				}
			}
		}
	}

	if len(r.Summary.ByAccount) > 0 {
		if _, err := fmt.Fprintln(w); err != nil {
			return err
		}
		title := "By account"
		if s.enabled {
			title = s.bold(s.cyan(title))
		}
		if _, err := fmt.Fprintln(w, title); err != nil {
			return err
		}
		if r.Summary.Costs != nil || owners != nil {
			table := newExtendedSupportTable(w)
			headers := []string{cell(s, s.bold, "ACCOUNT"), cell(s, s.bold, "RESOURCES")}
			if r.Summary.Costs != nil {
				headers = append(headers, cell(s, s.bold, "EXT SUPPORT CHARGES"))
			}
			table.SetHeader(owners.headers(s, headers))
			for _, summary := range r.Summary.ByAccount {
				row := []string{summary.AccountID, fmt.Sprint(summary.Count)}
				if r.Summary.Costs != nil {
					row = append(row, supportChargesLabel(summary.SupportCost))
				}
				table.Append(owners.row(summary.AccountID, row))
			}
			table.Render()
		} else {
			for _, summary := range r.Summary.ByAccount {
				if _, err := fmt.Fprintf(w, "  %-24s  %4d\n", summary.AccountID, summary.Count); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func writeBillingSelectionDetails(w io.Writer, s styler, selection *extendedsupport.BillingSelection, owners extendedSupportOwners) error {
	if _, err := fmt.Fprintln(w, "Matched Extended Support usage types"); err != nil {
		return err
	}
	if len(selection.UsageTypes) == 0 {
		if _, err := fmt.Fprintln(w, "  None"); err != nil {
			return err
		}
	}
	for _, usage := range selection.UsageTypes {
		if _, err := fmt.Fprintf(w, "  %s\n", usage); err != nil {
			return err
		}
	}
	title := "Accounts selected for scanning from Cost Explorer"
	if s.enabled {
		title = s.bold(s.cyan(title))
	}
	if _, err := fmt.Fprintf(w, "\n%s\n", title); err != nil {
		return err
	}
	if len(selection.SelectedAccounts) == 0 {
		message := "  None\n\n"
		if selection.SelectedAccountCount > 0 {
			message = "  Account details unavailable\n\n"
		}
		_, err := fmt.Fprint(w, message)
		return err
	}
	table := newExtendedSupportTable(w)
	table.SetHeader(owners.headers(s, []string{cell(s, s.bold, "ACCOUNT"), cell(s, s.bold, "NAME / ALIAS"), cell(s, s.bold, "MATCHED USAGE TYPE")}))
	for _, account := range selection.SelectedAccounts {
		name := account.DisplayName
		if name == "" {
			name = account.DisplayAlias
		} else if account.DisplayAlias != "" && account.DisplayAlias != name {
			name += " (" + account.DisplayAlias + ")"
		}
		name = SanitizeTerminal(name)
		if len(account.UsageTypes) == 0 {
			table.Append(owners.row(account.AccountID, []string{account.AccountID, name, "Details unavailable"}))
		}
		for _, usage := range account.UsageTypes {
			table.Append(owners.row(account.AccountID, []string{account.AccountID, name, usage}))
		}
	}
	table.Render()
	_, err := fmt.Fprintln(w)
	return err
}

func supportChargesLabel(charges *extendedsupport.SupportCharges) string {
	if charges == nil || charges.Amount == nil {
		return "Unavailable"
	}
	return supportCostMoney(*charges.Amount, charges.Currency)
}

func writeExtendedSupportRegionWarnings(w io.Writer, s styler, warnings []extendedsupport.RegionWarning, owners extendedSupportOwners) error {
	if len(warnings) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	title := "Skipped regions"
	if s.enabled {
		title = s.bold(s.cyan(title))
	}
	if _, err := fmt.Fprintln(w, title); err != nil {
		return err
	}

	table := newExtendedSupportTable(w)
	table.SetHeader(owners.headers(s, []string{
		cell(s, s.bold, "ACCOUNT"),
		cell(s, s.bold, "REGION"),
		cell(s, s.bold, "SERVICE"),
		cell(s, s.bold, "MESSAGE"),
	}))
	for _, warning := range warnings {
		table.Append(owners.row(warning.AccountID, []string{warning.AccountID, warning.Region, string(warning.Service), warning.Message}))
	}
	table.Render()
	return nil
}

func writeExtendedSupportAccountWarnings(w io.Writer, s styler, warnings []extendedsupport.AccountWarning, owners extendedSupportOwners) error {
	if len(warnings) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	title := "Skipped accounts"
	if s.enabled {
		title = s.bold(s.cyan(title))
	}
	if _, err := fmt.Fprintln(w, title); err != nil {
		return err
	}

	table := newExtendedSupportTable(w)
	table.SetHeader(owners.headers(s, []string{
		cell(s, s.bold, "ACCOUNT"),
		cell(s, s.bold, "MESSAGE"),
	}))
	for _, warning := range warnings {
		table.Append(owners.row(warning.AccountID, []string{warning.AccountID, warning.Message}))
	}
	table.Render()
	return nil
}

func writeExtendedSupportResourceWarnings(w io.Writer, s styler, warnings []extendedsupport.ResourceWarning, owners extendedSupportOwners) error {
	if len(warnings) == 0 {
		return nil
	}
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	title := "Support status unknown"
	if s.enabled {
		title = s.bold(s.cyan(title))
	}
	if _, err := fmt.Fprintln(w, title); err != nil {
		return err
	}
	table := newExtendedSupportTable(w)
	table.SetHeader(owners.headers(s, []string{
		cell(s, s.bold, "ACCOUNT"),
		cell(s, s.bold, "REGION"),
		cell(s, s.bold, "SERVICE"),
		cell(s, s.bold, "TYPE"),
		cell(s, s.bold, "RESOURCE ID"),
		cell(s, s.bold, "ENGINE"),
		cell(s, s.bold, "VERSION"),
		cell(s, s.bold, "MESSAGE"),
	}))
	for _, warning := range warnings {
		table.Append(owners.row(warning.AccountID, []string{warning.AccountID, warning.Region, string(warning.Service), string(warning.ResourceType), warning.ResourceID, warning.Engine, warning.EngineVersion, warning.Message}))
	}
	table.Render()
	return nil
}

func writeExtendedSupportResourceTable(w io.Writer, s styler, title string, records []extendedsupport.Record, owners extendedSupportOwners) error {
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	if s.enabled {
		title = s.bold(s.cyan(title))
	}
	if _, err := fmt.Fprintln(w, title); err != nil {
		return err
	}

	table := newExtendedSupportTable(w)
	headers := []string{
		cell(s, s.bold, "ACCOUNT"),
		cell(s, s.bold, "REGION"),
		cell(s, s.bold, "SERVICE"),
		cell(s, s.bold, "TYPE"),
		cell(s, s.bold, "RESOURCE ID"),
		cell(s, s.bold, "ENGINE"),
		cell(s, s.bold, "VERSION"),
		cell(s, s.bold, "STD SUPPORT ENDED"),
		cell(s, s.bold, "EXT SUPPORT ENDS"),
	}
	showEndOfLife := false
	for _, rec := range records {
		if rec.EndOfLifeDate != nil {
			showEndOfLife = true
			break
		}
	}
	if showEndOfLife {
		headers = append(headers, cell(s, s.bold, "END OF LIFE"))
	}
	table.SetHeader(owners.headers(s, headers))
	for _, rec := range records {
		standardEnd := "—"
		if !rec.StandardSupportEndDate.IsZero() {
			standardEnd = rec.StandardSupportEndDate.Format("2006-01-02")
		}
		extendedEnd := "—"
		if rec.ExtendedSupportEndDate != nil {
			extendedEnd = rec.ExtendedSupportEndDate.Format("2006-01-02")
		}
		row := []string{
			rec.AccountID,
			rec.Region,
			string(rec.Service),
			string(rec.ResourceType),
			rec.ResourceID,
			rec.Engine,
			rec.EngineVersion,
			standardEnd,
			extendedEnd,
		}
		if showEndOfLife {
			endOfLife := "—"
			if rec.EndOfLifeDate != nil {
				endOfLife = rec.EndOfLifeDate.Format("2006-01-02")
			}
			row = append(row, endOfLife)
		}
		table.Append(owners.row(rec.AccountID, row))
	}
	table.Render()
	return nil
}

func newExtendedSupportTable(w io.Writer) *tablewriter.Table {
	table := tablewriter.NewWriter(w)
	table.SetAutoWrapText(false)
	table.SetBorder(false)
	table.SetAutoFormatHeaders(false)
	table.SetHeaderAlignment(tablewriter.ALIGN_LEFT)
	table.SetAlignment(tablewriter.ALIGN_LEFT)
	table.SetTablePadding("\t")
	return table
}
