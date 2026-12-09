package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestNotifyReactionIsDisabledByDefault(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{Id: testPostID, UserId: "author-id"},
		kv:   map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
	}
}

func TestNotifyReactionSendsMentionAndPermalinkWhenEnabled(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{
			Id:        testPostID,
			UserId:    "author-id",
			ChannelId: "channel-id",
			Message:   "Исходное сообщение",
			CreateAt:  1720000000000,
		},
		users: map[string]*model.User{
			"reactor-id": {Id: "reactor-id", Username: "alice"},
			"author-id":  {Id: "author-id", Username: "v.peyter", FirstName: "Владислав", LastName: "Пейтер"},
		},
		channel:     &model.Channel{Id: "dm-id"},
		postCreated: make(chan *model.Post, 1),
		kv: map[string][]byte{
			settings.PreferenceKeyPrefix + "author-id": []byte("true"),
		},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: true, IncludeMessagePreview: true})
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	err := p.notifyReaction(&model.Reaction{
		PostId:    testPostID,
		UserId:    "reactor-id",
		EmojiName: "fire",
	})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	createdPost := waitForPost(t, api.postCreated)
	if createdPost.ChannelId != "dm-id" || createdPost.UserId != "bot-id" {
		t.Fatalf("unexpected notification destination: %#v", createdPost)
	}
	wantMessage := fmt.Sprintf(currentMessages().singleReaction, "alice", "fire", "https://chat.example.com/_redirect/pl/"+testPostID)
	if createdPost.Message != wantMessage {
		t.Fatalf("message = %q, want %q", createdPost.Message, wantMessage)
	}
	attachments := createdPost.Attachments()
	if len(attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(attachments))
	}
	attachment := attachments[0]
	wantPermalink := testSiteURL + "/_redirect/pl/" + testPostID
	if attachment.AuthorName != "Владислав Пейтер" || attachment.AuthorIcon != testSiteURL+"/api/v4/users/author-id/image" {
		t.Fatalf("unexpected attachment author: %#v", attachment)
	}
	if attachment.Title != currentMessages().goToPost || attachment.TitleLink != wantPermalink || attachment.Text != "Исходное сообщение" || attachment.Footer != currentMessages().sourcePost {
		t.Fatalf("unexpected source post context: %#v", attachment)
	}
	assertSettingsButton(t, createdPost, currentMessages().disableButton, false, false)
}

func TestNotifyReactionGroupsUniqueReactionsFromOneUser(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 10*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	for _, emoji := range []string{"fire", "fire", "heart"} {
		if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: emoji}); err != nil {
			t.Fatalf("notifyReaction(%q) error = %v", emoji, err)
		}
	}

	post := waitForPost(t, api.postCreated)
	want := fmt.Sprintf(currentMessages().sameUserReactions, "alice", ":fire: :heart:", testSiteURL+"/_redirect/pl/"+testPostID)
	if post.Message != want {
		t.Fatalf("message = %q, want %q", post.Message, want)
	}
}

func TestRemovedReactionIsExcludedFromSummary(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 10*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	for _, emoji := range []string{"fire", "heart"} {
		if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: emoji}); err != nil {
			t.Fatalf("notifyReaction(%q) error = %v", emoji, err)
		}
	}
	p.ReactionHasBeenRemoved(nil, &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "heart"})

	post := waitForPost(t, api.postCreated)
	want := fmt.Sprintf(currentMessages().singleReaction, "alice", "fire", testSiteURL+"/_redirect/pl/"+testPostID)
	if post.Message != want {
		t.Fatalf("message = %q, want %q", post.Message, want)
	}
}

func TestRemovedReactionDuringValidationIsNotQueued(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.getPostStarted = make(chan struct{})
	api.continueGetPost = make(chan struct{})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 10*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()
	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	done := make(chan error, 1)

	go func() {
		done <- p.notifyReaction(reaction)
	}()
	<-api.getPostStarted
	p.ReactionHasBeenRemoved(nil, reaction)
	close(api.continueGetPost)
	if err := <-done; err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}

	select {
	case post := <-api.postCreated:
		t.Fatalf("removed reaction was sent: %#v", post)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRemovedReactionDuringSummaryPreparationIsExcluded(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.directChannelStarted = make(chan struct{})
	api.continueDirectChannel = make(chan struct{})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()
	fire := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire", CreateAt: 1}
	heart := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "heart", CreateAt: 2}

	if err := p.notifyReaction(fire); err != nil {
		t.Fatalf("notifyReaction(fire) error = %v", err)
	}
	if err := p.notifyReaction(heart); err != nil {
		t.Fatalf("notifyReaction(heart) error = %v", err)
	}
	<-api.directChannelStarted
	p.ReactionHasBeenRemoved(nil, heart)
	close(api.continueDirectChannel)

	post := waitForPost(t, api.postCreated)
	want := fmt.Sprintf(currentMessages().singleReaction, "alice", "fire", testSiteURL+"/_redirect/pl/"+testPostID)
	if post.Message != want {
		t.Fatalf("message = %q, want %q", post.Message, want)
	}
}
