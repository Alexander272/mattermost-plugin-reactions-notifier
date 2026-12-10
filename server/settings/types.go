package settings

import (
	"context"

	"github.com/mattermost/mattermost/server/public/model"
)

// API is the Mattermost API surface used by the settings subsystem.
type API interface {
	GetPost(postID string) (*model.Post, *model.AppError)
	GetChannelMember(channelID, userID string) (*model.ChannelMember, *model.AppError)
	GetThreadFollowers(threadID string) ([]string, *model.AppError)
	GetUserStatus(userID string) (*model.Status, *model.AppError)
	GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
	KVGet(key string) ([]byte, *model.AppError)
	KVSet(key string, value []byte) *model.AppError
	KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError)
	KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError)
	KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError)
}

// CancellableMutex allows onboarding reconciliation to stop while waiting
// for the cluster-wide lock.
type CancellableMutex interface {
	LockWithContext(ctx context.Context) error
	Unlock()
}

// ScheduledJob can be closed after its context has been cancelled.
type ScheduledJob interface {
	Close() error
}

// Dependencies are supplied by the plugin package. Settings does not import
// package main and has no access to Plugin internals.
type Dependencies struct {
	API            API
	BotID          string
	PluginID       string
	DefaultEnabled func() bool
	SignalEmojis   func() string
	SendOnboarding func() bool
	// MessagePreviewCeiling returns the administrator-set maximum message
	// preview scope (off/channels/all); users may only narrow below it.
	MessagePreviewCeiling func() string
	// ImportantFilterAllowed reports whether the administrator enables the
	// important-only reaction filter feature at all.
	ImportantFilterAllowed   func() bool
	CollapsedThreadsDisabled func() bool
	NewMutex                 func(name string) (CancellableMutex, error)
	Text                     func() Text
	TextForUser              func(userID string) Text
	LogError                 func(message string, keyValuePairs ...any)
}

// Text contains localized strings needed by settings cards and HTTP actions.
type Text struct {
	DisableButton         string
	EnableButton          string
	SettingsButton        string
	SettingsCardSent      string
	PresenceButtonAway    string
	PresenceButtonAlways  string
	PauseButton           string
	UnpauseButton         string
	FilterSignalButton    string
	FilterAllButton       string
	MutePostButton        string
	UnmutePostButton      string
	SettingsCardText      string
	StatusFormat          string
	StateEnabled          string
	StateDisabled         string
	PresenceAlwaysState   string
	PresenceAwayOnlyState string
	FilterSignalState     string
	FilterAllState        string
	PreviewButtonOff      string
	PreviewButtonChannels string
	PreviewButtonAll      string
	PreviewStateOff       string
	PreviewStateChannels  string
	PreviewStateAll       string
	PreviewSetFormat      string
	FilterUnavailable     string
	SignalEmojis          string
	PausedStatusFormat    string
	FilterSignalSet       string
	NotificationsDisabled string
	NotificationsEnabled  string
	PresenceAwaySet       string
	PresenceAlwaysSet     string
	PauseCleared          string
	PauseSetFormat        string
	FilterAllSet          string
	PostMuted             string
	PostUnmuted           string
	AdminStatsError       string
	AdminEnabledHeader    string
	AdminEmptyList        string
	AdminContinue         string
	DurationMinutes       string
	DurationHours         string
	DurationDays          string
}

// Manager owns user preferences, notification policies, settings UI, HTTP
// actions, onboarding and the administrative enabled-users report.
type Manager struct {
	deps Dependencies
}
