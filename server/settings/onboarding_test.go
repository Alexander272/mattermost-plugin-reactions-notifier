package settings

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestOnboardExistingUsersReadsAllPages(t *testing.T) {
	t.Parallel()

	api := &fakeSettingsAPI{kv: map[string][]byte{}}
	for range OnboardingPageSize + 1 {
		user := &model.User{Id: model.NewId(), Username: model.NewId()}
		api.listedUsers = append(api.listedUsers, user)
		api.kv[OnboardingKeyPrefix+user.Id] = []byte("sent")
	}
	manager := newTestSettingsManager(api, true, nil)

	if err := manager.onboardExistingUsers(context.Background()); err != nil {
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

	api := &fakeSettingsAPI{
		listedUsers: []*model.User{{Id: "author-id", Username: "v.peyter"}},
		channel:     &model.Channel{Id: "dm-id"},
		kv:          map[string][]byte{},
	}
	mutex := &fakeCancellableMutex{}
	manager := newTestSettingsManager(api, true, mutex)

	if err := manager.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("first reconcileExistingUsers() error = %v", err)
	}
	if err := manager.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("second reconcileExistingUsers() error = %v", err)
	}
	if len(api.createdPosts) != 1 {
		t.Fatalf("created posts = %d, want 1", len(api.createdPosts))
	}
	if mutex.lockCount != 2 || mutex.unlockCount != 2 {
		t.Fatalf("mutex lock/unlock counts = %d/%d, want 2/2", mutex.lockCount, mutex.unlockCount)
	}
}

func TestDisabledReconcileDoesNotTakeClusterMutex(t *testing.T) {
	t.Parallel()

	api := &fakeSettingsAPI{kv: map[string][]byte{}}
	mutex := &fakeCancellableMutex{}
	manager := newTestSettingsManager(api, false, mutex)
	if err := manager.reconcileExistingUsers(context.Background(), mutex); err != nil {
		t.Fatalf("reconcileExistingUsers() with onboarding disabled error = %v", err)
	}
	if mutex.lockCount != 0 || mutex.unlockCount != 0 {
		t.Fatalf("mutex lock/unlock counts = %d/%d, want 0/0", mutex.lockCount, mutex.unlockCount)
	}
	if len(api.createdPosts) != 0 || len(api.kv) != 0 {
		t.Fatalf("disabled onboarding created posts=%d KV entries=%d, want 0/0", len(api.createdPosts), len(api.kv))
	}
}

func TestSendOnboardingReleasesMarkerAfterPostError(t *testing.T) {
	t.Parallel()

	api := &fakeSettingsAPI{
		channel:   &model.Channel{Id: "dm-id"},
		createErr: model.NewAppError("test", "test", nil, "", http.StatusInternalServerError),
		kv:        map[string][]byte{},
	}
	manager := newTestSettingsManager(api, true, nil)

	if err := manager.SendOnboarding(&model.User{Id: "author-id", Username: "v.peyter"}); err == nil {
		t.Fatal("SendOnboarding() error = nil, want an error")
	}
	if _, exists := api.kv[OnboardingKeyPrefix+"author-id"]; exists {
		t.Fatal("onboarding marker was not released after post error")
	}
}

func newTestSettingsManager(api API, onboarding bool, mutex CancellableMutex) *Manager {
	return mustNewTestSettingsManager(api, onboarding, mutex)
}

func mustNewTestSettingsManager(api API, onboarding bool, mutex CancellableMutex) *Manager {
	manager, err := New(Dependencies{
		API: api, BotID: "bot-id", PluginID: "reactions-notifier",
		DefaultEnabled:           func() bool { return false },
		SignalEmojis:             func() string { return "fire,heart" },
		SendOnboarding:           func() bool { return onboarding },
		CollapsedThreadsDisabled: func() bool { return false },
		NewMutex: func(string) (CancellableMutex, error) {
			if mutex == nil {
				return nil, errors.New("test mutex was not configured")
			}
			return mutex, nil
		},
		Text: func() Text {
			return Text{
				DisableButton: "Disable", EnableButton: "Enable",
				PresenceButtonAway: "Away", PresenceButtonAlways: "Always",
				PauseButton: "Pause", UnpauseButton: "Resume",
				FilterSignalButton: "Signal", FilterAllButton: "All",
				MutePostButton: "Mute", UnmutePostButton: "Unmute",
				SettingsCardText:   "Notification settings",
				PausedStatusFormat: "Paused for %s", FilterSignalSet: "Signal emojis only",
			}
		},
	})
	if err != nil {
		panic(err)
	}
	return manager
}

type fakeCancellableMutex struct {
	lockCount   int
	unlockCount int
	lockErr     error
}

func (m *fakeCancellableMutex) LockWithContext(context.Context) error {
	m.lockCount++
	return m.lockErr
}

func (m *fakeCancellableMutex) Unlock() {
	m.unlockCount++
}

type fakeSettingsAPI struct {
	listedUsers     []*model.User
	getUsersOptions []*model.UserGetOptions
	channel         *model.Channel
	createdPosts    []*model.Post
	createErr       *model.AppError
	kv              map[string][]byte
}

func (f *fakeSettingsAPI) GetPost(string) (*model.Post, *model.AppError) { return nil, nil }
func (f *fakeSettingsAPI) GetChannelMember(string, string) (*model.ChannelMember, *model.AppError) {
	return &model.ChannelMember{NotifyProps: model.GetDefaultChannelNotifyProps()}, nil
}
func (f *fakeSettingsAPI) GetThreadFollowers(string) ([]string, *model.AppError) { return nil, nil }
func (f *fakeSettingsAPI) GetUserStatus(string) (*model.Status, *model.AppError) { return nil, nil }
func (f *fakeSettingsAPI) GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError) {
	copy := *options
	f.getUsersOptions = append(f.getUsersOptions, &copy)
	start := options.Page * options.PerPage
	if start >= len(f.listedUsers) {
		return []*model.User{}, nil
	}
	end := min(start+options.PerPage, len(f.listedUsers))
	return f.listedUsers[start:end], nil
}
func (f *fakeSettingsAPI) GetDirectChannel(string, string) (*model.Channel, *model.AppError) {
	return f.channel, nil
}
func (f *fakeSettingsAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	f.createdPosts = append(f.createdPosts, post)
	return post, f.createErr
}
func (f *fakeSettingsAPI) KVGet(key string) ([]byte, *model.AppError) {
	return append([]byte(nil), f.kv[key]...), nil
}
func (f *fakeSettingsAPI) KVSet(key string, value []byte) *model.AppError {
	f.kv[key] = append([]byte(nil), value...)
	return nil
}
func (f *fakeSettingsAPI) KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError) {
	if options.Atomic && options.OldValue == nil {
		if _, exists := f.kv[key]; exists {
			return false, nil
		}
	}
	f.kv[key] = append([]byte(nil), value...)
	return true, nil
}
func (f *fakeSettingsAPI) KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError) {
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	f.kv[key] = append([]byte(nil), newValue...)
	return true, nil
}
func (f *fakeSettingsAPI) KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError) {
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	delete(f.kv, key)
	return true, nil
}
