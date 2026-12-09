package main

import (
	"context"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestDefaultEnabledFallbackRespectsExplicitChoice(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	p.setPluginSettings(pluginSettings{DefaultEnabled: true, AllowDirectMessages: true})
	settingsManager := settingsManagerForTest(t, p)

	enabled, err := settingsManager.NotificationsEnabled("author-id")
	if err != nil {
		t.Fatalf("notificationsEnabled() error = %v", err)
	}
	if !enabled {
		t.Fatal("user without explicit choice should follow DefaultEnabled=true")
	}

	api.kv[settings.PreferenceKeyPrefix+"author-id"] = []byte("false")
	enabled, err = settingsManager.NotificationsEnabled("author-id")
	if err != nil {
		t.Fatalf("notificationsEnabled() error = %v", err)
	}
	if enabled {
		t.Fatal("explicit user choice false must win over DefaultEnabled=true")
	}
}
func TestOnboardingDisabledByDefaultSendsNothing(t *testing.T) {
	t.Parallel()

	// No plugin settings loaded: SendOnboarding defaults to false.
	api := &fakeMattermostAPI{
		channel:     &model.Channel{Id: "dm-id"},
		listedUsers: []*model.User{{Id: "author-id", Username: "v.peyter"}},
		kv:          map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	settingsManager := settingsManagerForTest(t, p)
	if err := settingsManager.SendOnboarding(&model.User{Id: "author-id", Username: "v.peyter"}); err != nil {
		t.Fatalf("sendOnboarding() with onboarding disabled error = %v, want nil", err)
	}
	p.UserHasBeenCreated(nil, &model.User{Id: "new-user-id", Username: "new.user"})

	if err := settingsManager.OnboardExistingUsers(context.Background()); err != nil {
		t.Fatalf("OnboardExistingUsers() with onboarding disabled error = %v, want nil", err)
	}

	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0 while onboarding is disabled", len(api.createdPosts))
	}
	if _, exists := api.kv[settings.OnboardingKeyPrefix+"author-id"]; exists {
		t.Fatal("onboarding marker was written while onboarding is disabled")
	}
	if _, exists := api.kv[settings.OnboardingLastRunKey]; exists {
		t.Fatal("onboarding last-run marker was written while onboarding is disabled")
	}
}
func TestOnboardingSkipsBotsDeletedAndRemoteUsers(t *testing.T) {
	t.Parallel()

	remoteClusterID := "remote-cluster"
	eligible := &model.User{Id: "eligible-id", Username: "eligible"}
	api := &fakeMattermostAPI{
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
		listedUsers: []*model.User{
			eligible,
			{Id: "bot-id", Username: "some-bot", IsBot: true},
			{Id: "deleted-id", Username: "former-employee", DeleteAt: 1},
			{Id: "remote-id", Username: "remote.user", RemoteId: &remoteClusterID},
		},
	}
	p := &Plugin{api: api, botID: "plugin-bot-id"}
	p.setPluginSettings(pluginSettings{SendOnboarding: true})

	settingsManager := settingsManagerForTest(t, p)
	if err := settingsManager.OnboardExistingUsers(context.Background()); err != nil {
		t.Fatalf("onboardExistingUsers() error = %v", err)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1 (only the eligible user)", len(api.createdPosts))
	}
	if got := string(api.kv[settings.OnboardingKeyPrefix+eligible.Id]); got != "sent" {
		t.Fatalf("eligible user onboarding marker = %q, want sent", got)
	}
	for _, userID := range []string{"bot-id", "deleted-id", "remote-id"} {
		if _, exists := api.kv[settings.OnboardingKeyPrefix+userID]; exists {
			t.Fatalf("ineligible user %s received onboarding", userID)
		}
	}
	// GetUsers must ask only for active users, and shouldOnboard is the
	// second line of defence for anything the listing still returns.
	if len(api.getUsersOptions) == 0 || !api.getUsersOptions[0].Active {
		t.Fatalf("unexpected user list options: %#v", api.getUsersOptions)
	}
}
