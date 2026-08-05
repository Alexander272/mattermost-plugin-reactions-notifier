package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

const testSiteURL = "https://chat.example.com"
const testPostID = "83p9qdr4r3bn9e95c75bh58fke"

func TestOnActivateEnsuresBotAndSendsOnboarding(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		botID:          "bot-id",
		config:         testConfig(),
		userByUsername: &model.User{Id: "author-id", Username: "v.peyter"},
		channel:        &model.Channel{Id: "dm-id"},
		kv:             map[string][]byte{},
	}
	p := &Plugin{api: api}

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if p.botID != "bot-id" {
		t.Fatalf("botID = %q, want %q", p.botID, "bot-id")
	}
	if p.siteURL != testSiteURL {
		t.Fatalf("siteURL = %q, want %q", p.siteURL, testSiteURL)
	}
	if api.ensuredBot == nil || api.ensuredBot.Username != botUsername || api.ensuredBot.DisplayName != botDisplayName {
		t.Fatalf("unexpected bot: %#v", api.ensuredBot)
	}
	if len(api.requestedUsernames) != 1 || api.requestedUsernames[0] != "v.peyter" {
		t.Fatalf("requested usernames = %v, want [v.peyter]", api.requestedUsernames)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	assertSettingsButton(t, api.createdPosts[0], "Включить уведомления", true, true)
	if string(api.kv[onboardingKeyPrefix+"author-id"]) != "sent" {
		t.Fatal("onboarding marker was not saved")
	}
}

func TestOnActivateDoesNotRepeatOnboarding(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		botID:          "bot-id",
		config:         testConfig(),
		userByUsername: &model.User{Id: "author-id", Username: "v.peyter"},
		kv: map[string][]byte{
			onboardingKeyPrefix + "author-id": []byte("sent"),
		},
	}
	p := &Plugin{api: api}

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
	}
}

func TestSendOnboardingReleasesMarkerAfterPostError(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		userByUsername: &model.User{Id: "author-id", Username: "v.peyter"},
		channel:        &model.Channel{Id: "dm-id"},
		createErr:      model.NewAppError("test", "test", nil, "", http.StatusInternalServerError),
		kv:             map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	if err := p.sendOnboarding("v.peyter"); err == nil {
		t.Fatal("sendOnboarding() error = nil, want an error")
	}
	if _, exists := api.kv[onboardingKeyPrefix+"author-id"]; exists {
		t.Fatal("onboarding marker was not released after post error")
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

func TestNotifyReactionIsDisabledByDefault(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{Id: testPostID, UserId: "author-id"},
		kv:   map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
	}
}

func TestNotifyReactionSendsMentionAndPermalinkWhenEnabled(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{
			Id:       testPostID,
			UserId:   "author-id",
			Message:  "Исходное сообщение",
			CreateAt: 1720000000000,
		},
		users: map[string]*model.User{
			"reactor-id": {Id: "reactor-id", Username: "alice"},
			"author-id":  {Id: "author-id", Username: "v.peyter", FirstName: "Владислав", LastName: "Пейтер"},
		},
		channel: &model.Channel{Id: "dm-id"},
		kv: map[string][]byte{
			preferenceKeyPrefix + "author-id": []byte("true"),
		},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{
		PostId:    testPostID,
		UserId:    "reactor-id",
		EmojiName: "fire",
	})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	createdPost := api.createdPosts[0]
	if createdPost.ChannelId != "dm-id" || createdPost.UserId != "bot-id" {
		t.Fatalf("unexpected notification destination: %#v", createdPost)
	}
	wantMessage := "@alice поставил реакцию :fire: на ваше сообщение:\n\nhttps://chat.example.com/_redirect/pl/" + testPostID
	if createdPost.Message != wantMessage {
		t.Fatalf("message = %q, want %q", createdPost.Message, wantMessage)
	}
	attachments := createdPost.Attachments()
	if len(attachments) != 1 {
		t.Fatalf("attachments = %d, want 1", len(attachments))
	}
	attachment := attachments[0]
	wantPermalink := testSiteURL + "/_redirect/pl/" + testPostID
	if attachment.AuthorName != "Владислав Пейтер" || attachment.AuthorIcon != testSiteURL+"/api/v4/users/author-id/image" {
		t.Fatalf("unexpected attachment author: %#v", attachment)
	}
	if attachment.TitleLink != wantPermalink || attachment.Text != "Исходное сообщение" || attachment.Footer != "Исходное сообщение" {
		t.Fatalf("unexpected source post context: %#v", attachment)
	}
	assertSettingsButton(t, createdPost, "Выключить уведомления", false, false)
}

func TestNotifyReactionSkipsOwnReaction(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "user-id"}, kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "thumbsup"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for the author's own reaction")
	}
}

func TestNotifyReactionSkipsBotPost(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "bot-id"}, kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "heart"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for a reaction to the bot post")
	}
}

