// Package extendedsupport discovers AWS resources running engine or platform
// versions past their standard support end date (AWS Extended Support).
package extendedsupport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/openshift-online/finops-tools/core/accountreview"
)

// Service identifies an AWS service scanned for extended-support resources.
type Service string

const (
	// ServiceRDS covers RDS DB instances and Aurora/RDS multi-AZ DB clusters.
	ServiceRDS Service = "rds"
	// ServiceEKS covers Amazon EKS Kubernetes clusters.
	ServiceEKS Service = "eks"
	// ServiceElastiCache covers node-based and serverless ElastiCache caches.
	ServiceElastiCache Service = "elasticache"
	// ServiceOpenSearch covers managed OpenSearch and legacy Elasticsearch domains.
	ServiceOpenSearch Service = "opensearch"
)

// ParseServices parses a comma-separated --services value.
// An empty value selects every supported service.
func ParseServices(s string) ([]Service, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return []Service{ServiceRDS, ServiceEKS, ServiceElastiCache, ServiceOpenSearch}, nil
	}
	var services []Service
	seen := make(map[Service]struct{})
	for _, part := range strings.Split(s, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part == "" {
			continue
		}
		var service Service
		switch part {
		case "rds":
			service = ServiceRDS
		case "eks":
			service = ServiceEKS
		case "elasticache":
			service = ServiceElastiCache
		case "opensearch":
			service = ServiceOpenSearch
		default:
			return nil, fmt.Errorf("unknown service %q (supported: rds, eks, elasticache, opensearch)", part)
		}
		if _, ok := seen[service]; ok {
			continue
		}
		seen[service] = struct{}{}
		services = append(services, service)
	}
	if len(services) == 0 {
		return nil, fmt.Errorf("at least one service is required")
	}
	return services, nil
}

// ResourceType identifies the kind of extended-support resource.
type ResourceType string

const (
	ResourceTypeRDSInstance           ResourceType = "rds-instance"
	ResourceTypeRDSCluster            ResourceType = "rds-cluster"
	ResourceTypeEKSCluster            ResourceType = "eks-cluster"
	ResourceTypeElastiCacheCluster    ResourceType = "elasticache-cluster"
	ResourceTypeElastiCacheServerless ResourceType = "elasticache-serverless-cache"
	ResourceTypeOpenSearchDomain      ResourceType = "opensearch-domain"
)

// AccountTarget holds credentials scoped to one AWS account for a scan.
type AccountTarget struct {
	AccountID    string
	DisplayName  string
	DisplayAlias string
	AWSConfig    aws.Config
	// ConfigLoader, when set, is called at scan time (linked-account assume-role).
	ConfigLoader func(context.Context) (aws.Config, error) `json:"-"`
	// CatalogConfigLoader optionally supplies payer credentials for preloading
	// public version metadata without assuming member roles. CatalogAccountID
	// identifies this credential source so it is loaded only once per pass.
	CatalogAccountID    string
	CatalogConfigLoader func(context.Context) (aws.Config, error) `json:"-"`
}

// AccountProgress reports completion of per-account scans.
type AccountProgress interface {
	Advance()
}

// Query describes an extended-support discovery request.
type Query struct {
	Targets         []AccountTarget
	Services        []Service
	Regions         []string
	SkipRegions     []string // Excluded from regional discovery and EKS catalog preloading.
	AccountProgress AccountProgress
	Now             time.Time
	// EKSVersionCatalog is shared across accounts and may be retained for retries.
	// If nil, Fetch creates a catalog scoped to that call.
	EKSVersionCatalog *EKSVersionCatalog
	// HealthLifecycleCatalog shares live ElastiCache/OpenSearch support metadata
	// across accounts and retries. If nil, Fetch creates one for this call.
	HealthLifecycleCatalog *HealthLifecycleCatalog
	// Workers bounds concurrent account scans (0 = default).
	Workers           int
	regionLister      regionLister
	rdsLister         rdsLister
	eksLister         eksLister
	elastiCacheLister elastiCacheLister
	openSearchLister  openSearchLister
}

