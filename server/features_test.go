package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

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

func TestExecuteCommandTogglesNotificationsAndPresence(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}

	if resp := executeReactionCommand(t, p, "/reactions on"); resp.Text != currentMessages().notificationsEnabled {
		t.Fatalf("on response = %q", resp.Text)
	}
	if got := string(api.kv[preferenceKeyPrefix+"author-id"]); got != "true" {
		t.Fatalf("stored preference after on = %q, want true", got)
	}

	if resp := executeReactionCommand(t, p, "/reactions away"); resp.Text != currentMessages().presenceAwaySet {
		t.Fatalf("away response = %q", resp.Text)
	}
	if got := string(api.kv[presenceKeyPrefix+"author-id"]); got != presenceModeAway {
		t.Fatalf("stored presence after away = %q, want %q", got, presenceModeAway)
	}

	resp := executeReactionCommand(t, p, "/reactions status")
	if !strings.Contains(resp.Text, currentMessages().stateEnabled) || !strings.Contains(resp.Text, currentMessages().presenceAwayOnly) {
		t.Fatalf("status response = %q", resp.Text)
	}

	if resp := executeReactionCommand(t, p, "/reactions off"); resp.Text != currentMessages().notificationsDisabled {
		t.Fatalf("off response = %q", resp.Text)
	}
	if got := string(api.kv[preferenceKeyPrefix+"author-id"]); got != "false" {
		t.Fatalf("stored preference after off = %q, want false", got)
	}

	resp = executeReactionCommand(t, p, "/reactions bogus")
	if want := "bogus"; !strings.Contains(resp.Text, want) {
		t.Fatalf("unknown subcommand response = %q, want mention of %q", resp.Text, want)
	}
}

func TestExecuteCommandStatsRequiresManageSystem(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		kv:            map[string][]byte{preferenceKeyPrefix + "author-id": []byte("true")},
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

func TestSettingsCardButtonsReflectCurrentState(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{
		preferenceKeyPrefix + "author-id": []byte("true"),
		presenceKeyPrefix + "author-id":   []byte(presenceModeAway),
	}}
	p := &Plugin{api: api, botID: "bot-id"}

	post := p.buildSettingsPost("author-id")
	attachments := post.Attachments()
	if len(attachments) != 1 || len(attachments[0].Actions) != 4 {
		t.Fatalf("settings card attachments = %#v, want one attachment with four actions", attachments)
	}
	pause := attachments[0].Actions[2]
	if pause.Name != currentMessages().pauseButton || pause.Integration.Context["duration"] != "2h" {
		t.Fatalf("unpaused pause button = %#v, want 2h pause button", pause)
	}
	filterToggle := attachments[0].Actions[3]
	if filterToggle.Name != currentMessages().filterSignalButton || filterToggle.Integration.Context["mode"] != emojiFilterSignal {
		t.Fatalf("all-reactions filter button = %#v, want signal filter button", filterToggle)
	}
	toggle, presence := attachments[0].Actions[0], attachments[0].Actions[1]
	if toggle.Name != currentMessages().disableButton || toggle.Integration.Context["enabled"] != false {
		t.Fatalf("enabled user toggle = %#v, want disable button sending enabled=false", toggle)
	}
	if presence.Name != currentMessages().presenceButtonAlways || presence.Integration.Context["mode"] != presenceModeAlways {
		t.Fatalf("away user presence button = %#v, want always button sending mode=always", presence)
	}

	api.kv[preferenceKeyPrefix+"author-id"] = []byte("false")
	delete(api.kv, presenceKeyPrefix+"author-id")
	post = p.buildSettingsPost("author-id")
	actions := post.Attachments()[0].Actions
	if actions[0].Name != currentMessages().enableButton || actions[0].Integration.Context["enabled"] != true {
		t.Fatalf("disabled user toggle = %#v, want enable button sending enabled=true", actions[0])
	}
	if actions[1].Name != currentMessages().presenceButtonAway || actions[1].Integration.Context["mode"] != presenceModeAway {
		t.Fatalf("always user presence button = %#v, want away button sending mode=away", actions[1])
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
		Context:   map[string]any{"action": "presence_mode", "mode": presenceModeAway, "update_control": true},
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, notificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
	}
	if got := string(api.kv[presenceKeyPrefix+"author-id"]); got != presenceModeAway {
		t.Fatalf("stored presence = %q, want %q", got, presenceModeAway)
	}
	var response model.PostActionIntegrationResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.EphemeralText != currentMessages().presenceAwaySet || response.Update == nil {
		t.Fatalf("unexpected response: %#v", response)
	}
}

