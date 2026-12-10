package settings

import (
	"fmt"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func (m *Manager) actionURL() string {
	return "/plugins/" + m.deps.PluginID + NotificationSettingsPath
}

func (m *Manager) notificationAction(text Text, enabled, updateControl bool, postID string) *model.PostAction {
	buttonName, buttonStyle := text.DisableButton, "danger"
	if enabled {
		buttonName, buttonStyle = text.EnableButton, "primary"
	}
	context := map[string]any{"action": "enabled", "enabled": enabled, "update_control": updateControl}
	if postID != "" {
		context["post_id"] = postID
	}
	return &model.PostAction{
		Id: "notificationsToggle", Type: model.PostActionTypeButton,
		Name: buttonName, Style: buttonStyle,
		Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: context},
	}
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

func (m *Manager) settingsActions(text Text, enabled bool, presence string, paused bool, filterMode string) []*model.PostAction {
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

	mode := presenceButtonName(text, presence)
	return []*model.PostAction{
		{Id: "notificationsToggle", Type: model.PostActionTypeButton, Name: enabledButtonName, Style: enabledButtonStyle,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "enabled", "enabled": !enabled, "update_control": true}}},
		{Id: "presenceToggle", Type: model.PostActionTypeButton, Name: mode.name, Style: mode.style,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "presence_mode", "mode": mode.next, "update_control": true}}},
		{Id: "pauseToggle", Type: model.PostActionTypeButton, Name: pauseName, Style: pauseStyle,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: pauseContext}},
		{Id: "emojiFilterToggle", Type: model.PostActionTypeButton, Name: filterName, Style: filterStyle,
			Integration: &model.PostActionIntegration{URL: m.actionURL(), Context: map[string]any{"action": "emoji_filter", "mode": filterNext, "update_control": true}}},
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
		message = fmt.Sprintf(text.StatusFormat, state, presenceState, filterState) + "\n\n" + message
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
		Actions: m.settingsActions(text, enabled, presence, paused, filterMode),
	}})
	return post
}

// ReactionNotificationActions creates the enable/disable and mute/unmute buttons.
func (m *Manager) ReactionNotificationActions(userID string, currentEnabled bool, sourcePostID string, muted bool) []*model.PostAction {
	text := m.textFor(userID)
	actions := []*model.PostAction{m.notificationAction(text, !currentEnabled, false, sourcePostID)}
	if sourcePostID == "" {
		return actions
	}
	if muted {
		return append(actions, m.unmutePostAction(text, sourcePostID))
	}
	return append(actions, m.mutePostAction(text, sourcePostID))
}

// UpdatedReactionNotification replaces actions on all attachments of a post.
func (m *Manager) UpdatedReactionNotification(post *model.Post, userID string, enabled bool, sourcePostID string) *model.Post {
	muted := false
	if sourcePostID != "" {
		muted, _ = m.IsPostMuted(userID, sourcePostID)
	}
	actions := m.ReactionNotificationActions(userID, enabled, sourcePostID, muted)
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
