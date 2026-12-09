package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestChannelAllowsNotificationsRespectsChannelNotifyProps(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		channelType model.ChannelType
		props       model.StringMap
		want        bool
	}{
		{name: "default props allow", channelType: model.ChannelTypeOpen, props: model.GetDefaultChannelNotifyProps(), want: true},
		{name: "muted open channel suppresses", channelType: model.ChannelTypeOpen, props: model.StringMap{model.MarkUnreadNotifyProp: model.ChannelMarkUnreadMention}, want: false},
		{name: "muted group channel suppresses", channelType: model.ChannelTypeGroup, props: model.StringMap{model.MarkUnreadNotifyProp: model.ChannelMarkUnreadMention}, want: false},
		{name: "mark_unread mention ignored for direct", channelType: model.ChannelTypeDirect, props: model.StringMap{model.MarkUnreadNotifyProp: model.ChannelMarkUnreadMention}, want: true},
		{name: "push none suppresses", channelType: model.ChannelTypeOpen, props: model.StringMap{model.PushNotifyProp: model.ChannelNotifyNone}, want: false},
		{name: "desktop none suppresses", channelType: model.ChannelTypeOpen, props: model.StringMap{model.DesktopNotifyProp: model.ChannelNotifyNone}, want: false},
		{name: "push none suppresses for direct too", channelType: model.ChannelTypeDirect, props: model.StringMap{model.PushNotifyProp: model.ChannelNotifyNone}, want: false},
		{name: "mention levels still allow", channelType: model.ChannelTypeOpen, props: model.StringMap{model.PushNotifyProp: model.ChannelNotifyMention, model.DesktopNotifyProp: model.ChannelNotifyMention}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{channelMember: &model.ChannelMember{NotifyProps: tc.props}}
			p := &Plugin{api: api, botID: "bot-id"}
			settingsManager := settingsManagerForTest(t, p)
			allowed, err := settingsManager.ChannelAllowsNotifications("author-id", "channel-id", tc.channelType)
			if err != nil {
				t.Fatalf("channelAllowsNotifications() error = %v", err)
			}
			if allowed != tc.want {
				t.Fatalf("channelAllowsNotifications() = %v, want %v (props %#v)", allowed, tc.want, tc.props)
			}
		})
	}

	// Membership lookup failure must fail closed.
	api := &fakeMattermostAPI{channelMemberErr: model.NewAppError("test", "not a member", nil, "", http.StatusNotFound)}
	p := &Plugin{api: api, botID: "bot-id"}
	settingsManager := settingsManagerForTest(t, p)
	allowed, err := settingsManager.ChannelAllowsNotifications("author-id", "channel-id", model.ChannelTypePrivate)
	if err == nil || allowed {
		t.Fatalf("lookup failure: allowed=%v err=%v, want false with error", allowed, err)
	}
}
func TestMutedSourceChannelSuppressesAndReleasesClaims(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setPostChannelID("source-channel")
	api.setSourceChannel(&model.Channel{Id: "source-channel", Type: model.ChannelTypeOpen})
	api.setChannelMember(&model.ChannelMember{NotifyProps: model.StringMap{model.MarkUnreadNotifyProp: model.ChannelMarkUnreadMention}})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent for muted source channel: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}

	// Claims were released: unmuting the channel lets the same reaction notify.
	api.setChannelMember(&model.ChannelMember{NotifyProps: model.GetDefaultChannelNotifyProps()})
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after unmute = %q, want mention of fire", post.Message)
	}
}
func TestPresenceAllowsSuppressesDndInEveryMode(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		mode   string
		status string
		want   bool
	}{
		{name: "always + dnd suppresses", mode: settings.PresenceModeAlways, status: model.StatusDnd, want: false},
		{name: "away + dnd suppresses", mode: settings.PresenceModeAway, status: model.StatusDnd, want: false},
		{name: "always + online allows", mode: settings.PresenceModeAlways, status: model.StatusOnline, want: true},
		{name: "away + online suppresses", mode: settings.PresenceModeAway, status: model.StatusOnline, want: false},
		{name: "away + away allows", mode: settings.PresenceModeAway, status: model.StatusAway, want: true},
		{name: "always + offline allows", mode: settings.PresenceModeAlways, status: model.StatusOffline, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{
				kv:     map[string][]byte{settings.PresenceKeyPrefix + "author-id": []byte(tc.mode)},
				status: &model.Status{UserId: "author-id", Status: tc.status},
			}
			p := &Plugin{api: api, botID: "bot-id"}
			settingsManager := settingsManagerForTest(t, p)
			allowed, err := settingsManager.PresenceAllows("author-id")
			if err != nil {
				t.Fatalf("presenceAllows() error = %v", err)
			}
			if allowed != tc.want {
				t.Fatalf("presenceAllows(mode=%q status=%q) = %v, want %v", tc.mode, tc.status, allowed, tc.want)
			}
		})
	}
}
func TestSystemMessageAndDeletedPostAreIgnored(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		mutate func(post *model.Post)
	}{
		{name: "system message", mutate: func(post *model.Post) { post.Type = "system_add_to_channel" }},
		{name: "deleted post", mutate: func(post *model.Post) { post.DeleteAt = 1720000001000 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := reactionTestAPI()
			tc.mutate(api.post)
			p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
			newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
			defer p.reactionManagerSnapshot().Close()

			if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
				t.Fatalf("notifyReaction() error = %v", err)
			}
			select {
			case post := <-api.postCreated:
				t.Fatalf("notification created for %s: %#v", tc.name, post)
			case <-time.After(80 * time.Millisecond):
			}
		})
	}
}
func TestPostDeletedDuringAggregationWindowIsNotNotified(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	// Long debounce so the deletion lands inside the window.
	newTestReactionManager(t, p, 250*time.Millisecond, 10*time.Second)
	defer p.reactionManagerSnapshot().Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	api.setPostDeleteAt(1720000001000)

	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent for post deleted during window: %#v", post)
	case <-time.After(450 * time.Millisecond):
	}
}
func TestThreadAllowsUnfollowedThread(t *testing.T) {
	t.Parallel()

	post := &model.Post{Id: "root-id"}
	for _, tc := range []struct {
		name      string
		followers []string
		want      bool
	}{
		{name: "author follows", followers: []string{"author-id", "other-id"}, want: true},
		{name: "author unfollowed", followers: []string{"other-id"}, want: false},
		{name: "no memberships recorded", followers: nil, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{threadFollowers: tc.followers}
			p := &Plugin{api: api, botID: "bot-id"}
			settingsManager := settingsManagerForTest(t, p)
			allowed, err := settingsManager.ThreadAllows("author-id", post)
			if err != nil {
				t.Fatalf("threadAllows() error = %v", err)
			}
			if allowed != tc.want {
				t.Fatalf("threadAllows() = %v, want %v", allowed, tc.want)
			}
		})
	}

	// Lookup errors (e.g. older server without the API) fail open.
	api := &fakeMattermostAPI{threadFollowersErr: model.NewAppError("test", "unavailable", nil, "", http.StatusNotImplemented)}
	p := &Plugin{api: api, botID: "bot-id"}
	settingsManager := settingsManagerForTest(t, p)
	allowed, err := settingsManager.ThreadAllows("author-id", post)
	if !allowed || err == nil {
		t.Fatalf("lookup failure: allowed=%v err=%v, want true with error", allowed, err)
	}
}
func TestUnfollowedThreadSuppressesAndReleasesClaims(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.setThreadFollowers([]string{"someone-else"})
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, 5*time.Millisecond, time.Second)
	defer p.reactionManagerSnapshot().Close()

	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent for unfollowed thread: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}

	api.setThreadFollowers([]string{"author-id"})
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after refollow = %q, want mention of fire", post.Message)
	}
}
