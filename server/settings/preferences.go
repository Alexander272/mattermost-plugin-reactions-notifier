package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// NotificationsEnabled returns the user's explicit preference, falling back
// to the administrator's default when the user has not made a choice.
func (m *Manager) NotificationsEnabled(userID string) (bool, error) {
	value, appErr := m.deps.API.KVGet(PreferenceKeyPrefix + userID)
	if appErr != nil {
		return false, fmt.Errorf("get notification preference: %w", appErr)
	}
	switch string(value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "":
		return m.defaultEnabled(), nil
	default:
		return false, nil
	}
}

func (m *Manager) SetNotificationsEnabled(userID string, enabled bool) error {
	value := []byte("false")
	if enabled {
		value = []byte("true")
	}
	if appErr := m.deps.API.KVSet(PreferenceKeyPrefix+userID, value); appErr != nil {
		return fmt.Errorf("save notification preference: %w", appErr)
	}
	return nil
}

func (m *Manager) PresenceMode(userID string) (string, error) {
	value, appErr := m.deps.API.KVGet(PresenceKeyPrefix + userID)
	if appErr != nil {
		return PresenceModeAlways, fmt.Errorf("get presence mode: %w", appErr)
	}
	if string(value) == PresenceModeAway {
		return PresenceModeAway, nil
	}
	return PresenceModeAlways, nil
}

func (m *Manager) SetPresenceMode(userID, mode string) error {
	if mode != PresenceModeAway {
		mode = PresenceModeAlways
	}
	if appErr := m.deps.API.KVSet(PresenceKeyPrefix+userID, []byte(mode)); appErr != nil {
		return fmt.Errorf("save presence mode: %w", appErr)
	}
	return nil
}

// PresenceAllows treats presence as a noise filter, not a security gate:
// failures fail open, while DND always suppresses notifications.
func (m *Manager) PresenceAllows(userID string) (bool, error) {
	mode, err := m.PresenceMode(userID)
	if err != nil {
		return true, err
	}
	status, appErr := m.deps.API.GetUserStatus(userID)
	if appErr != nil {
		return true, fmt.Errorf("get user status: %w", appErr)
	}
	if status != nil && status.Status == model.StatusDnd {
		return false, nil
	}
	if mode == PresenceModeAway && status != nil && status.Status == model.StatusOnline {
		return false, nil
	}
	return true, nil
}

func (m *Manager) MutedUntil(userID string) (time.Time, error) {
	value, appErr := m.deps.API.KVGet(MutedUntilKeyPrefix + userID)
	if appErr != nil {
		return time.Time{}, fmt.Errorf("get mute until: %w", appErr)
	}
	millis, err := strconv.ParseInt(string(value), 10, 64)
	if err != nil || millis <= 0 {
		return time.Time{}, nil
	}
	return time.UnixMilli(millis), nil
}

func (m *Manager) SetMutedUntil(userID string, until time.Time) error {
	value := strconv.FormatInt(until.UnixMilli(), 10)
	if appErr := m.deps.API.KVSet(MutedUntilKeyPrefix+userID, []byte(value)); appErr != nil {
		return fmt.Errorf("save mute until: %w", appErr)
	}
	return nil
}

func (m *Manager) ClearMutedUntil(userID string) error {
	return m.SetMutedUntil(userID, time.Time{})
}

// PauseAllows checks the temporary quiet period. Lookup failures fail open.
func (m *Manager) PauseAllows(userID string) (bool, error) {
	until, err := m.MutedUntil(userID)
	if err != nil {
		return true, err
	}
	if until.IsZero() {
		return true, nil
	}
	return !time.Now().Before(until), nil
}

func ValidMuteDuration(d time.Duration) bool {
	return d >= minMuteDuration && d <= maxMuteDuration
}

func (m *Manager) EmojiFilterMode(userID string) (string, error) {
	// When the administrator disables the feature, every stored choice
	// is ignored and the effective mode is "all"; re-enabling the
	// setting makes the stored choice apply again.
	if !m.ImportantFilterAllowed() {
		return EmojiFilterAll, nil
	}
	value, appErr := m.deps.API.KVGet(EmojiFilterKeyPrefix + userID)
	if appErr != nil {
		return EmojiFilterAll, fmt.Errorf("get emoji filter: %w", appErr)
	}
	if string(value) == EmojiFilterSignal {
		return EmojiFilterSignal, nil
	}
	return EmojiFilterAll, nil
}

