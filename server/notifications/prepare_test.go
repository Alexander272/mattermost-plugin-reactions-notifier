package notifications

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncatePreview(t *testing.T) {
	t.Parallel()

	if got := truncatePreview("short message"); got != "short message" {
		t.Fatalf("short preview = %q, want unchanged", got)
	}
	long := strings.Repeat("я", maxPreviewRunes+10)
	got := truncatePreview(long)
	if !strings.HasSuffix(got, "…") || !utf8.ValidString(got) {
		t.Fatalf("long preview = %q, want rune-safe truncation with ellipsis", got)
	}
	if runes := utf8.RuneCountInString(got); runes != maxPreviewRunes+1 {
		t.Fatalf("long preview runes = %d, want %d", runes, maxPreviewRunes+1)
	}
}
