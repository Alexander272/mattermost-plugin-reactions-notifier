package settings

import "testing"

func TestMutedPostKeyStaysWithinLengthLimit(t *testing.T) {
	t.Parallel()

	userID := "83p9qdr4r3bn9e95c75bh58fke"
	key := mutedPostKey(userID, userID)
	if n := len([]rune(key)); n > 50 {
		t.Fatalf("muted post key %q has %d runes, want <= 50", key, n)
	}
	if mutedPostKey(userID, "other-post") == key {
		t.Fatal("muted post keys collide for different posts")
	}
}
