package settings

import (
	"fmt"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func (m *Manager) actionURL() string {
	return "/plugins/" + m.deps.PluginID + NotificationSettingsPath
}

func (m *Manager) mutePostAction(text Text, postID string) *model.PostAction {
	return &model.PostAction{
		Id: "mutePost", Type: model.PostActionTypeButton,
		Name: text.MutePostButton, Style: "secondary",
		Integration: &model.PostActionIntegration{
			URL: m.actionURL(), Context: map[string]any{"action": "mute_post", "post_id": postID},
		},
	}
}

func (m *Manager) unmutePostAction(text Text, postID string) *model.PostAction {
	return &model.PostAction{
		Id: "unmutePost", Type: model.PostActionTypeButton,
		Name: text.UnmutePostButton, Style: "primary",
		Integration: &model.PostActionIntegration{
			URL: m.actionURL(), Context: map[string]any{"action": "unmute_post", "post_id": postID},
		},
	}
}

func (m *Manager) settingsActions(text Text, enabled bool, presence string, paused bool, filterMode string, previewScope string, previewNext string) []*model.PostAction {
	enabledButtonName, enabledButtonStyle := text.DisableButton, "danger"
	if !enabled {
		enabledButtonName, enabledButtonStyle = text.EnableButton, "primary"
	}

	pauseName, pauseStyle := text.PauseButton, "secondary"
	pauseContext := map[string]any{"action": "pause", "duration": "2h", "update_control": true}
	if paused {
		pauseName, pauseStyle = text.UnpauseButton, "primary"
		pauseContext = map[string]any{"action": "pause", "clear": true, "update_control": true}
	}

	filterName, filterStyle, filterNext := text.FilterSignalButton, "secondary", EmojiFilterSignal
	if filterMode == EmojiFilterSignal {
		filterName, filterStyle, filterNext = text.FilterAllButton, "primary", EmojiFilterAll
	}
	filterTooltip := text.SignalEmojis
	if filterTooltip == "" {
		filterTooltip = DefaultSignalEmojis
	}
	// Convert text emoji names to actual Unicode emoji for the tooltip.
	// Mattermost renders plain Unicode emoji in tooltips; it does NOT render
	// shortcodes like ":fire:" as images.
	filterTooltip = signalEmojiTooltip(filterTooltip)

	// The preview button shows the current effective scope (matching
	// the status line); clicking it cycles to the next scope
	// (off -> all -> channels). It is highlighted while any preview
	// is active.
	previewName := previewButtonName(text, previewScope)
	previewStyle := "secondary"
	if previewScope != PreviewScopeOff {
		previewStyle = "primary"
	}

	mode := presenceButtonName(text, presence)
	actions := []*model.PostAction{
		{Id: "notificationsToggle", Type: model.PostActionTypeButton, Name: enabledButtonName, Style: enabledButtonStyle,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "enabled", "enabled": !enabled, "update_control": true}}},
		{Id: "presenceToggle", Type: model.PostActionTypeButton, Name: mode.name, Style: mode.style,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "presence_mode", "mode": mode.next, "update_control": true}}},
		{Id: "pauseToggle", Type: model.PostActionTypeButton, Name: pauseName, Style: pauseStyle,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: pauseContext}},
	}
	// The important-only filter button exists only when the administrator
	// allows the feature; otherwise the filter is fully disabled.
	if m.ImportantFilterAllowed() {
		actions = append(actions, &model.PostAction{
			Id: "emojiFilterToggle", Type: model.PostActionTypeButton, Name: filterName, Style: filterStyle, Tooltip: filterTooltip,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "emoji_filter", "mode": filterNext, "update_control": true}},
		})
	}
	actions = append(actions, &model.PostAction{
		Id: "messagePreviewToggle", Type: model.PostActionTypeButton, Name: previewName, Style: previewStyle,
		Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "message_preview", "mode": previewNext, "update_control": true}},
	})
	return actions
}

// signalEmojiTooltip renders known signal emoji names as Unicode emoji
// (Mattermost shows plain text in tooltips; shortcodes are not rendered as
// images). Unknown/custom names are kept as-is, token by token, so a name
// containing e.g. "x" is never mangled by the "x" -> ❌ mapping.
func signalEmojiTooltip(list string) string {
	glyphs := map[string]string{
		"eyes": "👀", "raised_hand": "✋",
		"white_check_mark": "✅", "heavy_check_mark": "✔️",
		"question": "❓", "grey_question": "❔",
		"exclamation": "❗", "grey_exclamation": "❕", "warning": "⚠️",
		"fire": "🔥", "rocket": "🚀", "rotating_light": "🚨", "sos": "🆘",
		"x": "❌", "negative_squared_cross_mark": "❎",
	}
	parts := strings.Split(list, ",")
	for i, part := range parts {
		name := strings.TrimSpace(part)
		if glyph, ok := glyphs[name]; ok {
			parts[i] = glyph
		}
	}
	return strings.Join(parts, ",")
}

