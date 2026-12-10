package main

import (
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestExecuteCommandTogglesNotificationsAndPresence(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}

	if resp := executeReactionCommand(t, p, "/reactions on"); resp.Text != currentMessages().notificationsEnabled {
		t.Fatalf("on response = %q", resp.Text)
	}
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "true" {
		t.Fatalf("stored preference after on = %q, want true", got)
	}

	if resp := executeReactionCommand(t, p, "/reactions away"); resp.Text != currentMessages().presenceAwaySet {
		t.Fatalf("away response = %q", resp.Text)
	}
	if got := string(api.kv[settings.PresenceKeyPrefix+"author-id"]); got != settings.PresenceModeAway {
		t.Fatalf("stored presence after away = %q, want %q", got, settings.PresenceModeAway)
	}

	resp := executeReactionCommand(t, p, "/reactions status")
	if !strings.Contains(resp.Text, currentMessages().stateEnabled) || !strings.Contains(resp.Text, currentMessages().presenceAwayOnly) {
		t.Fatalf("status response = %q", resp.Text)
	}

	if resp := executeReactionCommand(t, p, "/reactions off"); resp.Text != currentMessages().notificationsDisabled {
		t.Fatalf("off response = %q", resp.Text)
	}
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "false" {
		t.Fatalf("stored preference after off = %q, want false", got)
	}

	resp = executeReactionCommand(t, p, "/reactions bogus")
	if want := "bogus"; !strings.Contains(resp.Text, want) {
		t.Fatalf("unknown subcommand response = %q, want mention of %q", resp.Text, want)
	}
}
func TestExecuteCommandPreviewScope(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	p.setPluginSettings(pluginSettings{MessagePreviewScope: settings.PreviewScopeAll})

	resp := executeReactionCommand(t, p, "/reactions preview channels")
	if !strings.Contains(resp.Text, currentMessages().previewStateChannels) {
		t.Fatalf("preview channels response = %q, want mention of channels-only state", resp.Text)
	}
	if got := string(api.kv[settings.MessagePreviewKeyPrefix+"author-id"]); got != settings.PreviewScopeChannels {
		t.Fatalf("stored preview scope = %q, want %q", got, settings.PreviewScopeChannels)
	}

	// The administrator ceiling caps the effective scope even though the
	// stored preference asks for "all".
	p.setPluginSettings(pluginSettings{MessagePreviewScope: settings.PreviewScopeChannels})
	resp = executeReactionCommand(t, p, "/reactions preview all")
	if !strings.Contains(resp.Text, currentMessages().previewStateChannels) || strings.Contains(resp.Text, currentMessages().previewStateAll) {
		t.Fatalf("preview all under channels ceiling response = %q, want capped channels-only state", resp.Text)
	}
	if got := string(api.kv[settings.MessagePreviewKeyPrefix+"author-id"]); got != settings.PreviewScopeAll {
		t.Fatalf("stored preview scope = %q, want %q", got, settings.PreviewScopeAll)
	}

	resp = executeReactionCommand(t, p, "/reactions preview bogus")
	if !strings.Contains(resp.Text, "bogus") || !strings.Contains(resp.Text, "/reactions preview") {
		t.Fatalf("preview bogus response = %q, want usage hint", resp.Text)
	}
}

func TestExecuteCommandFilterGate(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}

	// Off by default: the slash command is unavailable and stores nothing.
	resp := executeReactionCommand(t, p, "/reactions filter signal")
	if resp.Text != currentMessages().filterUnavailable {
		t.Fatalf("filter response while disabled = %q, want unavailable text", resp.Text)
	}
	if got := string(api.kv[settings.EmojiFilterKeyPrefix+"author-id"]); got != "" {
		t.Fatalf("stored filter mode = %q, want unset while disabled", got)
	}

	p.setPluginSettings(pluginSettings{AllowImportantFilter: true})
	resp = executeReactionCommand(t, p, "/reactions filter signal")
	if resp.Text != currentMessages().filterSignalSet {
		t.Fatalf("filter response while enabled = %q, want signal-set text", resp.Text)
	}
	if got := string(api.kv[settings.EmojiFilterKeyPrefix+"author-id"]); got != settings.EmojiFilterSignal {
		t.Fatalf("stored filter mode = %q, want %q", got, settings.EmojiFilterSignal)
	}
}

