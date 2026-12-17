package account

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	accountapi "github.com/aws/aws-sdk-go-v2/service/account"
	accounttypes "github.com/aws/aws-sdk-go-v2/service/account/types"
	"github.com/openshift-online/finops-tools/core/apilog"
)

// ErrOperationsContactNotFound means the account has no operations contact email.
var ErrOperationsContactNotFound = errors.New("operations contact not configured")

// GetOperationsContactEmail retrieves the OPERATIONS alternate contact using the
// caller's credentials. An empty accountID requests the caller's own contact;
// management accounts must omit their own ID when calling Account Management.
func GetOperationsContactEmail(ctx context.Context, cfg aws.Config, accountID string) (string, error) {
	input := &accountapi.GetAlternateContactInput{AlternateContactType: accounttypes.AlternateContactTypeOperations}
	label := "caller"
	if accountID = strings.TrimSpace(accountID); accountID != "" {
		input.AccountId = aws.String(accountID)
		label = accountID
	}
	client := accountapi.NewFromConfig(cfg, func(options *accountapi.Options) {
		options.Region = "us-east-1"
	})
	apilog.Log(ctx, fmt.Sprintf("Account.GetAlternateContact account=%s type=OPERATIONS", label))
	out, err := client.GetAlternateContact(ctx, input)
	if err != nil {
		var missing *accounttypes.ResourceNotFoundException
		if errors.As(err, &missing) {
			return "", ErrOperationsContactNotFound
		}
		return "", fmt.Errorf("Account.GetAlternateContact: %w", err)
	}
	if out == nil {
		return "", fmt.Errorf("Account.GetAlternateContact returned no response")
	}
	if out.AlternateContact == nil || strings.TrimSpace(aws.ToString(out.AlternateContact.EmailAddress)) == "" {
		return "", ErrOperationsContactNotFound
	}
	address, err := mail.ParseAddress(strings.TrimSpace(aws.ToString(out.AlternateContact.EmailAddress)))
	if err != nil {
		return "", fmt.Errorf("operations contact email invalid: %w", err)
	}
	return strings.ToLower(address.Address), nil
}
