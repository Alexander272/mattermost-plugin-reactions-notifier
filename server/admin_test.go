package main

import (
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestAdminStatsCommandReportsEnabledUsers(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		hasPermission: true,
		users:         map[string]*model.User{"admin-id": {Id: "admin-id", Username: "admin", Locale: "ru"}},
		listedUsers: []*model.User{
			{Id: "charlie-id", Username: "charlie"},
			{Id: "alice-id", Username: "alice"},
			{Id: "disabled-id", Username: "disabled"},
			{Id: "bot-user-id", Username: "enabled-bot", IsBot: true},
		},
		channel: &model.Channel{Id: "dm-id"},
		kv: map[string][]byte{
			settings.PreferenceKeyPrefix + "alice-id":    []byte("true"),
			settings.PreferenceKeyPrefix + "charlie-id":  []byte("true"),
			settings.PreferenceKeyPrefix + "disabled-id": []byte("false"),
			settings.PreferenceKeyPrefix + "bot-user-id": []byte("true"),
		},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	p.MessageHasBeenPosted(nil, &model.Post{UserId: "admin-id", ChannelId: "dm-id", Message: " getuserspls "})

	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	report := api.createdPosts[0]
	if report.UserId != "bot-id" || report.ChannelId != "dm-id" {
		t.Fatalf("unexpected report destination: %#v", report)
	}
	// The admin's Russian locale must win over the build fallback language,
	// including in the English-language test build.
	if report.Message != messagesFor("ru").enabledUsersHeader(2)+"\n`alice`\n`charlie`" {
		t.Fatalf("report message = %q", report.Message)
	}
	if strings.Contains(report.Message, "@") {
		t.Fatalf("report must not mention users: %q", report.Message)
	}
}

func TestAdminStatsCommandRequiresPermissionAndBotDirectMessage(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		hasPermission bool
		channelID     string
	}{
		{name: "non-admin", hasPermission: false, channelID: "dm-id"},
		{name: "public-channel", hasPermission: true, channelID: "public-id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{
				hasPermission: tc.hasPermission,
				channel:       &model.Channel{Id: "dm-id"},
				kv:            map[string][]byte{},
			}
			p := &Plugin{api: api, botID: "bot-id"}

			p.MessageHasBeenPosted(nil, &model.Post{UserId: "user-id", ChannelId: tc.channelID, Message: adminStatsCommand})

			if len(api.createdPosts) != 0 {
				t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
			}
		})
	}
}