// Record is one resource past standard support or at end of life.
type Record struct {
	AccountID     string       `json:"account_id"`
	Region        string       `json:"region"`
	Service       Service      `json:"service"`
	ResourceType  ResourceType `json:"resource_type"`
	ResourceID    string       `json:"resource_id"`
	Engine        string       `json:"engine"`
	EngineVersion string       `json:"engine_version"`
	// MajorEngineVersion uses service-specific version granularity:
	//   - RDS/Aurora: MajorEngineVersion returned by DescribeDBEngineVersions.
	//   - EKS: Kubernetes major.minor version, identical to EngineVersion.
	//   - ElastiCache: first dot-separated segment of EngineVersion.
	//   - OpenSearch: numeric major.minor version, identical to EngineVersion.
	//
	// Consumers should interpret this value together with Service and Engine.
	MajorEngineVersion     string            `json:"major_engine_version"`
	StandardSupportEndDate time.Time         `json:"standard_support_end_date,omitzero"`
	ExtendedSupportEndDate *time.Time        `json:"extended_support_end_date,omitempty"`
	EndOfLifeDate          *time.Time        `json:"end_of_life_date,omitempty"`
	EngineLifecycleSupport string            `json:"engine_lifecycle_support,omitempty"`
	Tags                   map[string]string `json:"tags,omitempty"`
}

// ServiceSummary aggregates records by service.
type ServiceSummary struct {
	Service     Service         `json:"service"`
	Count       int             `json:"count"`
	SupportCost *SupportCharges `json:"support_cost,omitempty"`
}

// AccountSummary aggregates records by account.
type AccountSummary struct {
	AccountID   string          `json:"account_id"`
	Count       int             `json:"count"`
	SupportCost *SupportCharges `json:"support_cost,omitempty"`
}

// RegionWarning records a service discovery failure in a region.
type RegionWarning struct {
	AccountID string  `json:"account_id"`
	Region    string  `json:"region"`
	Service   Service `json:"service,omitempty"`
	Message   string  `json:"message"`
}

// AccountWarning records an account that could not be prepared for scanning.
type AccountWarning struct {
	AccountID    string `json:"account_id"`
	DisplayAlias string `json:"display_alias,omitempty"`
	Message      string `json:"message"`
}

// ResourceWarning identifies a resource whose support status could not be determined.
type ResourceWarning struct {
	AccountID     string       `json:"account_id"`
	Region        string       `json:"region"`
	Service       Service      `json:"service,omitempty"`
	ResourceType  ResourceType `json:"resource_type"`
	ResourceID    string       `json:"resource_id"`
	Engine        string       `json:"engine"`
	EngineVersion string       `json:"engine_version"`
	Message       string       `json:"message"`
}

// regionScanResult retains discoveries alongside failures in other parts of a region.
type regionScanResult struct {
	Records               []Record
	Warnings              []RegionWarning
	UnclassifiedResources []ResourceWarning
}

// Summary holds aggregate totals for an extended-support scan.
type Summary struct {
	OwnersIncluded bool                                  `json:"owners_included,omitempty"`
	AccountOwners  map[string]accountreview.OwnerContact `json:"account_owners,omitempty"`

	TotalCount             int                            `json:"total_count"`
	ByService              []ServiceSummary               `json:"by_service,omitempty"`
	ByAccount              []AccountSummary               `json:"by_account,omitempty"`
	SkippedRegions         []RegionWarning                `json:"skipped_regions,omitempty"`
	ExcludedRegions        []string                       `json:"excluded_regions,omitempty"`
	SkippedAccounts        []AccountWarning               `json:"skipped_accounts,omitempty"`
	UnclassifiedResources  []ResourceWarning              `json:"unclassified_resources,omitempty"`
	BillingSelection       *BillingSelection              `json:"billing_selection,omitempty"`
	LifecycleWarnings      []string                       `json:"lifecycle_warnings,omitempty"`
	Costs                  *ListCostSummary               `json:"costs,omitempty"`
	ChargesWithoutFindings *ChargesWithoutFindingsSummary `json:"charges_without_findings,omitempty"`

	// PastExtendedSupportResources have reached a known extended-support end or end-of-life date.
	// They are excluded from TotalCount, ByService, ByAccount, and UnclassifiedResources.
	PastExtendedSupportResources []Record `json:"past_extended_support_resources,omitempty"`
}

// Result is the output of Fetch.
type Result struct {
	Records []Record `json:"records"`
	Summary Summary  `json:"summary"`
}

// ParseRegions parses a comma-separated --regions flag.
func ParseRegions(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one region is required")
	}
	return out, nil
}
