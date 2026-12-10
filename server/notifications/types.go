package notifications

import (
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const (
	DefaultDebounce       = 20 * time.Second
	DefaultMaxWait        = 2 * time.Minute
	maxSummaryEmojis      = 5
	maxPreviewRunes       = 500
	sentReactionKeyPrefix = "sent_"
	sentReactionTTL       = 600
)

// API is the subset of Mattermost's plugin API required by this package.
type API interface {
	GetPost(postID string) (*model.Post, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
	KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError)
	KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError)
}

// Text contains localized strings used to render reaction notifications.
type Text struct {
	Language          string
	SingleReaction    string
	SameUserReactions string
	MultipleReactions string
	SingularUserVerb  string
	PluralUserVerb    string
	UserForms         [3]string
	ReactionForms     [3]string
	SourcePost        string
	ThreadReply       string
	GoToPost          string
	More              string
}

// Dependencies are supplied by the host integration layer. Policy decisions
// are injected through callbacks, typically backed by settings.Manager.
type Dependencies struct {
	API                        API
	BotID                      string
	SiteURL                    string
	Debounce                   time.Duration
	MaxWait                    time.Duration
	NotificationsEnabled       func(userID string) (bool, error)
	PresenceAllows             func(userID string) (bool, error)
	PauseAllows                func(userID string) (bool, error)
	IsPostMuted                func(userID, postID string) (bool, error)
	ChannelAllowsNotifications func(userID, channelID string, channelType model.ChannelType) (bool, error)
	ThreadAllows               func(authorID string, sourcePost *model.Post) (bool, error)
	SourceChannelType          func(channelID string) model.ChannelType
	IncludeMessagePreview      func() bool
	NotificationActions        func(userID string, currentEnabled bool, sourcePostID string, muted bool) []*model.PostAction
	LocalizedText              func() Text
	LocalizedTextForUser       func(userID string) Text
	LogError                   func(message string, keyValuePairs ...any)
}

// pendingReaction is the internal representation of a reaction being aggregated.
type pendingReaction struct {
	UserID    string
	EmojiName string
	AddedAt   time.Time
	CreateAt  int64
	confirmed bool
	reserveID uint64
}

type reactionKey struct{ userID, emojiName string }
type reservation struct {
	postID string
	key    reactionKey
	id     uint64
}
type batch struct {
	id         uint64
	postID     string
	authorID   string
	reactions  map[reactionKey]pendingReaction
	startedAt  time.Time
	lastAt     time.Time
	generation uint64
	timer      *time.Timer
}
type batchSnapshot struct {
	postID, authorID string
	reactions        []pendingReaction
}
type sentClaim struct {
	key   string
	lease []byte
}

// sentReactionKey hashes the composite key to stay within plugin-KV key limits.
func sentReactionKey(postID, userID, emojiName string) string {
	sum := sha256.Sum256([]byte(postID + "\x00" + userID + "\x00" + emojiName))
	return sentReactionKeyPrefix + hex.EncodeToString(sum[:])[:32]
}
