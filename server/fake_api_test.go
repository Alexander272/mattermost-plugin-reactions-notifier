package main

import (
	"sync"

	"github.com/mattermost/mattermost/server/public/model"
)

// fakeMattermostAPI is a thread-safe test double: every method accesses the
// shared state under mu and returns copies, so background flush goroutines
// never race with the test goroutine. Tests that need to mutate state while
// a flush may be in flight must use the locked setters below instead of
// assigning fields directly.
type fakeMattermostAPI struct {
	mu                    sync.Mutex
	botID                 string
	ensureBotErr          error
	ensuredBot            *model.Bot
	config                *model.Config
	post                  *model.Post
	postErr               *model.AppError
	getPostStarted        chan struct{}
	continueGetPost       chan struct{}
	user                  *model.User
	userErr               *model.AppError
	users                 map[string]*model.User
	listedUsers           []*model.User
	getUsersOptions       []*model.UserGetOptions
	getUsersErr           *model.AppError
	hasPermission         bool
	channel               *model.Channel
	channelErr            *model.AppError
	directChannelStarted  chan struct{}
	continueDirectChannel chan struct{}
	directChannelOnce     sync.Once
	createdPosts          []*model.Post
	postCreated           chan *model.Post
	createErr             *model.AppError
	kv                    map[string][]byte
	kvGetErr              *model.AppError
	kvSetErr              *model.AppError
	sourceChannel         *model.Channel
	sourceChannelErr      *model.AppError
	channelMember         *model.ChannelMember
	channelMemberErr      *model.AppError
	threadFollowers       []string
	threadFollowersErr    *model.AppError
	status                *model.Status
	statusErr             *model.AppError
	pluginConfig          pluginSettings
	loadConfigErr         error
	registeredCommands    []*model.Command
	registerCommandErr    error
}

func (f *fakeMattermostAPI) setPostChannelID(channelID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.post != nil {
		f.post.ChannelId = channelID
	}
}

func (f *fakeMattermostAPI) setSourceChannel(channel *model.Channel) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sourceChannel = channel
}

func (f *fakeMattermostAPI) setPostDeleteAt(deleteAt int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.post != nil {
		f.post.DeleteAt = deleteAt
	}
}

func (f *fakeMattermostAPI) setChannelMember(member *model.ChannelMember) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.channelMember = member
}

func (f *fakeMattermostAPI) setThreadFollowers(followers []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threadFollowers = append([]string(nil), followers...)
}

func (f *fakeMattermostAPI) setCreateErr(err *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createErr = err
}

func (f *fakeMattermostAPI) setHasPermission(allowed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hasPermission = allowed
}

func (f *fakeMattermostAPI) setUserBot(userID string, isBot bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if user, ok := f.users[userID]; ok && user != nil {
		user.IsBot = isBot
	}
}

func cloneChannel(channel *model.Channel) *model.Channel {
	if channel == nil {
		return nil
	}
	clone := *channel
	return &clone
}

func cloneUser(user *model.User) *model.User {
	if user == nil {
		return nil
	}
	clone := *user
	return &clone
}

func (f *fakeMattermostAPI) EnsureBotUser(bot *model.Bot) (string, error) {
	botCopy := *bot
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ensuredBot = &botCopy
	return f.botID, f.ensureBotErr
}

func (f *fakeMattermostAPI) GetConfig() *model.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.config == nil {
		return nil
	}
	clone := *f.config
	return &clone
}

func (f *fakeMattermostAPI) GetPost(_ string) (*model.Post, *model.AppError) {
	if f.getPostStarted != nil {
		f.getPostStarted <- struct{}{}
		<-f.continueGetPost
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.post == nil {
		return nil, f.postErr
	}
	return f.post.Clone(), f.postErr
}

func (f *fakeMattermostAPI) GetChannel(channelID string) (*model.Channel, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sourceChannel != nil {
		return cloneChannel(f.sourceChannel), f.sourceChannelErr
	}
	return &model.Channel{Id: channelID, Type: model.ChannelTypeOpen}, f.sourceChannelErr
}

func (f *fakeMattermostAPI) GetChannelMember(string, string) (*model.ChannelMember, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.channelMemberErr != nil {
		return nil, f.channelMemberErr
	}
	if f.channelMember != nil {
		clone := *f.channelMember
		if f.channelMember.NotifyProps != nil {
			props := make(model.StringMap, len(f.channelMember.NotifyProps))
			for key, value := range f.channelMember.NotifyProps {
				props[key] = value
			}
			clone.NotifyProps = props
		}
		return &clone, nil
	}
	return &model.ChannelMember{NotifyProps: model.GetDefaultChannelNotifyProps()}, nil
}

func (f *fakeMattermostAPI) GetThreadFollowers(string) ([]string, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.threadFollowers...), f.threadFollowersErr
}

func (f *fakeMattermostAPI) GetUserStatus(string) (*model.Status, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status == nil {
		return nil, f.statusErr
	}
	clone := *f.status
	return &clone, f.statusErr
}

func (f *fakeMattermostAPI) LoadPluginConfiguration(dest any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loadConfigErr != nil {
		return f.loadConfigErr
	}
	if settings, ok := dest.(*pluginSettings); ok {
		*settings = f.pluginConfig
	}
	return nil
}

func (f *fakeMattermostAPI) RegisterCommand(command *model.Command) error {
	commandCopy := *command
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registeredCommands = append(f.registeredCommands, &commandCopy)
	return f.registerCommandErr
}

func (f *fakeMattermostAPI) GetUser(userID string) (*model.User, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if user, ok := f.users[userID]; ok {
		return cloneUser(user), f.userErr
	}
	return cloneUser(f.user), f.userErr
}

func (f *fakeMattermostAPI) GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError) {
	optionsCopy := *options
	f.mu.Lock()
	defer f.mu.Unlock()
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
	users := make([]*model.User, 0, end-start)
	for _, user := range f.listedUsers[start:end] {
		users = append(users, cloneUser(user))
	}
	return users, nil
}

func (f *fakeMattermostAPI) GetDirectChannel(_, _ string) (*model.Channel, *model.AppError) {
	if f.directChannelStarted != nil {
		f.directChannelOnce.Do(func() {
			f.directChannelStarted <- struct{}{}
			<-f.continueDirectChannel
		})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return cloneChannel(f.channel), f.channelErr
}

func (f *fakeMattermostAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	f.mu.Lock()
	f.createdPosts = append(f.createdPosts, post)
	createErr := f.createErr
	created := f.postCreated
	f.mu.Unlock()
	if created != nil {
		created <- post
	}
	return post, createErr
}

func (f *fakeMattermostAPI) HasPermissionTo(_ string, _ *model.Permission) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hasPermission
}

func (f *fakeMattermostAPI) KVGet(key string) ([]byte, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]byte(nil), f.kv[key]...), f.kvGetErr
}

func (f *fakeMattermostAPI) KVSet(key string, value []byte) *model.AppError {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kv == nil {
		f.kv = map[string][]byte{}
	}
	f.kv[key] = append([]byte(nil), value...)
	return f.kvSetErr
}

func (f *fakeMattermostAPI) KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	f.kv[key] = append([]byte(nil), value...)
	return true, nil
}

func (f *fakeMattermostAPI) KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kvSetErr != nil {
		return false, f.kvSetErr
	}
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	f.kv[key] = append([]byte(nil), newValue...)
	return true, nil
}

func (f *fakeMattermostAPI) KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(f.kv[key]) != string(oldValue) {
		return false, nil
	}
	delete(f.kv, key)
	return true, nil
}
