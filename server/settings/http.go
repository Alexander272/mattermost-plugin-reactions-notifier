package settings

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

// ServeHTTP handles interactive settings button callbacks.
func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != NotificationSettingsPath {
		http.NotFound(w, r)
		return
	}
	m.handleNotificationSettings(w, r)
}

func (m *Manager) handleNotificationSettings(w http.ResponseWriter, r *http.Request) {
	userID := r.Header.Get("Mattermost-User-Id")
	if userID == "" {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxNotificationSettingsBodyBytes)

	var request model.PostActionIntegrationRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if request.UserId != userID || request.PostId == "" || request.ChannelId == "" {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}

	action := ""
	if value, present := request.Context["action"]; present {
		parsed, ok := value.(string)
		if !ok {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
		action = parsed
	}
	sourcePostID := ""
	if value, present := request.Context["post_id"]; present {
		id, ok := value.(string)
		if !ok || id == "" || len(id) > 64 {
			http.Error(w, "invalid post_id", http.StatusBadRequest)
			return
		}
		sourcePostID = id
	}
	updateControl := true
	if value, exists := request.Context["update_control"]; exists {
		var valid bool
		updateControl, valid = value.(bool)
		if !valid {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
	}

	controlPost, appErr := m.deps.API.GetPost(request.PostId)
	if appErr != nil || controlPost == nil || controlPost.UserId != m.deps.BotID || controlPost.ChannelId != request.ChannelId {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}
	directChannel, appErr := m.deps.API.GetDirectChannel(m.deps.BotID, userID)
	if appErr != nil || directChannel == nil || directChannel.Id != request.ChannelId {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}

	text := m.textFor(userID)
	response := &model.PostActionIntegrationResponse{}
	switch action {
	case "", "enabled":
		enabled, ok := request.Context["enabled"].(bool)
		if !ok {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
		if err := m.SetNotificationsEnabled(userID, enabled); err != nil {
			http.Error(w, "failed to save notification settings", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = text.NotificationsDisabled
		if enabled {
			response.EphemeralText = text.NotificationsEnabled
		}
		if updateControl {
			response.Update = m.BuildSettingsPost(userID)
		} else {
			response.Update = m.UpdatedReactionNotification(controlPost, userID, sourcePostID)
		}
	case "presence_mode":
		mode, ok := request.Context["mode"].(string)
		if !ok || (mode != PresenceModeAway && mode != PresenceModeAlways) {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		if err := m.SetPresenceMode(userID, mode); err != nil {
			http.Error(w, "failed to save presence mode", http.StatusInternalServerError)
			return
		}
		if mode == PresenceModeAway {
			response.EphemeralText = text.PresenceAwaySet
		} else {
			response.EphemeralText = text.PresenceAlwaysSet
		}
		if updateControl {
			response.Update = m.BuildSettingsPost(userID)
		}
	case "pause":
		if clear, _ := request.Context["clear"].(bool); clear {
			if err := m.ClearMutedUntil(userID); err != nil {
				http.Error(w, "failed to clear pause", http.StatusInternalServerError)
				return
			}
			response.EphemeralText = text.PauseCleared
		} else {
			durationText, ok := request.Context["duration"].(string)
			duration, err := time.ParseDuration(durationText)
			if !ok || err != nil || !ValidMuteDuration(duration) {
				http.Error(w, "invalid duration", http.StatusBadRequest)
				return
			}
			if err := m.SetMutedUntil(userID, time.Now().Add(duration)); err != nil {
				http.Error(w, "failed to save pause", http.StatusInternalServerError)
				return
			}
			response.EphemeralText = fmt.Sprintf(text.PauseSetFormat, text.FormatDuration(duration))
		}
		if updateControl {
			response.Update = m.BuildSettingsPost(userID)
		}
	case "emoji_filter":
		if !m.ImportantFilterAllowed() {
			// The button is hidden when the feature is disabled; a
			// forged request only refreshes the card without it.
			response.EphemeralText = text.FilterUnavailable
			if updateControl {
				response.Update = m.BuildSettingsPost(userID)
			}
			break
		}
		mode, ok := request.Context["mode"].(string)
		if !ok || (mode != EmojiFilterAll && mode != EmojiFilterSignal) {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		if err := m.SetEmojiFilter(userID, mode); err != nil {
			http.Error(w, "failed to save emoji filter", http.StatusInternalServerError)
			return
		}
		if mode == EmojiFilterSignal {
			response.EphemeralText = text.FilterSignalSet
		} else {
			response.EphemeralText = text.FilterAllSet
		}
		if updateControl {
			response.Update = m.BuildSettingsPost(userID)
		}
	case "message_preview":
		mode, ok := request.Context["mode"].(string)
		if !ok {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		scope := NormalizePreviewScope(mode)
		if mode != scope {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		if err := m.SetPreviewScope(userID, scope); err != nil {
			http.Error(w, "failed to save message preview setting", http.StatusInternalServerError)
			return
		}
		// Report the effective scope: it may be capped by the
		// administrator ceiling below the stored choice.
		effective, _ := m.PreviewScope(userID)
		response.EphemeralText = fmt.Sprintf(text.PreviewSetFormat, PreviewStateLabel(text, effective))
		if updateControl {
			response.Update = m.BuildSettingsPost(userID)
		}
	case "mute_post":
		if sourcePostID == "" {
			http.Error(w, "invalid post_id", http.StatusBadRequest)
			return
		}
		if err := m.SetPostMuted(userID, sourcePostID); err != nil {
			http.Error(w, "failed to mute post", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = text.PostMuted
		response.Update = m.UpdatedReactionNotification(controlPost, userID, sourcePostID)
	case "unmute_post":
		if sourcePostID == "" {
			http.Error(w, "invalid post_id", http.StatusBadRequest)
			return
		}
		if err := m.ClearPostMuted(userID, sourcePostID); err != nil {
			http.Error(w, "failed to unmute post", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = text.PostUnmuted
		response.Update = m.UpdatedReactionNotification(controlPost, userID, sourcePostID)
	case "open_settings":
		// Send the full settings card as a new post in the same DM channel
		// instead of replacing the notification the user clicked on.
		card := m.BuildSettingsPost(userID)
		card.ChannelId = request.ChannelId
		if _, appErr := m.deps.API.CreatePost(card); appErr != nil {
			http.Error(w, "failed to send settings card", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = text.SettingsCardSent
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		m.logError("Failed to encode notification settings response", "error", err.Error())
	}
}
