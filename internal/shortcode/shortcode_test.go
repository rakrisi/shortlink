package shortcode

import (
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	code, err := Generate(7)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(code) != 7 {
		t.Fatalf("length = %d, want 7", len(code))
	}
	for _, r := range code {
		if !strings.ContainsRune(alphabet, r) {
			t.Fatalf("code %q contains non-Base62 rune %q", code, r)
		}
	}

	other, err := Generate(7)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if code == other {
		t.Fatalf("two generated codes matched: %q", code)
	}
}

func TestGenerateRejectsNonPositiveLength(t *testing.T) {
	if _, err := Generate(0); err == nil {
		t.Fatal("expected error for zero length")
	}
}
