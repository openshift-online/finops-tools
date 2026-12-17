package accountreview

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	coreaccount "github.com/openshift-online/finops-tools/core/account"
)

// OwnerContact holds an operations email or a raw account owner tag fallback.
type OwnerContact struct {
	OwnerEmail string `json:"owner_email,omitempty"`
	OwnerError string `json:"owner_error,omitempty"`
	OwnerNote  string `json:"owner_note,omitempty"`
}

// OwnerContactResolver uses caller-provided credentials. Nil operations use the
// standard Account Management and Organizations clients.
type OwnerContactResolver struct {
	GetOperationsContactEmail func(context.Context, aws.Config, string) (string, error)
	ListTags                  func(context.Context, aws.Config, string) ([]coreaccount.Tag, error)
}

// Resolve prefers the operations contact, falling back only when it is absent.
// credentialsAccountID identifies the caller so its own contact omits AccountId.
func (r OwnerContactResolver) Resolve(ctx context.Context, cfg aws.Config, accountID, credentialsAccountID string) (OwnerContact, error) {
	if err := ctx.Err(); err != nil {
		return OwnerContact{}, err
	}
	getContact := r.GetOperationsContactEmail
	if getContact == nil {
		getContact = coreaccount.GetOperationsContactEmail
	}
	contactID := accountID
	if accountID == credentialsAccountID {
		contactID = ""
	}
	email, err := getContact(ctx, cfg, contactID)
	if err == nil {
		return OwnerContact{OwnerEmail: email}, nil
	}
	if !errors.Is(err, coreaccount.ErrOperationsContactNotFound) {
		return OwnerContact{}, err
	}
	listTags := r.ListTags
	if listTags == nil {
		listTags = coreaccount.ListTags
	}
	tags, err := listTags(ctx, cfg, accountID)
	if err != nil {
		return OwnerContact{}, fmt.Errorf("list account tags: %w", err)
	}
	value, err := ResolveOwnerTagValue(tags)
	if err != nil {
		return OwnerContact{}, err
	}
	return OwnerContact{OwnerEmail: value, OwnerNote: "No operations contact; using account owner tag."}, nil
}
