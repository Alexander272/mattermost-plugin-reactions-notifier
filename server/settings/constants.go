package settings

import "time"

const DefaultSignalEmojis = "eyes,white_check_mark,heavy_check_mark,question,exclamation,fire,rocket"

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
	MutedPostKeyPrefix   = "mp_"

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
