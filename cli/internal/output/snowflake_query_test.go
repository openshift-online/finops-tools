package output

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	coresnowflake "github.com/openshift-online/finops-tools/core/snowflake"
)

func fixtureSnowflakeQueryResult() coresnowflake.QueryResult {
	return coresnowflake.QueryResult{
		Columns: []string{"USER", "ROLE"},
		Rows: [][]string{
			{"alice", "ANALYST"},
			{"bob", "ADMIN"},
		},
	}
}

func TestWriteSnowflakeQueryPretty(t *testing.T) {
	var buf strings.Builder
	if err := WriteSnowflakeQueryResult(&buf, FormatPrettyPrint, fixtureSnowflakeQueryResult()); err != nil {
		t.Fatal(err)
	}
	out := stripANSI(buf.String())
	for _, want := range []string{
		"2 rows",
		"Query results",
		"USER",
		"ROLE",
		"alice",
		"ANALYST",
		"bob",
		"ADMIN",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestWriteSnowflakeQueryPrettyEmptyRowsShowsColumns(t *testing.T) {
	result := coresnowflake.QueryResult{
		Columns: []string{"USER", "ROLE"},
	}
	var buf strings.Builder
	if err := WriteSnowflakeQueryResult(&buf, FormatPrettyPrint, result); err != nil {
		t.Fatal(err)
	}
	out := stripANSI(buf.String())
	for _, want := range []string{
		"0 rows",
		"USER",
		"ROLE",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestWriteSnowflakeQueryPrettyNullCell(t *testing.T) {
	result := coresnowflake.QueryResult{
		Columns: []string{"BEFORE", "EMPTY", "AFTER"},
		Rows:    [][]string{{"before-value", "", "after-value"}},
	}
	var buf strings.Builder
	if err := WriteSnowflakeQueryResult(&buf, FormatPrettyPrint, result); err != nil {
		t.Fatal(err)
	}
	out := stripANSI(buf.String())
	var dataRows [][]string
	for _, line := range strings.Split(out, "\n") {
		cells := strings.Split(line, "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		// Locate the data row so header separator dashes cannot satisfy the assertion.
		if cells[0] == "before-value" {
			dataRows = append(dataRows, cells)
		}
	}
	if len(dataRows) != 1 {
		t.Fatalf("got %d matching data rows, want 1:\n%s", len(dataRows), out)
	}
	want := []string{"before-value", "-", "after-value"}
	if !slices.Equal(dataRows[0], want) {
		t.Fatalf("data row = %q, want %q:\n%s", dataRows[0], want, out)
	}
}

func TestWriteSnowflakeQueryJSON(t *testing.T) {
	var buf strings.Builder
	if err := WriteSnowflakeQueryResult(&buf, FormatJSON, fixtureSnowflakeQueryResult()); err != nil {
		t.Fatal(err)
	}
	var decoded coresnowflake.QueryResult
	if err := json.Unmarshal([]byte(buf.String()), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Columns) != 2 || len(decoded.Rows) != 2 {
		t.Fatalf("decoded = %+v", decoded)
	}
}

func TestWriteSnowflakeQueryCSV(t *testing.T) {
	var buf strings.Builder
	if err := WriteSnowflakeQueryResult(&buf, FormatCSV, fixtureSnowflakeQueryResult()); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"USER,ROLE",
		"alice,ANALYST",
		"bob,ADMIN",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
