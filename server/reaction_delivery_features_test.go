package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestSentClaimReleasedWhenCreatePostFails(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setCreateErr(model.NewAppError("test", "temporary failure", nil, "", http.StatusInternalServerError))
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}

	// The send is attempted (and fails), so the dedup claim must be
	// released rather than hiding the reaction for the whole TTL.
	_ = waitForPost(t, api.postCreated)
	released := false
	for range 50 {
		api.mu.Lock()
		keys := make([]string, 0, len(api.kv))
		for key := range api.kv {
			if strings.HasPrefix(key, "sent_") {
				keys = append(keys, key)
			}
		}
		api.mu.Unlock()
		activeClaim := false
		for _, key := range keys {
			if value, appErr := api.KVGet(key); appErr == nil && len(value) > 0 {
				activeClaim = true
				break
			}
		}
		if !activeClaim {
			released = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !released {
		t.Fatal("dedup claim was not released after CreatePost failure")
	}

	// A later re-add of the same reaction still notifies.
	api.setCreateErr(nil)
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after recovery = %q, want mention of fire", post.Message)
	}
}
