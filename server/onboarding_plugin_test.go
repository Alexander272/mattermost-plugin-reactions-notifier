package main

import (
	"errors"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestOnActivateEnsuresBotAndSendsOnboarding(t *testing.T) {
	t.Parallel()

	remoteClusterID := "remote-cluster"
	api := &fakeMattermostAPI{
		botID:  "bot-id",
		config: testConfig(),
		listedUsers: []*model.User{
			{Id: "author-id", Username: "v.peyter"},
			{Id: "alice-id", Username: "alice"},
			{Id: "bot-user-id", Username: "another-bot", IsBot: true},
			{Id: "deleted-id", Username: "deleted", DeleteAt: 1},
			{Id: "remote-id", Username: "remote", RemoteId: &remoteClusterID},
		},
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
		pluginConfig: pluginSettings{
			SendOnboarding:      true,
			AllowDirectMessages: true,
		},
	}
	p := newTestPlugin(api)

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if p.botID != "bot-id" {
		t.Fatalf("botID = %q, want %q", p.botID, "bot-id")
	}
	if p.siteURL != testSiteURL {
		t.Fatalf("siteURL = %q, want %q", p.siteURL, testSiteURL)
	}
	if api.ensuredBot == nil || api.ensuredBot.Username != botUsername || api.ensuredBot.DisplayName != botDisplayName || api.ensuredBot.Description != currentMessages().botDescription {
		t.Fatalf("unexpected bot: %#v", api.ensuredBot)
	}
	if len(api.getUsersOptions) == 0 || !api.getUsersOptions[0].Active || api.getUsersOptions[0].PerPage != settings.OnboardingPageSize {
		t.Fatalf("unexpected user list options: %#v", api.getUsersOptions)
	}
	if len(api.createdPosts) != 2 {
		t.Fatalf("created posts = %d, want 2", len(api.createdPosts))
	}
	assertSettingsButton(t, api.createdPosts[0], currentMessages().enableButton, true, true)
	if string(api.kv[settings.OnboardingKeyPrefix+"author-id"]) != "sent" {
		t.Fatal("v.peyter onboarding marker was not saved")
	}
	if string(api.kv[settings.OnboardingKeyPrefix+"alice-id"]) != "sent" {
		t.Fatal("alice onboarding marker was not saved")
	}
	for _, userID := range []string{"bot-user-id", "deleted-id", "remote-id"} {
		if _, exists := api.kv[settings.OnboardingKeyPrefix+userID]; exists {
			t.Fatalf("ineligible user %s received onboarding", userID)
		}
	}
}

func TestOnActivateDoesNotRepeatOnboarding(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		botID:       "bot-id",
		config:      testConfig(),
		listedUsers: []*model.User{{Id: "author-id", Username: "v.peyter"}},
		kv: map[string][]byte{
			settings.OnboardingKeyPrefix + "author-id": []byte("sent"),
		},
	}
	p := newTestPlugin(api)

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
	}
}

func TestUserHasBeenCreatedSendsOnboardingOnce(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	p.setPluginSettings(pluginSettings{SendOnboarding: true})
	user := &model.User{Id: "new-user-id", Username: "new.user"}

	p.UserHasBeenCreated(nil, user)
	p.UserHasBeenCreated(nil, user)
	p.UserHasBeenCreated(nil, &model.User{Id: "new-bot-id", Username: "new.bot", IsBot: true})

	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	if string(api.kv[settings.OnboardingKeyPrefix+user.Id]) != "sent" {
		t.Fatal("new user onboarding marker was not saved")
	}
}

func TestOnActivateReturnsBotError(t *testing.T) {
	t.Parallel()

	p := &Plugin{api: &fakeMattermostAPI{
		config:       testConfig(),
		ensureBotErr: errors.New("create failed"),
	}}

	if err := p.OnActivate(); err == nil {
		t.Fatal("OnActivate() error = nil, want an error")
	}
}
