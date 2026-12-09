package notifications

import (
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestRemovingFirstReactionDoesNotMoveMaximumWait(t *testing.T) {
	t.Parallel()

	manager := newTestManager(Text{})
	defer manager.Close()
	first := &model.Reaction{PostId: "post-id", UserId: "alice-id", EmojiName: "fire"}
	second := &model.Reaction{PostId: "post-id", UserId: "bob-id", EmojiName: "heart"}
	firstReservation, _ := manager.Reserve(first)
	manager.Confirm(firstReservation, "author-id")

	manager.mu.Lock()
	startedAt := manager.batches["post-id"].startedAt
	manager.mu.Unlock()

	secondReservation, _ := manager.Reserve(second)
	manager.Confirm(secondReservation, "author-id")
	manager.RemoveReaction(first)

	manager.mu.Lock()
	gotStartedAt := manager.batches["post-id"].startedAt
	manager.mu.Unlock()
	if !gotStartedAt.Equal(startedAt) {
		t.Fatalf("maximum wait start moved from %v to %v", startedAt, gotStartedAt)
	}

	// Guard against accidental use of immediate timers in this test helper.
	if manager.debounce < time.Hour {
		t.Fatalf("test manager debounce = %v, want at least an hour", manager.debounce)
	}
}
