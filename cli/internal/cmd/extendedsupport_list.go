// extendedsupport_list.go implements "finops extended-support list".
package cmd

import (
	"fmt"
	"time"

	"github.com/openshift-online/finops-tools/cli/internal/configstore"
	"github.com/openshift-online/finops-tools/cli/internal/output"
	"github.com/openshift-online/finops-tools/cli/internal/progress"
	"github.com/openshift-online/finops-tools/core/cost"
	"github.com/openshift-online/finops-tools/core/extendedsupport"
	"github.com/spf13/cobra"
)

var (
	extendedSupportListAccount         string
	extendedSupportListAccountAliases  string
	extendedSupportListFormat          string
	extendedSupportListOutput          string
	extendedSupportListOU              string
	extendedSupportListPayer           string
	extendedSupportListQuiet           bool
	extendedSupportListOwner           bool
	extendedSupportListRegions         string
	extendedSupportListSkipRegions     []string
	extendedSupportListRole            string
	extendedSupportListServices        string
	extendedSupportListSkipOrgCache    bool
	extendedSupportListRefreshOrgCache bool
	extendedSupportListTag             string
	extendedSupportListWorkers         int
	extendedSupportListFullScan        bool
	extendedSupportListBillingDays     int
	extendedSupportListFetch           = extendedsupport.Fetch
	extendedSupportListRetry           = extendedsupport.RetrySkippedAccounts
)

