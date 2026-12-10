package settings

import "time"

// DefaultSignalEmojis is the built-in important-only filter list: taken
// into work, done, question, urgent and blocked signals, without polite
// reactions (+1, heart, joy, ...). It only applies when the administrator
// leaves SignalEmojis empty; custom emoji names can be appended.
const DefaultSignalEmojis = "eyes,white_check_mark,heavy_check_mark,question,grey_question,exclamation,grey_exclamation,warning,x,negative_squared_cross_mark,fire,rotating_light,sos,raised_hand"

const (
	NotificationSettingsPath = "/api/v1/notifications"

	PreferenceKeyPrefix  = "notifications_enabled_"
	PresenceKeyPrefix    = "presence_mode_"
	PresenceModeAlways   = "always"
	PresenceModeAway     = "away"
	MutedUntilKeyPrefix  = "muted_until_"
	EmojiFilterKeyPrefix = "emoji_filter_"
	EmojiFilterAll       = "all"
	EmojiFilterSignal    = "signal"
	// Message preview scopes, shared by the administrator ceiling
	// (MessagePreviewScope plugin setting) and the per-user preference.
	// Rank order matters: off < channels < all; the effective scope is
	// the minimum of the user's choice and the administrator ceiling.
	MessagePreviewKeyPrefix = "message_preview_"
	PreviewScopeOff         = "off"
	PreviewScopeChannels    = "channels"
	PreviewScopeAll         = "all"
	MutedPostKeyPrefix      = "mp_"

	OnboardingKeyPrefix  = "onboarding_v1_"
	OnboardingLastRunKey = "onboarding_last_run"

	MutedPostTTLSeconds  = 7 * 24 * 3600
	OnboardingPageSize   = 100
	AdminReportMaxLength = 12000
)

const (
	minMuteDuration                  = 5 * time.Minute
	maxMuteDuration                  = 7 * 24 * time.Hour
	onboardingSendInterval           = 50 * time.Millisecond
	onboardingPollInterval           = time.Minute
	onboardingRunInterval            = 15 * time.Minute
	maxNotificationSettingsBodyBytes = 1 << 20
)
