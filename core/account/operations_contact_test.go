package account

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/openshift-online/finops-tools/core/apilog"
)

type operationsContactHTTPClient func(*http.Request) (*http.Response, error)

func (f operationsContactHTTPClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestGetOperationsContactEmail(t *testing.T) {
	for _, tc := range []struct {
		name, accountID, body, errorType, wantEmail, wantError string
		status                                                 int
		missing                                                bool
	}{
		{name: "member", accountID: "111111111111", body: `{"AlternateContact":{"EmailAddress":" Ops-Team@Example.COM "}}`, wantEmail: "ops-team@example.com"},
		{name: "caller", body: `{"AlternateContact":{"EmailAddress":"ops@example.com"}}`, wantEmail: "ops@example.com"},
		{name: "not configured", status: 404, errorType: "ResourceNotFoundException", body: `{"message":"not configured"}`, missing: true},
		{name: "no contact returned", body: `{}`, missing: true},
		{name: "empty email", body: `{"AlternateContact":{"EmailAddress":" "}}`, missing: true},
		{name: "invalid email", body: `{"AlternateContact":{"EmailAddress":"not an email@"}}`, wantError: "operations contact email invalid"},
		{name: "access denied", status: 403, errorType: "AccessDeniedException", body: `{"message":"trusted access required"}`, wantError: "AccessDeniedException"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			cfg := aws.Config{
				Region: "us-west-2", RetryMaxAttempts: 1,
				Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
					return aws.Credentials{AccessKeyID: "test-key", SecretAccessKey: "test-secret"}, nil
				}),
				HTTPClient: operationsContactHTTPClient(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.Method != http.MethodPost || r.URL.Path != "/getAlternateContact" || r.URL.Host != "account.us-east-1.amazonaws.com" {
						t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
					}
					var input map[string]string
					if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["AlternateContactType"] != "OPERATIONS" || input["AccountId"] != tc.accountID {
						t.Fatal(input, err)
					}
					if _, exists := input["AccountId"]; tc.accountID == "" && exists {
						t.Fatal("caller contact must omit AccountId")
					}
					status := tc.status
					if status == 0 {
						status = http.StatusOK
					}
					return &http.Response{
						StatusCode: status, Request: r,
						Header: http.Header{"Content-Type": {"application/json"}, "X-Amzn-Errortype": {tc.errorType}},
						Body:   io.NopCloser(strings.NewReader(tc.body)),
					}, nil
				}),
			}
			var logs []string
			ctx := apilog.WithLog(context.Background(), func(line string) { logs = append(logs, line) })
			email, err := GetOperationsContactEmail(ctx, cfg, tc.accountID)
			if email != tc.wantEmail || calls != 1 || len(logs) != 1 || !strings.Contains(logs[0], "Account.GetAlternateContact") || strings.Contains(logs[0], "@") {
				t.Fatal(email, err, calls, logs)
			}
			if tc.missing {
				if !errors.Is(err, ErrOperationsContactNotFound) {
					t.Fatalf("got %v, want missing operations contact", err)
				}
			} else if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || errors.Is(err, ErrOperationsContactNotFound) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