func TestBotReactorIsIgnored(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.users["reactor-id"].IsBot = true
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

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
	api.post.ChannelId = "source-dm"
	api.sourceChannel = &model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: true, IncludeMessagePreview: true})
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	attachments := post.Attachments()
	if len(attachments) != 1 || attachments[0].Text != "" {
		t.Fatalf("direct-message notification leaked source text: %#v", attachments)
	}
}

func TestDirectMessageNotificationsCanBeDisabledByAdmin(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.post.ChannelId = "source-dm"
	api.sourceChannel = &model.Channel{Id: "source-dm", Type: model.ChannelTypeDirect}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.setPluginSettings(pluginSettings{AllowDirectMessages: false})
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("direct-message reaction created a notification despite admin setting: %#v", post)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestClaimUnsentReactionsDeduplicatesWithinTTL(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	batch := reactionBatchSnapshot{
		postID:   testPostID,
		authorID: "author-id",
		reactions: []pendingReaction{
			{userID: "reactor-id", emojiName: "fire"},
			{userID: "reactor-id", emojiName: "heart"},
		},
	}

	fresh, claims, err := p.claimUnsentReactions(batch)
	if err != nil {
		t.Fatalf("claimUnsentReactions() error = %v", err)
	}
	if len(fresh) != 2 || len(claims) != 2 {
		t.Fatalf("first claim fresh=%d claims=%d, want 2/2", len(fresh), len(claims))
	}

	fresh, claims, err = p.claimUnsentReactions(batch)
	if err != nil {
		t.Fatalf("second claimUnsentReactions() error = %v", err)
	}
	if len(fresh) != 0 || len(claims) != 0 {
		t.Fatalf("second claim fresh=%d claims=%d, want 0/0 (already sent)", len(fresh), len(claims))
	}
}

func TestDefaultEnabledFallbackRespectsExplicitChoice(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	p.setPluginSettings(pluginSettings{DefaultEnabled: true, AllowDirectMessages: true})

	enabled, err := p.notificationsEnabled("author-id")
	if err != nil {
		t.Fatalf("notificationsEnabled() error = %v", err)
	}
	if !enabled {
		t.Fatal("user without explicit choice should follow DefaultEnabled=true")
	}

	api.kv[preferenceKeyPrefix+"author-id"] = []byte("false")
	enabled, err = p.notificationsEnabled("author-id")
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

	if err := p.sendOnboarding(&model.User{Id: "author-id", Username: "v.peyter"}); err != nil {
		t.Fatalf("sendOnboarding() with onboarding disabled error = %v, want nil", err)
	}
	p.UserHasBeenCreated(nil, &model.User{Id: "new-user-id", Username: "new.user"})

	mutex := &fakeCancellableMutex{}
	if err := p.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("reconcileExistingUsers() with onboarding disabled error = %v, want nil", err)
	}

	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0 while onboarding is disabled", len(api.createdPosts))
	}
	if _, exists := api.kv[onboardingKeyPrefix+"author-id"]; exists {
		t.Fatal("onboarding marker was written while onboarding is disabled")
	}
	if _, exists := api.kv[onboardingLastRunKey]; exists {
		t.Fatal("onboarding last-run marker was written while onboarding is disabled")
	}
	if mutex.lockCount != 0 {
		t.Fatalf("reconcile took the cluster mutex %d times while disabled, want 0", mutex.lockCount)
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
	if len(attachments) != 1 || len(attachments[0].Actions) != 4 {
		t.Fatalf("settings card attachments = %#v, want one attachment with four actions", attachments)
	}

	// A second message inside the cooldown does not spam another card.
	p.MessageHasBeenPosted(nil, post)
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts after second message = %d, want still 1 (cooldown)", len(api.createdPosts))
	}
}

