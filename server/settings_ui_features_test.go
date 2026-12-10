package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestSettingsCardButtonsReflectCurrentState(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{
		settings.PreferenceKeyPrefix + "author-id": []byte("true"),
		settings.PresenceKeyPrefix + "author-id":   []byte(settings.PresenceModeAway),
	}}
	p := &Plugin{api: api, botID: "bot-id"}

	settingsManager := settingsManagerForTest(t, p)
	p.setPluginSettings(pluginSettings{MessagePreviewScope: settings.PreviewScopeAll, AllowImportantFilter: true})
	post := settingsManager.BuildSettingsPost("author-id")
	if !strings.Contains(post.Message, currentMessages().stateEnabled) || !strings.Contains(post.Message, currentMessages().presenceAwayOnly) || !strings.Contains(post.Message, currentMessages().previewStateAll) {
		t.Fatalf("settings card message = %q, want current state line", post.Message)
	}
	attachments := post.Attachments()
	if len(attachments) != 1 || len(attachments[0].Actions) != 5 {
		t.Fatalf("settings card attachments = %#v, want one attachment with five actions", attachments)
	}
	pause := attachments[0].Actions[2]
	if pause.Name != currentMessages().pauseButton || pause.Integration.Context["duration"] != "2h" {
		t.Fatalf("unpaused pause button = %#v, want 2h pause button", pause)
	}
	filterToggle := attachments[0].Actions[3]
	if filterToggle.Name != currentMessages().filterSignalButton || filterToggle.Integration.Context["mode"] != settings.EmojiFilterSignal {
		t.Fatalf("all-reactions filter button = %#v, want signal filter button", filterToggle)
	}
	// Ceiling "all" + no explicit user choice inherits "all": the status
	// line and the button both show "everywhere", while the button
	// still sends the next cycle step ("channels") on click.
	previewToggle := attachments[0].Actions[4]
	if previewToggle.Name != currentMessages().previewButtonAll || previewToggle.Integration.Context["mode"] != settings.PreviewScopeChannels || previewToggle.Style != "primary" {
		t.Fatalf("preview button = %#v, want everywhere button sending next mode=channels", previewToggle)
	}
	toggle, presence := attachments[0].Actions[0], attachments[0].Actions[1]
	if toggle.Name != currentMessages().disableButton || toggle.Integration.Context["enabled"] != false {
		t.Fatalf("enabled user toggle = %#v, want disable button sending enabled=false", toggle)
	}
	if presence.Name != currentMessages().presenceButtonAlways || presence.Integration.Context["mode"] != settings.PresenceModeAlways {
		t.Fatalf("away user presence button = %#v, want always button sending mode=always", presence)
	}

	api.kv[settings.PreferenceKeyPrefix+"author-id"] = []byte("false")
	delete(api.kv, settings.PresenceKeyPrefix+"author-id")
	post = settingsManager.BuildSettingsPost("author-id")
	if !strings.Contains(post.Message, currentMessages().stateDisabled) || !strings.Contains(post.Message, currentMessages().presenceAlways) {
		t.Fatalf("disabled settings card message = %q, want current state line", post.Message)
	}
	actions := post.Attachments()[0].Actions
	if actions[0].Name != currentMessages().enableButton || actions[0].Integration.Context["enabled"] != true {
		t.Fatalf("disabled user toggle = %#v, want enable button sending enabled=true", actions[0])
	}
	if actions[1].Name != currentMessages().presenceButtonAway || actions[1].Integration.Context["mode"] != settings.PresenceModeAway {
		t.Fatalf("always user presence button = %#v, want away button sending mode=away", actions[1])
	}
}
func TestSettingsCardHidesImportantFilterWhenDisabledByAdmin(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{
		settings.EmojiFilterKeyPrefix + "author-id": []byte(settings.EmojiFilterSignal),
	}}
	p := &Plugin{api: api, botID: "bot-id"}
	settingsManager := settingsManagerForTest(t, p)

	// Feature off (the default): no button, and the stored signal
	// choice is ignored so every reaction passes.
	post := settingsManager.BuildSettingsPost("author-id")
	for _, action := range post.Attachments()[0].Actions {
		if action.Id == "emojiFilterToggle" {
			t.Fatalf("settings card shows the filter button while the feature is disabled: %#v", post.Attachments()[0].Actions)
		}
	}
	if mode, err := settingsManager.EmojiFilterMode("author-id"); err != nil || mode != settings.EmojiFilterAll {
		t.Fatalf("EmojiFilterMode() = %q, %v; want effective %q while disabled", mode, err, settings.EmojiFilterAll)
	}
	if allowed, err := settingsManager.EmojiAllowed("author-id", "fire"); err != nil || !allowed {
		t.Fatalf("EmojiAllowed(fire) = %v, %v; want true while the feature is disabled", allowed, err)
	}

	// Re-enabling makes the stored choice apply again.
	p.setPluginSettings(pluginSettings{AllowImportantFilter: true})
	if mode, err := settingsManager.EmojiFilterMode("author-id"); err != nil || mode != settings.EmojiFilterSignal {
		t.Fatalf("EmojiFilterMode() = %q, %v; want stored %q after re-enabling", mode, err, settings.EmojiFilterSignal)
	}
	if allowed, err := settingsManager.EmojiAllowed("author-id", "heart"); err != nil || allowed {
		t.Fatalf("EmojiAllowed(heart) = %v, %v; want false for non-signal emoji in signal mode", allowed, err)
	}
}

