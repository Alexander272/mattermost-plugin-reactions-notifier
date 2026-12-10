package main

import (
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestBotReactorIsIgnored(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setUserBot("reactor-id", true)
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("bot reaction created a notification: %#v", post)
	case <-time.After(50 * time.Millisecond):
	}
}
func TestPreviewHiddenForDirectChannelEvenWhenEnabled(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setPostChannelID("source-dm")
	api.setSourceChannel(&model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: true, MessagePreviewScope: "channels"})
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	attachments := post.Attachments()
	if len(attachments) != 1 || attachments[0].Text != "" {
		t.Fatalf("direct-message notification leaked source text: %#v", attachments)
	}
}
func TestPreviewShownInDirectChannelWhenScopeAll(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setPostChannelID("source-dm")
	api.setSourceChannel(&model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: true, MessagePreviewScope: settings.PreviewScopeAll})
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	attachments := post.Attachments()
	if len(attachments) != 1 || attachments[0].Text == "" || attachments[0].Footer != currentMessages().sourcePost {
		t.Fatalf("direct-message notification missing source text preview: %#v", attachments)
	}
}

func TestPreviewUserScopeAllCappedByChannelsCeiling(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setPostChannelID("source-dm")
	api.setSourceChannel(&model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: true, MessagePreviewScope: settings.PreviewScopeChannels})
	settingsManager := settingsManagerForTest(t, p)
	if err := settingsManager.SetPreviewScope("author-id", settings.PreviewScopeAll); err != nil {
		t.Fatalf("SetPreviewScope() error = %v", err)
	}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	attachments := post.Attachments()
	if len(attachments) != 1 || attachments[0].Text != "" {
		t.Fatalf("direct-message notification leaked source text above the admin ceiling: %#v", attachments)
	}
}

func TestDirectMessageNotificationsCanBeDisabledByAdmin(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setPostChannelID("source-dm")
	api.setSourceChannel(&model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: false})
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("direct-message reaction created a notification despite admin setting: %#v", post)
	case <-time.After(50 * time.Millisecond):
	}
}
func TestPauseSuppressesNotificationUntilCleared(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	settingsManager := settingsManagerForTest(t, p)
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := settingsManager.SetMutedUntil("author-id", time.Now().Add(2*time.Hour)); err != nil {
		t.Fatalf("setMutedUntil() error = %v", err)
	}
	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent while paused: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}

	if err := settingsManager.ClearMutedUntil("author-id"); err != nil {
		t.Fatalf("clearMutedUntil() error = %v", err)
	}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after unpause = %q, want mention of fire", post.Message)
	}
}
func TestMutedPostSkipsNotifyReaction(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	settingsManager := settingsManagerForTest(t, p)
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := settingsManager.SetPostMuted("author-id", testPostID); err != nil {
		t.Fatalf("setPostMuted() error = %v", err)
	}
	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent for muted post: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}
}
func TestEmojiFilterSignalOnly(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowImportantFilter: true})
	settingsManager := settingsManagerForTest(t, p)
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := settingsManager.SetEmojiFilter("author-id", settings.EmojiFilterSignal); err != nil {
		t.Fatalf("setEmojiFilter() error = %v", err)
	}
	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "heart"}); err != nil {
		t.Fatalf("notifyReaction(heart) error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("non-signal reaction notified in signal mode: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction(fire) error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("signal reaction notification = %q, want mention of fire", post.Message)
	}

	// Administrator-customised list replaces the built-in one.
	p.setPluginSettings(pluginSettings{AllowImportantFilter: true, SignalEmojis: "heart, rocket"})
	if allowed, err := settingsManager.EmojiAllowed("author-id", "heart"); err != nil || !allowed {
		t.Fatalf("emojiAllowed(heart) = %v, %v; want true", allowed, err)
	}
	if allowed, err := settingsManager.EmojiAllowed("author-id", "fire"); err != nil || allowed {
		t.Fatalf("emojiAllowed(fire) = %v, %v; want false for custom list", allowed, err)
	}
}