func TestExecuteCommandStatsRequiresManageSystem(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		kv:            map[string][]byte{settings.PreferenceKeyPrefix + "author-id": []byte("true")},
		channel:       &model.Channel{Id: "dm-id"},
		listedUsers:   []*model.User{{Id: "author-id", Username: "alice"}},
		hasPermission: false,
	}
	p := &Plugin{api: api, botID: "bot-id"}

	if resp := executeReactionCommand(t, p, "/reactions stats"); resp.Text != currentMessages().commandNoPermission {
		t.Fatalf("stats without permission response = %q", resp.Text)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("stats without permission created %d posts, want 0", len(api.createdPosts))
	}

	api.hasPermission = true
	if resp := executeReactionCommand(t, p, "/reactions stats"); resp.Text != currentMessages().commandStatsSent {
		t.Fatalf("stats response = %q", resp.Text)
	}
	if len(api.createdPosts) != 1 || api.createdPosts[0].ChannelId != "dm-id" {
		t.Fatalf("stats posts = %#v, want one post in dm-id", api.createdPosts)
	}
}
func TestExecuteCommandMuteAndUnmute(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	settingsManager := settingsManagerForTest(t, p)

	resp := executeReactionCommand(t, p, "/reactions mute 1s")
	if resp.Text != currentMessages().pauseInvalid {
		t.Fatalf("too-short mute response = %q, want pauseInvalid", resp.Text)
	}
	resp = executeReactionCommand(t, p, "/reactions mute bogus")
	if resp.Text != currentMessages().pauseInvalid {
		t.Fatalf("bogus mute response = %q, want pauseInvalid", resp.Text)
	}

	resp = executeReactionCommand(t, p, "/reactions mute 8h")
	if !strings.Contains(resp.Text, "8") {
		t.Fatalf("mute response = %q, want duration mention", resp.Text)
	}
	until, err := settingsManager.MutedUntil("author-id")
	if err != nil {
		t.Fatalf("mutedUntil() error = %v", err)
	}
	if time.Until(until) < 7*time.Hour {
		t.Fatalf("mutedUntil is %v from now, want ~8h", time.Until(until))
	}

	// Relative remaining-time status line, no absolute clock time.
	status := executeReactionCommand(t, p, "/reactions status")
	if !strings.Contains(status.Text, "8") {
		t.Fatalf("status while paused = %q, want remaining duration", status.Text)
	}

	resp = executeReactionCommand(t, p, "/reactions unmute")
	if resp.Text != currentMessages().pauseCleared {
		t.Fatalf("unmute response = %q, want pauseCleared", resp.Text)
	}
	until, _ = settingsManager.MutedUntil("author-id")
	if !until.IsZero() {
		t.Fatalf("mutedUntil after unmute = %v, want zero", until)
	}
}
func TestBotDMIntentsAndHintCooldown(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		channel: &model.Channel{Id: "dm-id"},
		users:   map[string]*model.User{"author-id": {Id: "author-id", Username: "author"}},
		kv:      map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	dmPost := func(message string) *model.Post {
		return &model.Post{UserId: "author-id", ChannelId: "dm-id", Message: message}
	}

	// Free-form text gets the settings card once; the KV cooldown claim
	// suppresses an immediate second card.
	p.maybeSendBotDMHint(dmPost("hello"))
	if len(api.createdPosts) != 1 || len(api.createdPosts[0].Attachments()) != 1 {
		t.Fatalf("hint posts = %#v, want one settings card", api.createdPosts)
	}
	p.maybeSendBotDMHint(dmPost("hello again"))
	if len(api.createdPosts) != 1 {
		t.Fatalf("second hint within cooldown created a post: %#v", api.createdPosts)
	}

	// Explicit intents bypass the cooldown and apply immediately.
	p.maybeSendBotDMHint(dmPost("disable"))
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "false" {
		t.Fatalf("stored preference after DM disable = %q, want false", got)
	}
	if last := api.createdPosts[len(api.createdPosts)-1]; !strings.Contains(last.Message, currentMessages().stateDisabled) || len(last.Attachments()) != 1 {
		t.Fatalf("disable reply = %q, want settings card showing disabled state", last.Message)
	}

	p.maybeSendBotDMHint(dmPost("Включить уведомления"))
	if got := string(api.kv[settings.PreferenceKeyPrefix+"author-id"]); got != "true" {
		t.Fatalf("stored preference after DM enable = %q, want true", got)
	}
	if last := api.createdPosts[len(api.createdPosts)-1]; !strings.Contains(last.Message, currentMessages().stateEnabled) || len(last.Attachments()) != 1 {
		t.Fatalf("enable reply = %q, want settings card showing enabled state", last.Message)
	}

	p.maybeSendBotDMHint(dmPost("help"))
	if last := api.createdPosts[len(api.createdPosts)-1]; last.Message != currentMessages().commandHelp {
		t.Fatalf("help reply = %q, want command help", last.Message)
	}
}

func executeReactionCommand(t *testing.T, p *Plugin, command string) *model.CommandResponse {
	t.Helper()
	resp, appErr := p.ExecuteCommand(nil, &model.CommandArgs{UserId: "author-id", Command: command})
	if appErr != nil {
		t.Fatalf("ExecuteCommand(%q) error = %v", command, appErr)
	}
	if resp == nil {
		t.Fatalf("ExecuteCommand(%q) returned nil response", command)
	}
	return resp
}