func (m *Manager) SetEmojiFilter(userID, mode string) error {
	if mode != EmojiFilterSignal {
		mode = EmojiFilterAll
	}
	if appErr := m.deps.API.KVSet(EmojiFilterKeyPrefix+userID, []byte(mode)); appErr != nil {
		return fmt.Errorf("save emoji filter: %w", appErr)
	}
	return nil
}

func (m *Manager) signalEmojiSet() map[string]bool {
	list := ""
	if m.deps.SignalEmojis != nil {
		list = m.deps.SignalEmojis()
	}
	if strings.TrimSpace(list) == "" {
		list = DefaultSignalEmojis
	}
	set := make(map[string]bool)
	for _, name := range strings.Split(list, ",") {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			set[name] = true
		}
	}
	return set
}

// EmojiAllowed applies the user's emoji filter. In "all" mode every reaction
// passes; in "signal" mode only administrator-listed signal emoji pass.
func (m *Manager) EmojiAllowed(userID, emojiName string) (bool, error) {
	mode, err := m.EmojiFilterMode(userID)
	if err != nil || mode != EmojiFilterSignal {
		return true, err
	}
	return m.signalEmojiSet()[strings.ToLower(emojiName)], nil
}

// NormalizePreviewScope maps a raw scope value (administrator setting or
// stored user preference) to a canonical one; unknown values mean "off".
func NormalizePreviewScope(scope string) string {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case PreviewScopeChannels, "channel":
		return PreviewScopeChannels
	case PreviewScopeAll, "everywhere", "personal":
		return PreviewScopeAll
	default:
		return PreviewScopeOff
	}
}

func previewScopeRank(scope string) int {
	switch NormalizePreviewScope(scope) {
	case PreviewScopeAll:
		return 2
	case PreviewScopeChannels:
		return 1
	default:
		return 0
	}
}

func minPreviewScope(a, b string) string {
	if previewScopeRank(a) <= previewScopeRank(b) {
		return NormalizePreviewScope(a)
	}
	return NormalizePreviewScope(b)
}

// previewCeiling returns the administrator-set maximum preview scope.
// A nil callback (tests, partial wiring) means preview is fully off.
func (m *Manager) previewCeiling() string {
	if m.deps.MessagePreviewCeiling == nil {
		return PreviewScopeOff
	}
	return NormalizePreviewScope(m.deps.MessagePreviewCeiling())
}

// PreviewScope returns the user's effective message preview scope: the
// stored preference capped by the administrator ceiling. Users who never
// chose inherit the ceiling. KV failures fail closed (off) because the
// preview discloses message text.
func (m *Manager) PreviewScope(userID string) (string, error) {
	ceiling := m.previewCeiling()
	value, appErr := m.deps.API.KVGet(MessagePreviewKeyPrefix + userID)
	if appErr != nil {
		return PreviewScopeOff, fmt.Errorf("get message preview preference: %w", appErr)
	}
	stored := strings.TrimSpace(string(value))
	if stored == "" {
		stored = ceiling
	}
	return minPreviewScope(stored, ceiling), nil
}

func (m *Manager) SetPreviewScope(userID, scope string) error {
	if appErr := m.deps.API.KVSet(MessagePreviewKeyPrefix+userID, []byte(NormalizePreviewScope(scope))); appErr != nil {
		return fmt.Errorf("save message preview preference: %w", appErr)
	}
	return nil
}

// nextPreviewScope advances through the button cycle
// off -> all -> channels -> off, skipping scopes above the ceiling.
func nextPreviewScope(current, ceiling string) string {
	ceiling = NormalizePreviewScope(ceiling)
	cycle := []string{PreviewScopeOff, PreviewScopeAll, PreviewScopeChannels}
	index := 0
	for i, scope := range cycle {
		if scope == NormalizePreviewScope(current) {
			index = i
		}
	}
	for step := 1; step <= len(cycle); step++ {
		candidate := cycle[(index+step)%len(cycle)]
		if previewScopeRank(candidate) <= previewScopeRank(ceiling) {
			return candidate
		}
	}
	return PreviewScopeOff
}

// NextPreviewScope returns the scope the preview button should store when
// pressed, based on the user's current effective scope.
func (m *Manager) NextPreviewScope(userID string) (string, error) {
	current, err := m.PreviewScope(userID)
	if err != nil {
		return PreviewScopeOff, err
	}
	return nextPreviewScope(current, m.previewCeiling()), nil
}

func hashedKVKey(prefix, parts string) string {
	sum := sha256.Sum256([]byte(parts))
	return prefix + hex.EncodeToString(sum[:])[:32]
}