// previewButtonName labels the preview toggle with the current
// effective scope so the button never contradicts the status line.
func previewButtonName(text Text, current string) string {
	switch NormalizePreviewScope(current) {
	case PreviewScopeAll:
		return text.PreviewButtonAll
	case PreviewScopeChannels:
		return text.PreviewButtonChannels
	default:
		return text.PreviewButtonOff
	}
}

// PreviewStateLabel renders an effective preview scope for status lines
// and confirmations.
func PreviewStateLabel(text Text, scope string) string {
	switch NormalizePreviewScope(scope) {
	case PreviewScopeAll:
		return text.PreviewStateAll
	case PreviewScopeChannels:
		return text.PreviewStateChannels
	default:
		return text.PreviewStateOff
	}
}

type presenceButtonMode struct {
	name  string
	style string
	next  string
}

func presenceButtonName(text Text, presence string) presenceButtonMode {
	// The two localized button labels are passed through Text as fields below.
	if presence == PresenceModeAway {
		return presenceButtonMode{name: text.PresenceButtonAlways, style: "primary", next: PresenceModeAlways}
	}
	return presenceButtonMode{name: text.PresenceButtonAway, style: "secondary", next: PresenceModeAway}
}

// BuildSettingsPost creates the interactive notification settings card.
func (m *Manager) BuildSettingsPost(userID string) *model.Post {
	text := m.textFor(userID)
	enabled, _ := m.NotificationsEnabled(userID)
	presence, _ := m.PresenceMode(userID)
	filterMode, _ := m.EmojiFilterMode(userID)
	previewScope, _ := m.PreviewScope(userID)
	previewNext, _ := m.NextPreviewScope(userID)
	until, _ := m.MutedUntil(userID)
	paused := !until.IsZero() && time.Now().Before(until)

	message := text.SettingsCardText
	if text.StatusFormat != "" {
		state := text.StateDisabled
		if enabled {
			state = text.StateEnabled
		}
		presenceState := text.PresenceAlwaysState
		if presence == PresenceModeAway {
			presenceState = text.PresenceAwayOnlyState
		}
		filterState := text.FilterAllState
		if filterMode == EmojiFilterSignal {
			filterState = text.FilterSignalState
		}
		message = fmt.Sprintf(text.StatusFormat, state, presenceState, filterState, PreviewStateLabel(text, previewScope)) + "\n\n" + message
	}
	if paused {
		message += "\n\n" + fmt.Sprintf(text.PausedStatusFormat, text.FormatDuration(time.Until(until)))
	}
	if filterMode == EmojiFilterSignal {
		message += "\n\n" + text.FilterSignalSet
	}
	post := &model.Post{ChannelId: "", UserId: m.deps.BotID, Message: message}
	// The card text lives only in Message: repeating it as the attachment
	// Text/Fallback renders it twice in clients that show both.
	model.ParseMessageAttachment(post, []*model.MessageAttachment{{
		Actions: m.settingsActions(text, enabled, presence, paused, filterMode, previewScope, previewNext),
	}})
	return post
}

// settingsOpenAction opens the full settings card from a reaction
// notification. A dedicated button (instead of a one-tap global toggle)
// protects against accidental disabling on mobile clients.
func (m *Manager) settingsOpenAction(text Text) *model.PostAction {
	return &model.PostAction{
		Id: "openSettings", Type: model.PostActionTypeButton,
		Name: text.SettingsButton, Style: "primary",
		Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "open_settings"}},
	}
}

// ReactionNotificationActions creates the settings and mute/unmute buttons
// shown on reaction notifications.
func (m *Manager) ReactionNotificationActions(userID string, sourcePostID string, muted bool) []*model.PostAction {
	text := m.textFor(userID)
	actions := []*model.PostAction{m.settingsOpenAction(text)}
	if sourcePostID == "" {
		return actions
	}
	if muted {
		return append(actions, m.unmutePostAction(text, sourcePostID))
	}
	return append(actions, m.mutePostAction(text, sourcePostID))
}

// UpdatedReactionNotification replaces actions on all attachments of a post.
func (m *Manager) UpdatedReactionNotification(post *model.Post, userID string, sourcePostID string) *model.Post {
	muted := false
	if sourcePostID != "" {
		muted, _ = m.IsPostMuted(userID, sourcePostID)
	}
	actions := m.ReactionNotificationActions(userID, sourcePostID, muted)
	update := post.Clone()
	attachments := post.Attachments()
	updatedAttachments := make([]*model.MessageAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		attachmentCopy := *attachment
		attachmentCopy.Actions = actions
		updatedAttachments = append(updatedAttachments, &attachmentCopy)
	}
	model.ParseMessageAttachment(update, updatedAttachments)
	return update
}