func TestSentClaimReleasedWhenCreatePostFails(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.createErr = model.NewAppError("test", "temporary failure", nil, "", http.StatusInternalServerError)
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}

	// The send is attempted (and fails), so the dedup claim must be
	// released rather than hiding the reaction for the whole TTL.
	_ = waitForPost(t, api.postCreated)
	sentKey := sentReactionKey(testPostID, "reactor-id", "fire")
	released := false
	for range 50 {
		if value, appErr := api.KVGet(sentKey); appErr == nil && len(value) == 0 {
			released = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !released {
		t.Fatal("dedup claim was not released after CreatePost failure")
	}

	// A later re-add of the same reaction still notifies.
	api.createErr = nil
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after recovery = %q, want mention of fire", post.Message)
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

	if err := p.onboardExistingUsers(context.Background()); err != nil {
		t.Fatalf("onboardExistingUsers() error = %v", err)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1 (only the eligible user)", len(api.createdPosts))
	}
	if got := string(api.kv[onboardingKeyPrefix+eligible.Id]); got != "sent" {
		t.Fatalf("eligible user onboarding marker = %q, want sent", got)
	}
	for _, userID := range []string{"bot-id", "deleted-id", "remote-id"} {
		if _, exists := api.kv[onboardingKeyPrefix+userID]; exists {
			t.Fatalf("ineligible user %s received onboarding", userID)
		}
	}
	// GetUsers must ask only for active users, and shouldOnboard is the
	// second line of defence for anything the listing still returns.
	if len(api.getUsersOptions) == 0 || !api.getUsersOptions[0].Active {
		t.Fatalf("unexpected user list options: %#v", api.getUsersOptions)
	}
}

func TestHashedKVKeysStayWithinLengthLimit(t *testing.T) {
	t.Parallel()

	userID := "83p9qdr4r3bn9e95c75bh58fke" // 26-char Mattermost ID shape
	keys := []string{
		mutedPostKey(userID, userID),
		sentReactionKey(userID, userID, "white_check_mark"),
	}
	for _, key := range keys {
		if n := len([]rune(key)); n > 50 {
			t.Fatalf("key %q has %d runes, want <= 50", key, n)
		}
	}
	if mutedPostKey(userID, "other-post") == mutedPostKey(userID, userID) {
		t.Fatal("muted post keys collide for different posts")
	}
	if sentReactionKey(userID, userID, "fire") == sentReactionKey(userID, userID, "heart") {
		t.Fatal("sent keys collide for different emoji")
	}
}

func TestExecuteCommandMuteAndUnmute(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}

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
	until, err := p.mutedUntil("author-id")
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
	until, _ = p.mutedUntil("author-id")
	if !until.IsZero() {
		t.Fatalf("mutedUntil after unmute = %v, want zero", until)
	}
}

