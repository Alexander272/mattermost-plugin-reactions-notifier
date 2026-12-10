package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/notifications"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

const (
	testSiteURL = "https://chat.example.com"
	testPostID  = "83p9qdr4r3bn9e95c75bh58fke"
)

// notificationMessage appends the "go to post" body link expected at the
// end of a reaction notification message.
func notificationMessage(base string) string {
	return fmt.Sprintf("%s\n\n[%s](%s/_redirect/pl/%s)", base, currentMessages().goToPost, testSiteURL, testPostID)
}

func assertSettingsButton(t *testing.T, post *model.Post, wantName string, wantEnabled, wantUpdateControl bool) {
	t.Helper()
	if post == nil {
		t.Fatal("settings post is nil")
	}
	attachments := post.Attachments()
	if len(attachments) != 1 || len(attachments[0].Actions) < 1 {
		t.Fatalf("unexpected settings attachments: %#v", attachments)
	}
	action := attachments[0].Actions[0]
	if action.Name != wantName {
		t.Fatalf("button name = %q, want %q", action.Name, wantName)
	}
	wantURL := "/plugins/" + pluginID + settings.NotificationSettingsPath
	if action.Integration == nil {
		t.Fatal("settings action integration is nil")
	}
	if action.Integration.URL != wantURL {
		t.Fatalf("button URL = %q, want %q", action.Integration.URL, wantURL)
	}
	if action.Integration.Context["enabled"] != wantEnabled {
		t.Fatalf("unexpected button integration: %#v", action.Integration)
	}
	if action.Integration.Context["update_control"] != wantUpdateControl {
		t.Fatalf("update_control = %v, want %v", action.Integration.Context["update_control"], wantUpdateControl)
	}
}

func assertOpenSettingsButton(t *testing.T, post *model.Post) {
	t.Helper()
	if post == nil {
		t.Fatal("settings post is nil")
	}
	attachments := post.Attachments()
	if len(attachments) != 1 || len(attachments[0].Actions) < 1 {
		t.Fatalf("unexpected settings attachments: %#v", attachments)
	}
	action := attachments[0].Actions[0]
	if action.Name != currentMessages().settingsButton {
		t.Fatalf("button name = %q, want %q", action.Name, currentMessages().settingsButton)
	}
	if action.Integration == nil {
		t.Fatal("settings action integration is nil")
	}
	if action.Integration.Context["action"] != "open_settings" {
		t.Fatalf("unexpected button integration: %#v", action.Integration)
	}
}

func waitForPost(t *testing.T, posts <-chan *model.Post) *model.Post {
	t.Helper()
	select {
	case post := <-posts:
		return post
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a bot post")
		return nil
	}
}

func reactionTestAPI() *fakeMattermostAPI {
	return &fakeMattermostAPI{
		post: &model.Post{
			Id:       testPostID,
			UserId:   "author-id",
			Message:  "Исходное сообщение",
			CreateAt: 1720000000000,
		},
		users: map[string]*model.User{
			"reactor-id": {Id: "reactor-id", Username: "alice"},
			"author-id":  {Id: "author-id", Username: "v.peyter"},
		},
		channel:     &model.Channel{Id: "dm-id"},
		postCreated: make(chan *model.Post, 1),
		kv: map[string][]byte{
			settings.PreferenceKeyPrefix + "author-id": []byte("true"),
		},
	}
}

func testConfig() *model.Config {
	config := &model.Config{}
	siteURL := testSiteURL
	config.ServiceSettings.SiteURL = &siteURL
	return config
}

type noopScheduledJob struct{}

func (noopScheduledJob) Close() error {
	return nil
}

func newTestPlugin(api mattermostAPI) *Plugin {
	p := &Plugin{api: api}
	p.startOnboarding = func(ctx context.Context) (scheduledJob, error) {
		manager := p.settingsManagerSnapshot()
		if manager == nil {
			return nil, errors.New("settings manager is not initialized")
		}
		if err := manager.OnboardExistingUsers(ctx); err != nil {
			return nil, err
		}
		return noopScheduledJob{}, nil
	}
	return p
}

func settingsManagerForTest(t *testing.T, p *Plugin) *settings.Manager {
	t.Helper()
	if err := p.ensureSettingsManager(); err != nil {
		t.Fatalf("ensureSettingsManager() error = %v", err)
	}
	manager := p.settingsManagerSnapshot()
	if manager == nil {
		t.Fatal("settings manager is nil after initialization")
	}
	return manager
}

func newTestReactionManager(t *testing.T, p *Plugin, debounce, maxWait time.Duration) {
	t.Helper()
	if p.settingsManagerSnapshot() == nil {
		if err := p.ensureSettingsManager(); err != nil {
			t.Fatalf("ensureSettingsManager() error = %v", err)
		}
	}
	deps := p.notificationDependencies()
	deps.Debounce = debounce
	deps.MaxWait = maxWait
	manager, err := notifications.New(deps)
	if err != nil {
		t.Fatalf("notifications.New() error = %v", err)
	}
	p.installReactionManager(manager)
}
