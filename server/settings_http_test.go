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

func TestReactionNotificationButtonPreservesPostAndChangesToEnable(t *testing.T) {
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
	actions := p.settingsManagerSnapshot().ReactionNotificationActions("author-id", false, "", false)
	model.ParseMessageAttachment(notificationPost, []*model.MessageAttachment{{
		Text:    "Исходное сообщение",
		Actions: []*model.PostAction{actions[0]},
	}})
	body := []byte(`{"user_id":"author-id","post_id":"notification-id","channel_id":"dm-id","context":{"enabled":false,"update_control":false}}`)
	r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
	}
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "false" {
		t.Fatalf("stored preference = %q, want false", got)
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Update == nil || response.Update.Message != notificationPost.Message {
		t.Fatalf("reaction notification content was not preserved: %#v", response.Update)
	}
	if attachments := response.Update.Attachments(); len(attachments) != 1 || attachments[0].Text != "Исходное сообщение" {
		t.Fatalf("reaction context was not preserved: %#v", attachments)
	}
	assertSettingsButton(t, response.Update, currentMessages().enableButton, true, false)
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
