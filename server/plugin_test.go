package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

const testSiteURL = "https://chat.example.com"
const testPostID = "83p9qdr4r3bn9e95c75bh58fke"

func TestOnActivateEnsuresBotAndSendsOnboarding(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		botID:  "bot-id",
		config: testConfig(),
		listedUsers: []*model.User{
			{Id: "author-id", Username: "v.peyter"},
			{Id: "alice-id", Username: "alice"},
			{Id: "bot-user-id", Username: "another-bot", IsBot: true},
			{Id: "deleted-id", Username: "deleted", DeleteAt: 1},
			{Id: "remote-id", Username: "remote", RemoteId: model.NewString("remote-cluster")},
		},
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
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
	if api.ensuredBot == nil || api.ensuredBot.Username != botUsername || api.ensuredBot.DisplayName != botDisplayName {
		t.Fatalf("unexpected bot: %#v", api.ensuredBot)
	}
	if len(api.getUsersOptions) == 0 || !api.getUsersOptions[0].Active || api.getUsersOptions[0].PerPage != onboardingPageSize {
		t.Fatalf("unexpected user list options: %#v", api.getUsersOptions)
	}
	if len(api.createdPosts) != 2 {
		t.Fatalf("created posts = %d, want 2", len(api.createdPosts))
	}
	assertSettingsButton(t, api.createdPosts[0], "Включить уведомления", true, true)
	if string(api.kv[onboardingKeyPrefix+"author-id"]) != "sent" {
		t.Fatal("v.peyter onboarding marker was not saved")
	}
	if string(api.kv[onboardingKeyPrefix+"alice-id"]) != "sent" {
		t.Fatal("alice onboarding marker was not saved")
	}
	for _, userID := range []string{"bot-user-id", "deleted-id", "remote-id"} {
		if _, exists := api.kv[onboardingKeyPrefix+userID]; exists {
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
			onboardingKeyPrefix + "author-id": []byte("sent"),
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

func TestOnboardExistingUsersReadsAllPages(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{kv: map[string][]byte{}}
	for range onboardingPageSize + 1 {
		user := &model.User{Id: model.NewId(), Username: model.NewId()}
		api.listedUsers = append(api.listedUsers, user)
		api.kv[onboardingKeyPrefix+user.Id] = []byte("sent")
	}
	p := &Plugin{api: api, botID: "bot-id"}

	if err := p.onboardExistingUsers(context.Background()); err != nil {
		t.Fatalf("onboardExistingUsers() error = %v", err)
	}
	if len(api.getUsersOptions) != 2 || api.getUsersOptions[0].Page != 0 || api.getUsersOptions[1].Page != 1 {
		t.Fatalf("requested pages = %#v, want pages 0 and 1", api.getUsersOptions)
	}
	if len(api.createdPosts) != 0 {
		t.Fatalf("created posts = %d, want 0", len(api.createdPosts))
	}
}

func TestReconcileExistingUsersDoesNotRepeatRecentRun(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		listedUsers: []*model.User{{Id: "author-id", Username: "v.peyter"}},
		channel:     &model.Channel{Id: "dm-id"},
		kv:          map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	mutex := &fakeCancellableMutex{}

	if err := p.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("first reconcileExistingUsers() error = %v", err)
	}
	if err := p.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("second reconcileExistingUsers() error = %v", err)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	if mutex.lockCount != 2 || mutex.unlockCount != 2 {
		t.Fatalf("mutex lock/unlock counts = %d/%d, want 2/2", mutex.lockCount, mutex.unlockCount)
	}
}

func TestSendOnboardingReleasesMarkerAfterPostError(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		channel:   &model.Channel{Id: "dm-id"},
		createErr: model.NewAppError("test", "test", nil, "", http.StatusInternalServerError),
		kv:        map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	if err := p.sendOnboarding(&model.User{Id: "author-id", Username: "v.peyter"}); err == nil {
		t.Fatal("sendOnboarding() error = nil, want an error")
	}
	if _, exists := api.kv[onboardingKeyPrefix+"author-id"]; exists {
		t.Fatal("onboarding marker was not released after post error")
	}
}

func TestUserHasBeenCreatedSendsOnboardingOnce(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		channel: &model.Channel{Id: "dm-id"},
		kv:      map[string][]byte{},
	}
	p := &Plugin{api: api, botID: "bot-id"}
	user := &model.User{Id: "new-user-id", Username: "new.user"}

	p.UserHasBeenCreated(nil, user)
	p.UserHasBeenCreated(nil, user)
	p.UserHasBeenCreated(nil, &model.User{Id: "new-bot-id", Username: "new.bot", IsBot: true})

	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	if string(api.kv[onboardingKeyPrefix+user.Id]) != "sent" {
		t.Fatal("new user onboarding marker was not saved")
	}
}

func TestAdminStatsCommandReportsEnabledUsers(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		hasPermission: true,
		listedUsers: []*model.User{
			{Id: "charlie-id", Username: "charlie"},
			{Id: "alice-id", Username: "alice"},
			{Id: "disabled-id", Username: "disabled"},
			{Id: "bot-user-id", Username: "enabled-bot", IsBot: true},
		},
		channel: &model.Channel{Id: "dm-id"},
		kv: map[string][]byte{
			preferenceKeyPrefix + "alice-id":    []byte("true"),
			preferenceKeyPrefix + "charlie-id":  []byte("true"),
			preferenceKeyPrefix + "disabled-id": []byte("false"),
			preferenceKeyPrefix + "bot-user-id": []byte("true"),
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
	if report.Message != "Уведомления включили: **2**\n`alice`\n`charlie`" {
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

func TestNotifyReactionSkipsWebhookPost(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{
			Id:     "post-id",
			UserId: "webhook-owner-id",
			Props: model.StringInterface{
				model.PostPropsFromWebhook: "true",
			},
		},
		kv: map[string][]byte{
			preferenceKeyPrefix + "webhook-owner-id": []byte("true"),
		},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "heart"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for a reaction to a webhook post")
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

type noopScheduledJob struct{}

func (noopScheduledJob) Close() error {
	return nil
}

func newTestPlugin(api mattermostAPI) *Plugin {
	p := &Plugin{api: api}
	p.startOnboarding = func(ctx context.Context) (scheduledJob, error) {
		if err := p.onboardExistingUsers(ctx); err != nil {
			return nil, err
		}
		return noopScheduledJob{}, nil
	}
	return p
}

type fakeCancellableMutex struct {
	lockCount   int
	unlockCount int
	lockErr     error
}

func (m *fakeCancellableMutex) LockWithContext(_ context.Context) error {
	m.lockCount++
	return m.lockErr
}

func (m *fakeCancellableMutex) Unlock() {
	m.unlockCount++
}

type fakeMattermostAPI struct {
	botID           string
	ensureBotErr    error
	ensuredBot      *model.Bot
	config          *model.Config
	post            *model.Post
	postErr         *model.AppError
	user            *model.User
	userErr         *model.AppError
	users           map[string]*model.User
	listedUsers     []*model.User
	getUsersOptions []*model.UserGetOptions
	getUsersErr     *model.AppError
	hasPermission   bool
	channel         *model.Channel
	channelErr      *model.AppError
	createdPosts    []*model.Post
	createErr       *model.AppError
	kv              map[string][]byte
	kvGetErr        *model.AppError
	kvSetErr        *model.AppError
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

func (f *fakeMattermostAPI) GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError) {
	optionsCopy := *options
	f.getUsersOptions = append(f.getUsersOptions, &optionsCopy)
	if f.getUsersErr != nil {
		return nil, f.getUsersErr
	}
	start := options.Page * options.PerPage
	if start >= len(f.listedUsers) {
		return []*model.User{}, nil
	}
	end := start + options.PerPage
	if end > len(f.listedUsers) {
		end = len(f.listedUsers)
	}
	return f.listedUsers[start:end], nil
}

func (f *fakeMattermostAPI) GetDirectChannel(_, _ string) (*model.Channel, *model.AppError) {
	return f.channel, f.channelErr
}

func (f *fakeMattermostAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	f.createdPosts = append(f.createdPosts, post)
	return post, f.createErr
}

func (f *fakeMattermostAPI) HasPermissionTo(_ string, _ *model.Permission) bool {
	return f.hasPermission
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
