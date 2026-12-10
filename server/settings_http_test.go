package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestNotificationSettingsButton(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		enabled    bool
		buttonName string
		nextValue  bool
	}{
		{name: "enable", enabled: true, buttonName: currentMessages().disableButton, nextValue: false},
		{name: "disable", enabled: false, buttonName: currentMessages().enableButton, nextValue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{
				post:    &model.Post{Id: "control-id", UserId: "bot-id", ChannelId: "dm-id"},
				channel: &model.Channel{Id: "dm-id"},
				kv:      map[string][]byte{},
			}
			p := &Plugin{api: api, botID: "bot-id"}
			body, err := json.Marshal(&model.PostActionIntegrationRequest{
				UserId:    "author-id",
				PostId:    "control-id",
				ChannelId: "dm-id",
				Context:   map[string]any{"enabled": tc.enabled},
			})
			if err != nil {
				t.Fatalf("marshal request: %v", err)
			}
			r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
			r.Header.Set("Mattermost-User-Id", "author-id")
			w := httptest.NewRecorder()

			p.ServeHTTP(nil, w, r)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
			}
			if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != map[bool]string{true: "true", false: "false"}[tc.enabled] {
				t.Fatalf("stored preference = %q", got)
			}
			var response model.PostActionIntegrationResponse
			if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			assertSettingsButton(t, response.Update, tc.buttonName, tc.nextValue, true)
		})
	}
}

func TestReactionNotificationSettingsButtonSendsCardAndPreservesNotification(t *testing.T) {
	t.Parallel()

	notificationPost := &model.Post{
		Id:        "notification-id",
		UserId:    "bot-id",
		ChannelId: "dm-id",
		Message:   "Уведомление о реакции",
	}
	api := &fakeMattermostAPI{
		post:    notificationPost,
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{settings.PreferenceKeyPrefix + "author-id": []byte("true")},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	if err := p.ensureSettingsManager(); err != nil {
		t.Fatalf("ensureSettingsManager() error = %v", err)
	}
	actions := p.settingsManagerSnapshot().ReactionNotificationActions("author-id", "", false)
	model.ParseMessageAttachment(notificationPost, []*model.MessageAttachment{{
		Text:    "Исходное сообщение",
		Actions: []*model.PostAction{actions[0]},
	}})
	body := []byte(`{"user_id":"author-id","post_id":"notification-id","channel_id":"dm-id","context":{"action":"open_settings"}}`)
	r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
	}
	// Opening settings must not change the preference or replace the
	// notification post; a fresh settings card is sent instead.
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "true" {
		t.Fatalf("stored preference = %q, want unchanged true", got)
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Update != nil {
		t.Fatalf("open_settings replaced the notification post: %#v", response.Update)
	}
	if response.EphemeralText != currentMessages().commandSettingsSent {
		t.Fatalf("ephemeral = %q, want settings card sent confirmation", response.EphemeralText)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want one settings card", len(api.createdPosts))
	}
	card := api.createdPosts[0]
	// The important-only filter is off by default, so the card has four actions.
	if card.ChannelId != "dm-id" || len(card.Attachments()) != 1 || len(card.Attachments()[0].Actions) != 4 {
		t.Fatalf("sent settings card = %#v, want card in dm-id with four actions", card)
	}
	assertSettingsButton(t, card, currentMessages().disableButton, false, true)
}

func TestNotificationSettingsRejectsAnotherUser(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	body := []byte(`{"user_id":"another-user","post_id":"control-id","channel_id":"dm-id","context":{"enabled":true}}`)
	r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestNotificationSettingsRejectsOversizedRequestBody(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	body := bytes.Repeat([]byte("a"), (1<<20)+1)
	r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusBadRequest, w.Body.String())
	}
}
