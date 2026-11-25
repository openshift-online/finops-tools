package shared

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"os"
	"strings"
	"testing"
)

//go:embed assets/fonts/*.woff2
var fontTestFS embed.FS

//go:embed assets/tokens.css assets/report.css
var cssTestFS embed.FS

// TestInlineCSSOrderAndContent asserts the structure and content of the
// generated CSS: order of the three parts (@font-face, tokens, components),
// presence of key tokens, light-only theme, self-contained (no imports or
// network URIs), and exactly four embedded font faces.
func TestInlineCSSOrderAndContent(t *testing.T) {
	css := string(InlineCSS())

	// Order: @font-face before :root (tokens) before .shell (components).
	fontFaceIdx := strings.Index(css, "@font-face")
	rootIdx := strings.Index(css, ":root")
	shellIdx := strings.Index(css, ".shell")

	if fontFaceIdx == -1 {
		t.Error("CSS does not contain @font-face")
	}
	if rootIdx == -1 {
		t.Error("CSS does not contain :root")
	}
	if shellIdx == -1 {
		t.Error("CSS does not contain .shell")
	}
	if fontFaceIdx >= rootIdx {
		t.Errorf("@font-face must come before :root; got @font-face at %d, :root at %d", fontFaceIdx, rootIdx)
	}
	if rootIdx >= shellIdx {
		t.Errorf(":root must come before .shell; got :root at %d, .shell at %d", rootIdx, shellIdx)
	}

	// Key tokens survived the copy.
	if !strings.Contains(css, "--series-1: #3153A0") {
		t.Error("CSS missing expected token: --series-1: #3153A0")
	}
	if !strings.Contains(css, "--div-6: #FFFFFF") {
		t.Error("CSS missing expected token: --div-6: #FFFFFF")
	}

	// Tone classes (R-4.2a): .bad and .good exist, .flat does not.
	if !strings.Contains(css, ".bad {") {
		t.Error("CSS missing .bad class")
	}
	if !strings.Contains(css, ".good {") {
		t.Error("CSS missing .good class")
	}
	if strings.Contains(css, ".flat {") || strings.Contains(css, ".flat,") || strings.Contains(css, ".flat:") {
		t.Error("CSS must not contain .flat class (R-4.2a)")
	}

	// Light-only theme (R-4.2).
	if !strings.Contains(css, "color-scheme: light") {
		t.Error("CSS missing color-scheme: light declaration")
	}
	if strings.Contains(css, "prefers-color-scheme") {
		t.Error("CSS must not contain prefers-color-scheme media query (R-4.2)")
	}

	// Self-contained (R-3.5): no imports, no network URIs.
	if strings.Contains(css, "@import") {
		t.Error("CSS must not contain @import (R-3.5)")
	}
	if strings.Contains(css, "http://") {
		t.Error("CSS must not contain http:// (R-3.5)")
	}
	if strings.Contains(css, "https://") {
		t.Error("CSS must not contain https:// (R-3.5)")
	}

	// Exactly four @font-face declarations (one per font file).
	fontFaceCount := strings.Count(css, "@font-face")
	if fontFaceCount != 4 {
		t.Errorf("Expected 4 @font-face declarations, got %d", fontFaceCount)
	}
}

// TestEmbeddedFontsAreWOFF2 verifies that each of the four vendored font files
// begins with the WOFF2 magic bytes ("wOF2") and is under 40 KB.
func TestEmbeddedFontsAreWOFF2(t *testing.T) {
	fonts := []struct {
		name     string
		maxBytes int
	}{
		{"assets/fonts/IBMPlexSans-Regular-Latin1.woff2", 40960},
		{"assets/fonts/IBMPlexSans-SemiBold-Latin1.woff2", 40960},
		{"assets/fonts/IBMPlexMono-Regular-Latin1.woff2", 40960},
		{"assets/fonts/IBMPlexMono-SemiBold-Latin1.woff2", 40960},
	}

	for _, font := range fonts {
		t.Run(font.name, func(t *testing.T) {
			data, err := fontTestFS.ReadFile(font.name)
			if err != nil {
				t.Fatalf("Failed to read %s: %v", font.name, err)
			}

			// WOFF2 magic: "wOF2" in ASCII.
			if len(data) < 4 {
				t.Fatalf("%s is too short: %d bytes", font.name, len(data))
			}
			magic := string(data[:4])
			if magic != "wOF2" {
				t.Errorf("%s has wrong magic bytes: got %q, want %q", font.name, magic, "wOF2")
			}

			// Size check.
			if len(data) > font.maxBytes {
				t.Errorf("%s is too large: %d bytes (max %d)", font.name, len(data), font.maxBytes)
			}
		})
	}
}

// TestOFLLicensePresent verifies the OFL license file is present and contains
// the expected license text.
func TestOFLLicensePresent(t *testing.T) {
	licensePath := "/Users/aaronrhoney/Desktop/finops-tools/cli/internal/report/shared/assets/fonts/OFL.txt"
	data, err := os.ReadFile(licensePath)
	if err != nil {
		t.Fatalf("Failed to read %s: %v", licensePath, err)
	}

	content := string(data)
	if !strings.Contains(content, "SIL OPEN FONT LICENSE") {
		t.Error("OFL.txt does not contain expected license header")
	}
}

// TestVendoredStylesheetsAreUnmodified asserts that tokens.css and report.css
// match their upstream SHA-256 digests. This enforces R-1.3: these files are
// copies, and any change is an upstream change re-vendored here. The digests
// are updated in the same commit that re-vendors the file.
func TestVendoredStylesheetsAreUnmodified(t *testing.T) {
	// These digests were recorded from the upstream files at vendoring time.
	// They must be updated in the same commit that re-vendors the file.
	const (
		tokensDigest = "6b671d4ea0d6bf7eb772d6eb11fb527e94ead2e0d423cf513213d7c1d383ce0d"
		reportDigest = "cae601d4bf5d6d72ee3129c26436a0e4d0917910b511ecae87d90d436b4c954d"
	)

	tests := []struct {
		name           string
		expectedDigest string
	}{
		{"assets/tokens.css", tokensDigest},
		{"assets/report.css", reportDigest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.expectedDigest == "" {
				t.Skip("Digest not yet recorded")
			}

			data, err := cssTestFS.ReadFile(tt.name)
			if err != nil {
				t.Fatalf("Failed to read %s: %v", tt.name, err)
			}

			actual := fmt.Sprintf("%x", sha256.Sum256(data))
			if actual != tt.expectedDigest {
				t.Errorf("%s digest mismatch:\n  got:  %s\n  want: %s", tt.name, actual, tt.expectedDigest)
			}
		})
	}
}