var extendedSupportListCmd = &cobra.Command{
	Use:   "list",
	Short: "List AWS extended-support resources and recent charges",
	Long: `Discover RDS DB instances, Aurora/RDS DB clusters, EKS Kubernetes clusters,
ElastiCache caches, and OpenSearch Service domains
running versions in AWS Extended Support.

--owner adds each account's operations contact alongside resource and charge data.
It uses payer/direct-account credentials and the same lookup as upcoming --owner.
Missing operations contacts fall back to the raw Organizations owner tag with a note.
Account Management requires account:GetAlternateContact and trusted access for
central member-account lookup; fallback requires organizations:ListTagsForResource.
Contact lookup failures remain visible without discarding resources or costs.

Account selection matches finops account get-cost: --account-id, --account-alias, --ou, --tag, or --payer alone
(--ou/--payer select ACTIVE members only). --payer accepts comma-separated aliases and unions
members across those organizations. Linked member accounts are scanned using role assumption from the payer.
With --payer alone, Cost Explorer narrows the scan to active members with recorded
Extended Support usage in the billing lookback window (default: 30 UTC days including today).
Billing data can be delayed. Use --full-scan to check every active member account.
Pretty-print and JSON retain every account selected by this filter and its exact
matched usage types, including accounts whose scan later finds nothing or fails.
The selection query groups by LINKED_ACCOUNT and USAGE_TYPE. Zero or negative
recorded charges still count as a usage-type match. JSON stores these accounts
under summary.billing_selection.selected_accounts, and the complete discovered
usage-type filter under summary.billing_selection.usage_types.
Initial usage-type account selection is payer-wide; --services, --regions, and
--skip-regions limit the later scan and 30-day cost summaries, rather than this selection.
Explicit account, OU, and tag selections scan all selected accounts.
Accounts that cannot be assumed into, or regions that fail credentialed API calls during the scan,
are skipped and listed under "Skipped accounts" or "Skipped regions" in the output.
After the initial scan, skipped accounts are retried once using fresh payer-session state.
The final skipped-account list contains only accounts that still could not be scanned.

After retries, accounts with no current Extended Support resources are checked for
positive Extended Support charges in the last five complete UTC days through
yesterday. Accounts with charges appear in a separate section.
Entirely skipped accounts are excluded; partial scans and unknown
support status are marked. This billing check ignores --services and covers every
service with an Extended Support usage type, including unimplemented discovery
services. --regions and --skip-regions still limit this check.
Recent charges can indicate a discovery gap, or reflect upgraded/deleted resources;
they do not prove that an undiscovered resource is still running. The latest two
days may be incomplete. JSON stores this check under summary.charges_without_findings.
CSV contains inventory only; use pretty-print or JSON for this separate report.

RDS support dates come from DescribeDBMajorEngineVersions. EKS version catalogs are
preloaded by region and shared across accounts and the final retry pass. EKS clusters
are classified using their Kubernetes version and support dates, not their upgrade policy alone.
ElastiCache and OpenSearch support dates come from AWS Health DescribeServiceLifecycle.
The complete paginated catalog is loaded once using payer or direct-account
credentials and shared across regions, accounts, and the final retry pass.
AWS Health timestamps and regional applicability determine support status.
Missing, ambiguous, or inaccessible lifecycle data produces warnings; there are
no bundled support schedules or offline fallbacks.
Versions with only applicable supported lifecycle events are treated as supported
without requiring cutoff dates and omitted from findings and unknown-status warnings.
Node-based caches and serverless caches are checked. Replication-group member
cache clusters are reported individually; their parent group is not counted again.
ElastiCache engine/version eligibility comes from the Health catalog.
OpenSearch Service checks both OpenSearch and legacy Elasticsearch domains using
ListDomainNames and DescribeDomain.
Unknown versions produce resource warnings. OpenSearch Serverless is excluded
because its engine versions are managed by AWS.
Resources at or past a known extended-support end date appear in a separate
"Past extended support" section and summary.past_extended_support_resources in JSON.
They are excluded from the current Extended Support count and Support status unknown.
CSV contains only resources currently in Extended Support.
AWS Health end_of_life events also qualify for Past extended support once their
regional date is reached, even without standard or extended support dates.
The end-of-life date is shown separately in the table and end_of_life_date in JSON.

The list includes historical Extended Support charges in the By service and By account summaries
for the last 30 complete UTC days, including the latest two days, which may be
incomplete. It uses payer/direct-account Cost Explorer credentials and ordinary
GetCostAndUsage queries. Costs cover selected services and billing regions for
accounts with current findings; they may include upgraded or deleted resources.
Billing failures show Unavailable; inventory is retained. JSON stores summary
charges and period/scope details under summary.costs. CSV contains resource details;
use JSON to export the cost summaries.

Required IAM permissions in each scanned account:
  ec2:DescribeRegions
  rds:DescribeDBInstances, rds:DescribeDBClusters
  rds:DescribeDBEngineVersions, rds:DescribeDBMajorEngineVersions
  eks:ListClusters, eks:DescribeCluster, eks:DescribeClusterVersions
  elasticache:DescribeCacheClusters, elasticache:DescribeServerlessCaches
  elasticache:ListTagsForResource (missing tags produce warnings but retain resources)
  es:ListDomainNames, es:DescribeDomain
  es:ListTags (missing tags produce warnings but retain resources)

Payer credentials also need sts:AssumeRole into the configured linked-account role.
Billing credentials need ce:GetDimensionValues and ce:GetCostAndUsage for account
selection, the cost summaries, and the five-day check. This includes explicit
account selections and --full-scan.
Allow eks:DescribeClusterVersions on the payer to preload EKS catalogs; member
credentials provide a fallback if the payer cannot retrieve version information.
The catalog credential source also needs health:DescribeServiceLifecycle and an
AWS Support plan eligible for Health API access. Payer-wide scans use the payer
for this metadata; member roles need only resource-discovery permissions.
Health failures are shown under summary.lifecycle_warnings and on stderr, while
affected resources appear under Support status unknown. RDS/EKS scanning continues.

Examples:
  finops extended-support list --account-alias rh-control
  finops extended-support list --payer rh-control
  finops extended-support list --payer rh-control --owner
  finops extended-support list --payer rh-control,osd-staging-1
  finops extended-support list --payer rh-control --billing-lookback-days 7
  finops extended-support list --payer rh-control --full-scan
  finops extended-support list --payer rh-control --services rds --format json
  finops extended-support list --payer rh-control --services eks --format json
  finops extended-support list --payer rh-control --services elasticache --format json
  finops extended-support list --payer rh-control --services opensearch --format json
  finops extended-support list --payer rh-control --regions us-east-1,us-west-2`,
	Args: cobra.NoArgs,
	PreRunE: func(cmd *cobra.Command, _ []string) error {
		sel, err := parseCostTargetSelector(
			extendedSupportListAccount, extendedSupportListAccountAliases, extendedSupportListOU,
			extendedSupportListPayer, extendedSupportListTag,
			extendedSupportListSkipOrgCache, extendedSupportListRefreshOrgCache, false,
		)
		if err != nil {
			return err
		}
		if _, err := validateCostTargetSelector(sel); err != nil {
			return err
		}
		if _, err := output.ParseFormat(extendedSupportListFormat); err != nil {
			return err
		}
		if _, err := extendedsupport.ParseServices(extendedSupportListServices); err != nil {
			return err
		}
		if _, err := extendedsupport.ParseRegions(extendedSupportListRegions); err != nil {
			return err
		}
		if _, err := skipRegionsForCommand(cmd, extendedSupportListSkipRegions); err != nil {
			return err
		}
		if err := validateWorkers(extendedSupportListWorkers); err != nil {
			return err
		}
		if _, err := extendedsupport.BillingLookbackRange(time.Now(), extendedSupportListBillingDays); err != nil {
			return err
		}
		return validateOrgCacheFlags(extendedSupportListSkipOrgCache, extendedSupportListRefreshOrgCache)
	},
	RunE: runExtendedSupportList,
}

