package notifications

import (
	"github.com/mattermost/mattermost/server/public/model"
)

type fakeAPI struct {
	users map[string]*model.User
}

func (f *fakeAPI) GetPost(string) (*model.Post, *model.AppError) { return nil, nil }
func (f *fakeAPI) GetUser(userID string) (*model.User, *model.AppError) {
	if user, ok := f.users[userID]; ok {
		return user, nil
	}
	return &model.User{Id: userID, Username: userID}, nil
}
func (f *fakeAPI) GetDirectChannel(string, string) (*model.Channel, *model.AppError) {
	return &model.Channel{Id: "dm-id"}, nil
}
func (f *fakeAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) { return post, nil }
func (f *fakeAPI) KVSetWithOptions(string, []byte, model.PluginKVSetOptions) (bool, *model.AppError) {
	return true, nil
}
func (f *fakeAPI) KVCompareAndDelete(string, []byte) (bool, *model.AppError) { return true, nil }

func newTestManager(text Text) *Manager {
	manager, err := New(Dependencies{
		API: &fakeAPI{users: map[string]*model.User{
			"alice-id": {Id: "alice-id", Username: "alice"},
			"bob-id":   {Id: "bob-id", Username: "bob"},
		}},
		BotID: "bot-id", SiteURL: "https://chat.example.com",
		Debounce: 1 << 60, MaxWait: 1 << 60,
		NotificationsEnabled:       func(string) (bool, error) { return true, nil },
		PresenceAllows:             func(string) (bool, error) { return true, nil },
		PauseAllows:                func(string) (bool, error) { return true, nil },
		IsPostMuted:                func(string, string) (bool, error) { return false, nil },
		ChannelAllowsNotifications: func(string, string, model.ChannelType) (bool, error) { return true, nil },
		ThreadAllows:               func(string, *model.Post) (bool, error) { return true, nil },
		SourceChannelType:          func(string) model.ChannelType { return model.ChannelTypeOpen },
		PreviewScope:               func(string) (string, error) { return PreviewScopeOff, nil },
		NotificationActions:        func(string, string, bool) []*model.PostAction { return nil },
		LocalizedText:              func() Text { return text },
	})
	if err != nil {
		panic(err)
	}
	return manager
}