func TestNotificationSettingsButton(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		enabled    bool
		buttonName string
		nextValue  bool
	}{
		{name: "enable", enabled: true, buttonName: "Выключить уведомления", nextValue: false},
		{name: "disable", enabled: false, buttonName: "Включить уведомления", nextValue: true},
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
			r := httptest.NewRequest(http.MethodPost, notificationSettingsPath, bytes.NewReader(body))
			r.Header.Set("Mattermost-User-Id", "author-id")
			w := httptest.NewRecorder()

			p.ServeHTTP(nil, w, r)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
			}
			if got := string(api.kv[preferenceKeyPrefix+"author-id"]); got != map[bool]string{true: "true", false: "false"}[tc.enabled] {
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

	p := &Plugin{botID: "bot-id"}
	notificationPost := &model.Post{
		Id:        "notification-id",
		UserId:    "bot-id",
		ChannelId: "dm-id",
		Message:   "Уведомление о реакции",
	}
	model.ParseSlackAttachment(notificationPost, []*model.SlackAttachment{{
		Text:    "Исходное сообщение",
		Actions: []*model.PostAction{p.notificationAction(false, false)},
	}})
	api := &fakeMattermostAPI{
		post:    notificationPost,
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{preferenceKeyPrefix + "author-id": []byte("true")},
	}
	p.api = api
	body := []byte(`{"user_id":"author-id","post_id":"notification-id","channel_id":"dm-id","context":{"enabled":false,"update_control":false}}`)
	r := httptest.NewRequest(http.MethodPost, notificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", w.Code, http.StatusOK, w.Body.String())
	}
	if got := string(api.kv[preferenceKeyPrefix+"author-id"]); got != "false" {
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
	assertSettingsButton(t, response.Update, "Включить уведомления", true, false)
}

func TestNotificationSettingsRejectsAnotherUser(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id"}
	body := []byte(`{"user_id":"another-user","post_id":"control-id","channel_id":"dm-id","context":{"enabled":true}}`)
	r := httptest.NewRequest(http.MethodPost, notificationSettingsPath, bytes.NewReader(body))
	r.Header.Set("Mattermost-User-Id", "author-id")
	w := httptest.NewRecorder()

	p.ServeHTTP(nil, w, r)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func assertSettingsButton(t *testing.T, post *model.Post, wantName string, wantEnabled, wantUpdateControl bool) {
	t.Helper()
	if post == nil {
		t.Fatal("settings post is nil")
	}
	attachments := post.Attachments()
	if len(attachments) != 1 || len(attachments[0].Actions) != 1 {
		t.Fatalf("unexpected settings attachments: %#v", attachments)
	}
	action := attachments[0].Actions[0]
	if action.Name != wantName {
		t.Fatalf("button name = %q, want %q", action.Name, wantName)
	}
	wantURL := "/plugins/" + pluginID + notificationSettingsPath
	if action.Integration == nil || action.Integration.URL != wantURL {
		t.Fatalf("button URL = %q, want %q", action.Integration.URL, wantURL)
	}
	if action.Integration == nil || action.Integration.Context["enabled"] != wantEnabled {
		t.Fatalf("unexpected button integration: %#v", action.Integration)
	}
	if action.Integration.Context["update_control"] != wantUpdateControl {
		t.Fatalf("update_control = %v, want %v", action.Integration.Context["update_control"], wantUpdateControl)
	}
}

func testConfig() *model.Config {
	config := &model.Config{}
	config.ServiceSettings.SiteURL = model.NewString(testSiteURL)
	return config
}

type fakeMattermostAPI struct {
	botID              string
	ensureBotErr       error
	ensuredBot         *model.Bot
	config             *model.Config
	post               *model.Post
	postErr            *model.AppError
	user               *model.User
	userErr            *model.AppError
	users              map[string]*model.User
	userByUsername     *model.User
	usernameErr        *model.AppError
	requestedUsernames []string
	channel            *model.Channel
	channelErr         *model.AppError
	createdPosts       []*model.Post
	createErr          *model.AppError
	kv                 map[string][]byte
	kvGetErr           *model.AppError
	kvSetErr           *model.AppError
}

func (f *fakeMattermostAPI) EnsureBotUser(bot *model.Bot) (string, error) {
	botCopy := *bot
	f.ensuredBot = &botCopy
	return f.botID, f.ensureBotErr
}

func (f *fakeMattermostAPI) GetConfig() *model.Config {
	return f.config
}

func (f *fakeMattermostAPI) GetPost(_ string) (*model.Post, *model.AppError) {
	return f.post, f.postErr
}

func (f *fakeMattermostAPI) GetUser(userID string) (*model.User, *model.AppError) {
	if user, ok := f.users[userID]; ok {
		return user, f.userErr
	}
	return f.user, f.userErr
}

func (f *fakeMattermostAPI) GetUserByUsername(username string) (*model.User, *model.AppError) {
	f.requestedUsernames = append(f.requestedUsernames, username)
	return f.userByUsername, f.usernameErr
}

func (f *fakeMattermostAPI) GetDirectChannel(_, _ string) (*model.Channel, *model.AppError) {
	return f.channel, f.channelErr
}

func (f *fakeMattermostAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	f.createdPosts = append(f.createdPosts, post)
	return post, f.createErr
}

func (f *fakeMattermostAPI) KVGet(key string) ([]byte, *model.AppError) {
	return f.kv[key], f.kvGetErr
}

func (f *fakeMattermostAPI) KVSet(key string, value []byte) *model.AppError {
	if f.kv == nil {
		f.kv = map[string][]byte{}
	}
	f.kv[key] = value
	return f.kvSetErr
}

func (f *fakeMattermostAPI) KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError) {
	if f.kvSetErr != nil {
		return false, f.kvSetErr
	}
	if f.kv == nil {
		f.kv = map[string][]byte{}
	}
	current, exists := f.kv[key]
	if options.Atomic {
		if options.OldValue == nil && exists {
			return false, nil
		}
		if options.OldValue != nil && string(current) != string(options.OldValue) {
			return false, nil
		}
	}
	f.kv[key] = value
	return true, nil
}

func (f *fakeMattermostAPI) KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError) {
	if f.kvSetErr != nil {
		return false, f.kvSetErr
	}
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	f.kv[key] = newValue
	return true, nil
}

func (f *fakeMattermostAPI) KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError) {
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	delete(f.kv, key)
	return true, nil
}
