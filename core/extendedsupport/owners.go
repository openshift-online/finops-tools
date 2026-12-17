package extendedsupport

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/openshift-online/finops-tools/core/accountreview"
	"github.com/openshift-online/finops-tools/core/cost"
	"github.com/openshift-online/finops-tools/core/parallel"
)

type ListOwnerQuery struct {
	Targets []cost.AccountTarget
	Workers int
	// LoadConfig optionally loads payer/direct-account credentials once per
	// credential source. Nil uses each target's caller-provided AWSConfig.
	LoadConfig func(context.Context, string) (aws.Config, error)
	Resolver   accountreview.OwnerContactResolver
}

// EnrichListOwners adds account contacts after scanning and billing. Contact
// failures preserve all findings and costs; cancellation still aborts the call.
func EnrichListOwners(ctx context.Context, q ListOwnerQuery, result Result) (Result, error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	result.Summary.OwnersIncluded = true
	result.Summary.AccountOwners = make(map[string]accountreview.OwnerContact)
	var targets []cost.AccountTarget
	seen := make(map[string]bool)
	configs := make(map[string]aws.Config)
	failures := make(map[string]error)
	for _, target := range q.Targets {
		if seen[target.AccountID] {
			continue
		}
		seen[target.AccountID] = true
		id := target.CredentialsAccountID()
		if q.LoadConfig != nil {
			if _, loaded := configs[id]; !loaded && failures[id] == nil {
				cfg, err := q.LoadConfig(ctx, id)
				if err != nil {
					if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return result, err
					}
					failures[id] = fmt.Errorf("owner credentials for %s unavailable: %w", id, err)
				} else {
					configs[id] = cfg
				}
			}
			if err := failures[id]; err != nil {
				result.Summary.AccountOwners[target.AccountID] = accountreview.OwnerContact{OwnerError: err.Error()}
				continue
			}
			target.AWSConfig = configs[id]
		}
		targets = append(targets, target)
	}
	contacts := make([]accountreview.OwnerContact, len(targets))
	workers := min(parallel.WorkersOrDefault(q.Workers), 5)
	if err := parallel.ForEach(ctx, workers, len(targets), func(ctx context.Context, i int) error {
		target := targets[i]
		contact, err := q.Resolver.Resolve(ctx, target.AWSConfig, target.AccountID, target.CredentialsAccountID())
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if err != nil {
			contact.OwnerError = err.Error()
		}
		contacts[i] = contact
		return ctx.Err()
	}); err != nil {
		return result, err
	}
	for i, target := range targets {
		result.Summary.AccountOwners[target.AccountID] = contacts[i]
	}
	return result, ctx.Err()
}
