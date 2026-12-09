package extrace

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"testing"
	"time"

	"github.com/openshift-online/finops-tools/core/apilog"
)

// Process-level assertions live in the CLI module to keep core free of process execution.
func TestAPILogOffByDefault(t *testing.T) {
	assertLoggingSilent(t, func() {
		apilog.Log(context.Background(), "Organizations.DescribeAccount account=123456789012")
	})
}

func TestLogCommandOffByDefault(t *testing.T) {
	assertLoggingSilent(t, func() {
		LogCommand(context.Background(), "klist", "-s")
	})
}

func TestLogCommandDoesNotLogWhenWriterNil(t *testing.T) {
	assertLoggingSilent(t, func() {
		ctx := WithWriter(context.Background(), nil)
		LogCommand(ctx, "klist", "-s")
	})
}

func assertLoggingSilent(t *testing.T, log func()) {
	t.Helper()
	const helperEnv = "FINOPS_TEST_SILENT_LOGGING_CHILD"
	if os.Getenv(helperEnv) == t.Name() {
		log()
		// Exit before the test runner writes its own success output.
		os.Exit(0)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$")
	cmd.Env = append(os.Environ(), helperEnv+"="+t.Name())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("logging subprocess failed: %v; stdout=%q stderr=%q", err, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("expected silent logging; stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}