func init() {
	extendedSupportCmd.AddCommand(extendedSupportListCmd)
	bindSkipRegionsFlag(extendedSupportListCmd, &extendedSupportListSkipRegions)
	bindAWSTargetFlags(extendedSupportListCmd, awsTargetFlagRefs{
		Account:         &extendedSupportListAccount,
		AccountAliases:  &extendedSupportListAccountAliases,
		OU:              &extendedSupportListOU,
		Payer:           &extendedSupportListPayer,
		Tag:             &extendedSupportListTag,
		SkipOrgCache:    &extendedSupportListSkipOrgCache,
		RefreshOrgCache: &extendedSupportListRefreshOrgCache,
	})
	extendedSupportListCmd.Flags().Lookup("payer").Usage = "Registered payer alias(es), comma-separated. Alone selects members with billed Extended Support usage in each organization (--full-scan selects all active members); required with --ou/--tag. A single alias also supplies credentials for unregistered --account-id values"
	extendedSupportListCmd.Flags().StringVar(&extendedSupportListServices, "services", "rds,eks,elasticache,opensearch",
		"Services to scan: rds,eks,elasticache,opensearch (comma-separated)")
	extendedSupportListCmd.Flags().StringVar(&extendedSupportListRegions, "regions", "",
		"Limit scan to comma-separated AWS regions (default: all enabled regions)")
	extendedSupportListCmd.Flags().BoolVar(&extendedSupportListFullScan, "full-scan", false,
		"With --payer alone, scan every active member instead of filtering accounts through Cost Explorer")
	extendedSupportListCmd.Flags().IntVar(&extendedSupportListBillingDays, "billing-lookback-days", 30,
		"UTC calendar days, including today, used for Cost Explorer account selection with --payer alone")
	extendedSupportListCmd.Flags().StringVar(&extendedSupportListFormat, "format", string(output.FormatPrettyPrint),
		"Output format: pretty-print, json, csv")
	addOutputFlag(extendedSupportListCmd, &extendedSupportListOutput)
	bindLinkedRoleFlag(extendedSupportListCmd, &extendedSupportListRole)
	extendedSupportListCmd.Flags().BoolVar(&extendedSupportListQuiet, "quiet", false, "Suppress progress messages on stderr")
	extendedSupportListCmd.Flags().BoolVar(&extendedSupportListOwner, "owner", false, "Show operations contacts alongside accounts and resources; fall back to raw account owner tags with a note")
	bindWorkersFlag(extendedSupportListCmd, &extendedSupportListWorkers, "")
}

