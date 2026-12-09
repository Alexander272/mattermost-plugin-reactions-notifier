package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestReactionSummaryIsDroppedWhenNotificationsAreDisabledWhileWaiting(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.directChannelStarted = make(chan struct{})
	api.continueDirectChannel = make(chan struct{})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	<-api.directChannelStarted
	if err := p.settingsManagerSnapshot().SetNotificationsEnabled("author-id", false); err != nil {
		t.Fatalf("setNotificationsEnabled() error = %v", err)
	}
	close(api.continueDirectChannel)

	select {
	case post := <-api.postCreated:
		t.Fatalf("unexpected notification after disabling: %#v", post)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestReactionSummaryHonorsMaximumWait(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 500*time.Millisecond, 30*time.Millisecond)
	defer p.reactionManagerSnapshot().Close()

	for _, emoji := range []string{"fire", "heart"} {
		if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: emoji}); err != nil {
			t.Fatalf("notifyReaction(%q) error = %v", emoji, err)
		}
	}

	select {
	case <-api.postCreated:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("reaction summary was not sent at the maximum wait deadline")
	}
}

func TestUnconfirmedReactionDoesNotBlockMaximumWait(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, 30*time.Millisecond)
	defer p.reactionManagerSnapshot().Close()
	confirmedReaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	pendingReaction := &model.Reaction{PostId: testPostID, UserId: "pending-id", EmojiName: "heart"}
	confirmedReservation, _ := p.reactionManagerSnapshot().Reserve(confirmedReaction)
	pendingReservation, _ := p.reactionManagerSnapshot().Reserve(pendingReaction)
	p.reactionManagerSnapshot().Confirm(confirmedReservation, "author-id")

	post := waitForPost(t, api.postCreated)
	want := fmt.Sprintf(currentMessages().singleReaction, "alice", "fire", testSiteURL+"/_redirect/pl/"+testPostID)
	if post.Message != want {
		t.Fatalf("message = %q, want %q", post.Message, want)
	}
	p.reactionManagerSnapshot().Cancel(pendingReservation)
}
