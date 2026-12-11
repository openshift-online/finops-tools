package cmd

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/openshift-online/finops-tools/cli/internal/configstore"
	"github.com/openshift-online/finops-tools/core/cost"
	"github.com/openshift-online/finops-tools/core/extendedsupport"
	"github.com/spf13/cobra"
)

var (
	extendedSupportListEnrichOwners    = enrichExtendedSupportListOwnersImpl
	fetchExtendedSupportListOwners     = extendedsupport.EnrichListOwners
	loadExtendedSupportListOwnerConfig = loadAWSConfigForCredentialsAccount
)

func enrichExtendedSupportListOwnersImpl(cmd *cobra.Command, cfg configstore.File, targets []cost.AccountTarget, result extendedsupport.Result) (extendedsupport.Result, error) {
	return fetchExtendedSupportListOwners(awsCommandContext(cmd), extendedsupport.ListOwnerQuery{
		Targets: targets, Workers: extendedSupportListWorkers,
		LoadConfig: func(ctx context.Context, id string) (aws.Config, error) {
			return loadExtendedSupportListOwnerConfig(ctx, cfg, id, awsFlags.CredentialsFile)
		},
	}, result)
}