func TestPresenceModeButtonUpdatesSettings(t *testing.T) {
	t.Parallel()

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
		Context:   map[string]any{"action": "presence_mode", "mode": settings.PresenceModeAway, "update_control": true},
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
	if got := string(api.kv[settings.PresenceKeyPrefix+"author-id"]); got != settings.PresenceModeAway {
		t.Fatalf("stored presence = %q, want %q", got, settings.PresenceModeAway)
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.EphemeralText != currentMessages().presenceAwaySet || response.Update == nil {
		t.Fatalf("unexpected response: %#v", response)
	}
}
func TestMessagePreviewButtonUpdatesSettings(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post:    &model.Post{Id: "control-id", UserId: "bot-id", ChannelId: "dm-id"},
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	p.setPluginSettings(pluginSettings{MessagePreviewScope: settings.PreviewScopeAll, AllowImportantFilter: true})
	body, err := json.Marshal(&model.PostActionIntegrationRequest{
		UserId:    "author-id",
		PostId:    "control-id",
		ChannelId: "dm-id",
		Context:   map[string]any{"action": "message_preview", "mode": settings.PreviewScopeAll, "update_control": true},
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
	if got := string(api.kv[settings.MessagePreviewKeyPrefix+"author-id"]); got != settings.PreviewScopeAll {
		t.Fatalf("stored preview scope = %q, want %q", got, settings.PreviewScopeAll)
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	wantEphemeral := fmt.Sprintf(currentMessages().previewSetFormat, currentMessages().previewStateAll)
	if response.EphemeralText != wantEphemeral || response.Update == nil {
		t.Fatalf("unexpected response: %#v, want ephemeral %q", response, wantEphemeral)
	}
	// The updated card shows the current "all" state on the button
	// while still sending the next cycle step ("channels") on click.
	actions := response.Update.Attachments()[0].Actions
	if len(actions) != 5 || actions[4].Name != currentMessages().previewButtonAll || actions[4].Integration.Context["mode"] != settings.PreviewScopeChannels {
		t.Fatalf("updated card actions = %#v, want everywhere preview button sending next mode=channels", actions)
	}
}

func TestUserOpeningBotDMGetsSettingsCardEvenWithoutOnboarding(t *testing.T) {
	t.Parallel()

	// Onboarding disabled (no settings loaded): a user who opens the
	// dialog with the bot and writes a first message still gets the card.
	api := &fakeMattermostAPI{
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	post := &model.Post{UserId: "author-id", ChannelId: "dm-id", Message: "hello"}
	p.MessageHasBeenPosted(nil, post)

	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1 settings card", len(api.createdPosts))
	}
	card := api.createdPosts[0]
	if card.ChannelId != "dm-id" {
		t.Fatalf("settings card channel = %q, want dm-id", card.ChannelId)
	}
	attachments := card.Attachments()
	// The important-only filter is off by default, so its button is hidden.
	if len(attachments) != 1 || len(attachments[0].Actions) != 4 {
		t.Fatalf("settings card attachments = %#v, want one attachment with four actions", attachments)
	}
	for _, action := range attachments[0].Actions {
		if action.Id == "emojiFilterToggle" {
			t.Fatalf("settings card shows the filter button while the feature is disabled: %#v", attachments[0].Actions)
		}
	}

	// A second message inside the cooldown does not spam another card.
	p.MessageHasBeenPosted(nil, post)
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts after second message = %d, want still 1 (cooldown)", len(api.createdPosts))
	}
}
func TestMutePostButtonTogglesPostNotifications(t *testing.T) {
	t.Parallel()

	controlPost := &model.Post{Id: "control-id", UserId: "bot-id", ChannelId: "dm-id", Message: "notification"}
	api := &fakeMattermostAPI{
		post:    controlPost,
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{settings.PreferenceKeyPrefix + "author-id": []byte("true")},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	settingsManager := settingsManagerForTest(t, p)
	model.ParseMessageAttachment(controlPost, []*model.MessageAttachment{{
		Text:    "source text",
		Actions: settingsManager.ReactionNotificationActions("author-id", "source-post-1", false),
	}})

	code, response := doPostAction(t, p, map[string]any{"action": "mute_post", "post_id": "source-post-1"})
	if code != http.StatusOK || response == nil {
		t.Fatalf("mute_post status = %d, want 200", code)
	}
	if response.EphemeralText != currentMessages().postMuted {
		t.Fatalf("mute_post ephemeral = %q", response.EphemeralText)
	}
	muted, err := settingsManager.IsPostMuted("author-id", "source-post-1")
	if err != nil || !muted {
		t.Fatalf("muted post state = %v, %v; want true, nil", muted, err)
	}
	actions := response.Update.Attachments()[0].Actions
	if len(actions) != 2 || actions[1].Integration.Context["action"] != "unmute_post" {
		t.Fatalf("updated actions after mute = %#v, want unmute button second", actions)
	}

	code, response = doPostAction(t, p, map[string]any{"action": "unmute_post", "post_id": "source-post-1"})
	if code != http.StatusOK || response == nil {
		t.Fatalf("unmute_post status = %d, want 200", code)
	}
	if response.EphemeralText != currentMessages().postUnmuted {
		t.Fatalf("unmute_post ephemeral = %q", response.EphemeralText)
	}
	muted, err = settingsManager.IsPostMuted("author-id", "source-post-1")
	if err != nil || muted {
		t.Fatalf("muted post state after unmute = %v, %v; want false, nil", muted, err)
	}
	actions = response.Update.Attachments()[0].Actions
	if len(actions) != 2 || actions[1].Integration.Context["action"] != "mute_post" {
		t.Fatalf("updated actions after unmute = %#v, want mute button second", actions)
	}
}
func doPostAction(t *testing.T, p *Plugin, context map[string]any) (int, *model.PostActionIntegrationResponse) {
	t.Helper()
	body, err := json.Marshal(&model.PostActionIntegrationRequest{
		UserId: "author-id", PostId: "control-id", ChannelId: "dm-id", Context: context,
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, settings.NotificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()
	p.ServeHTTP(nil, w, r)
	if w.Code != http.StatusOK {
		return w.Code, nil
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return w.Code, &response
}