func runExtendedSupportList(cmd *cobra.Command, _ []string) error {
	format, err := output.ParseFormat(extendedSupportListFormat)
	if err != nil {
		return err
	}
	services, err := extendedsupport.ParseServices(extendedSupportListServices)
	if err != nil {
		return err
	}
	regions, err := extendedsupport.ParseRegions(extendedSupportListRegions)
	if err != nil {
		return err
	}
	skipRegions, err := skipRegionsForCommand(cmd, extendedSupportListSkipRegions)
	if err != nil {
		return err
	}

	cfgPath, err := configstore.ResolvePath(awsFlags.ConfigPath)
	if err != nil {
		return err
	}
	cfg, err := configstore.Load(cfgPath)
	if err != nil {
		return err
	}

	status := progress.New(cmd.ErrOrStderr(), extendedSupportListQuiet)

	sel, err := parseCostTargetSelector(
		extendedSupportListAccount, extendedSupportListAccountAliases, extendedSupportListOU,
		extendedSupportListPayer, extendedSupportListTag,
		extendedSupportListSkipOrgCache, extendedSupportListRefreshOrgCache, false,
	)
	if err != nil {
		return err
	}

	costTargets, err := resolveCostTargets(
		cmd, cfg, &sel,
		awsFlags.ConfigPath, awsFlags.CredentialsFile, awsFlags.AuthMethod,
		status,
	)
	if err != nil {
		return err
	}

	scanNow := time.Now().UTC()
	costTargets, billingSelection, err := filterExtendedSupportBillingTargets(
		cmd, cfg, sel, costTargets, extendedSupportListFullScan,
		extendedSupportListBillingDays, scanNow, status,
	)
	if err != nil {
		return err
	}

	out, closeOut, err := resolveCommandOutput(cmd, extendedSupportListOutput)
	if err != nil {
		return err
	}
	if closeOut != nil {
		defer closeOut()
	}

	if len(costTargets) == 0 {
		result := extendedsupport.Result{
			Summary: extendedsupport.Summary{BillingSelection: billingSelection, ExcludedRegions: skipRegions},
		}
		result, err = extendedSupportListEnrichCosts(cmd, cfg, nil, extendedsupport.Query{Now: scanNow, Services: services, Regions: regions, SkipRegions: skipRegions}, result)
		if err != nil {
			return err
		}
		if extendedSupportListOwner {
			result, err = extendedSupportListEnrichOwners(cmd, cfg, nil, result)
			if err != nil {
				return err
			}
		}
		return output.WriteExtendedSupportListResult(out, format, result)
	}

	status.Step("Ensuring AWS credentials…")
	awsCtx := awsCommandContext(cmd)
	if err := ensureExtendedSupportCredentials(cmd, cfg, costTargets, awsFlags.ConfigPath, awsFlags.CredentialsFile, awsFlags.AuthMethod); err != nil {
		return err
	}
	if len(costTargets) <= 1 {
		status.Step("Preparing account configuration…")
	}
	prepareBar := progress.NewBar(cmd.ErrOrStderr(), extendedSupportListQuiet, "Preparing account configuration…", len(costTargets))
	scanTargets, skippedAccounts, err := prepareExtendedSupportTargets(
		cmd, cfg, costTargets,
		awsFlags.CredentialsFile, awsFlags.ConfigPath, extendedSupportListRole,
		extendedSupportListWorkers,
		prepareBar,
	)
	if err != nil {
		return err
	}
	query := extendedsupport.Query{
		Targets:     scanTargets,
		Services:    services,
		Regions:     regions,
		SkipRegions: skipRegions,
		Workers:     extendedSupportListWorkers,
		Now:         scanNow,
	}
	for _, service := range services {
		if service == extendedsupport.ServiceEKS {
			query.EKSVersionCatalog = extendedsupport.NewEKSVersionCatalog()
		}
		if (service == extendedsupport.ServiceElastiCache || service == extendedsupport.ServiceOpenSearch) && query.HealthLifecycleCatalog == nil {
			query.HealthLifecycleCatalog = extendedsupport.NewHealthLifecycleCatalog()
		}
	}
	var result extendedsupport.Result
	if len(scanTargets) > 0 {
		if len(scanTargets) == 1 {
			status.Step("Scanning account for extended-support resources…")
		}
		scanBar := progress.NewBar(cmd.ErrOrStderr(), extendedSupportListQuiet, "Scanning accounts for extended-support resources…", len(scanTargets))
		query.AccountProgress = scanBar
		result, err = extendedSupportListFetch(awsCtx, query)
		scanBar.Finish()
		if err != nil {
			return err
		}
	}
	result.Summary.SkippedAccounts = mergeExtendedSupportSkippedAccounts(skippedAccounts, result.Summary.SkippedAccounts)
	if len(result.Summary.SkippedAccounts) > 0 {
		if err := awsCtx.Err(); err != nil {
			return err
		}
		skippedIDs := make(map[string]bool, len(result.Summary.SkippedAccounts))
		for _, warning := range result.Summary.SkippedAccounts {
			skippedIDs[warning.AccountID] = true
		}
		var retryTargets []cost.AccountTarget
		for _, target := range costTargets {
			if skippedIDs[target.AccountID] {
				retryTargets = append(retryTargets, target)
			}
		}
		if len(retryTargets) > 0 {
			status.Step(fmt.Sprintf("Retrying %d skipped account(s) once…", len(retryTargets)))
			// A new preparation gives retries fresh payer-session state, including
			// another chance to renew a login that failed during the first pass.
			retryScanTargets, retrySkipped, err := prepareExtendedSupportTargets(
				cmd, cfg, retryTargets,
				awsFlags.CredentialsFile, awsFlags.ConfigPath, extendedSupportListRole,
				extendedSupportListWorkers, nil,
			)
			if err != nil {
				return err
			}
			result.Summary.SkippedAccounts = mergeExtendedSupportSkippedAccounts(result.Summary.SkippedAccounts, retrySkipped)
			retryBar := progress.NewBar(cmd.ErrOrStderr(), extendedSupportListQuiet, "Retrying skipped accounts…", len(retryScanTargets))
			query.Targets = retryScanTargets
			query.AccountProgress = retryBar
			result, err = extendedSupportListRetry(awsCtx, query, result)
			retryBar.Finish()
			if err != nil {
				return err
			}
		}
	}

	result.Summary.BillingSelection = billingSelection
	result.Summary.ExcludedRegions = skipRegions
	status.Step("Fetching recent account Extended Support charges…")
	result, err = extendedSupportListEnrichCosts(cmd, cfg, costTargets, query, result)
	if err != nil {
		return err
	}
	for _, warning := range result.Summary.Costs.Warnings {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: Extended Support costs: %s\n", warning); err != nil {
			return err
		}
	}
	if len(extendedsupport.AccountsWithoutFindings(costTargets, result)) > 0 {
		status.Step("Checking recent Extended Support charges for accounts without findings…")
		result, err = extendedSupportListCheckCharges(cmd, cfg, costTargets, query, result)
		if err != nil {
			return err
		}
		if check := result.Summary.ChargesWithoutFindings; check != nil {
			for _, warning := range check.Warnings {
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: recent Extended Support charges: %s\n", warning); err != nil {
					return err
				}
			}
		}
	}
	for _, warning := range result.Summary.LifecycleWarnings {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", warning); err != nil {
			return err
		}
	}
	if extendedSupportListOwner {
		status.Step("Fetching account operations contacts…")
		result, err = extendedSupportListEnrichOwners(cmd, cfg, costTargets, result)
		if err != nil {
			return err
		}
		for _, target := range costTargets {
			if owner := result.Summary.AccountOwners[target.AccountID]; owner.OwnerError != "" {
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: account %s owner: %s\n", output.SanitizeTerminal(target.AccountID), output.SanitizeTerminal(owner.OwnerError)); err != nil {
					return err
				}
			}
		}
	}
	return output.WriteExtendedSupportListResult(out, format, result)
}