func TestPauseSuppressesNotificationUntilCleared(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	if err := p.setMutedUntil("author-id", time.Now().Add(2*time.Hour)); err != nil {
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

	if err := p.clearMutedUntil("author-id"); err != nil {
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

func doPostAction(t *testing.T, p *Plugin, context map[string]any) (int, *model.PostActionIntegrationResponse) {
	t.Helper()
	body, err := json.Marshal(&model.PostActionIntegrationRequest{
		UserId: "author-id", PostId: "control-id", ChannelId: "dm-id", Context: context,
	})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, notificationSettingsPath, bytes.NewReader(body))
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

func TestMutePostButtonTogglesPostNotifications(t *testing.T) {
	t.Parallel()

	p := &Plugin{botID: "bot-id"}
	controlPost := &model.Post{Id: "control-id", UserId: "bot-id", ChannelId: "dm-id", Message: "notification"}
	model.ParseMessageAttachment(controlPost, []*model.MessageAttachment{{
		Text:    "source text",
		Actions: []*model.PostAction{p.notificationAction(false, false, "source-post-1"), p.mutePostAction("source-post-1")},
	}})
	api := &fakeMattermostAPI{
		post:    controlPost,
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{preferenceKeyPrefix + "author-id": []byte("true")},
	}
	p.api = api

	code, response := doPostAction(t, p, map[string]any{"action": "mute_post", "post_id": "source-post-1"})
	if code != http.StatusOK || response == nil {
		t.Fatalf("mute_post status = %d, want 200", code)
	}
	if response.EphemeralText != currentMessages().postMuted {
		t.Fatalf("mute_post ephemeral = %q", response.EphemeralText)
	}
	key := mutedPostKey("author-id", "source-post-1")
	if len(api.kv[key]) == 0 {
		t.Fatal("muted post key was not stored")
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
	if _, exists := api.kv[key]; exists && len(api.kv[key]) != 0 {
		t.Fatal("muted post key was not cleared")
	}
	actions = response.Update.Attachments()[0].Actions
	if len(actions) != 2 || actions[1].Integration.Context["action"] != "mute_post" {
		t.Fatalf("updated actions after unmute = %#v, want mute button second", actions)
	}
}

func TestMutedPostSkipsNotifyReaction(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	if err := p.setPostMuted("author-id", testPostID); err != nil {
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
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	if err := p.setEmojiFilter("author-id", emojiFilterSignal); err != nil {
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
	p.setPluginSettings(pluginSettings{SignalEmojis: "heart, rocket"})
	if allowed, err := p.emojiAllowed("author-id", "heart"); err != nil || !allowed {
		t.Fatalf("emojiAllowed(heart) = %v, %v; want true", allowed, err)
	}
	if allowed, err := p.emojiAllowed("author-id", "fire"); err != nil || allowed {
		t.Fatalf("emojiAllowed(fire) = %v, %v; want false for custom list", allowed, err)
	}
}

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
			allowed, err := p.channelAllowsNotifications("author-id", "channel-id", tc.channelType)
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
	allowed, err := p.channelAllowsNotifications("author-id", "channel-id", model.ChannelTypePrivate)
	if err == nil || allowed {
		t.Fatalf("lookup failure: allowed=%v err=%v, want false with error", allowed, err)
	}
}

func TestMutedSourceChannelSuppressesAndReleasesClaims(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.post.ChannelId = "source-channel"
	api.sourceChannel = &model.Channel{Id: "source-channel", Type: model.ChannelTypeOpen}
	api.channelMember = &model.ChannelMember{NotifyProps: model.StringMap{model.MarkUnreadNotifyProp: model.ChannelMarkUnreadMention}}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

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
	api.channelMember = &model.ChannelMember{NotifyProps: model.GetDefaultChannelNotifyProps()}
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
		{name: "always + dnd suppresses", mode: presenceModeAlways, status: model.StatusDnd, want: false},
		{name: "away + dnd suppresses", mode: presenceModeAway, status: model.StatusDnd, want: false},
		{name: "always + online allows", mode: presenceModeAlways, status: model.StatusOnline, want: true},
		{name: "away + online suppresses", mode: presenceModeAway, status: model.StatusOnline, want: false},
		{name: "away + away allows", mode: presenceModeAway, status: model.StatusAway, want: true},
		{name: "always + offline allows", mode: presenceModeAlways, status: model.StatusOffline, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeMattermostAPI{
				kv:     map[string][]byte{presenceKeyPrefix + "author-id": []byte(tc.mode)},
				status: &model.Status{UserId: "author-id", Status: tc.status},
			}
			p := &Plugin{api: api, botID: "bot-id"}
			allowed, err := p.presenceAllows("author-id")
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
			p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
			defer p.reactions.Close()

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
	p.reactions = newReactionAggregator(p, 250*time.Millisecond, 10*time.Second)
	defer p.reactions.Close()

	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	api.post.DeleteAt = 1720000001000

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
			allowed, err := p.threadAllows("author-id", post)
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
	allowed, err := p.threadAllows("author-id", post)
	if !allowed || err == nil {
		t.Fatalf("lookup failure: allowed=%v err=%v, want true with error", allowed, err)
	}
}

func TestUnfollowedThreadSuppressesAndReleasesClaims(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	api.threadFollowers = []string{"someone-else"}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	p.reactions = newReactionAggregator(p, 5*time.Millisecond, time.Second)
	defer p.reactions.Close()

	reaction := &model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	select {
	case post := <-api.postCreated:
		t.Fatalf("notification sent for unfollowed thread: %#v", post)
	case <-time.After(80 * time.Millisecond):
	}

	api.threadFollowers = []string{"author-id"}
	if err := p.notifyReaction(reaction); err != nil {
		t.Fatalf("second notifyReaction() error = %v", err)
	}
	post := waitForPost(t, api.postCreated)
	if !strings.Contains(post.Message, "fire") {
		t.Fatalf("notification after refollow = %q, want mention of fire", post.Message)
	}
}
