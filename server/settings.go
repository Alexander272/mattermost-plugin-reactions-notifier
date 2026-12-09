package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi/cluster"
)

const (
	notificationSettingsPath         = "/api/v1/notifications"
	preferenceKeyPrefix              = "notifications_enabled_"
	presenceKeyPrefix                = "presence_mode_"
	presenceModeAlways               = "always"
	presenceModeAway                 = "away"
	onboardingKeyPrefix              = "onboarding_v1_"
	onboardingLastRunKey             = "onboarding_last_run"
	onboardingPageSize               = 100
	onboardingSendInterval           = 50 * time.Millisecond
	onboardingPollInterval           = time.Minute
	onboardingRunInterval            = 15 * time.Minute
	adminReportMaxLength             = 12000
	maxNotificationSettingsBodyBytes = 1 << 20
)

type cancellableMutex interface {
	LockWithContext(ctx context.Context) error
	Unlock()
}

type backgroundJob struct {
	done chan struct{}
}

func (j *backgroundJob) Close() error {
	<-j.done
	return nil
}

func (p *Plugin) startOnboardingReconciler(ctx context.Context) (scheduledJob, error) {
	mutex, err := cluster.NewMutex(p.API, "onboard_users")
	if err != nil {
		return nil, fmt.Errorf("create onboarding mutex: %w", err)
	}
	job := &backgroundJob{done: make(chan struct{})}
	go func() {
		defer close(job.done)
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if err := p.reconcileExistingUsers(ctx, mutex); err != nil && !errors.Is(err, context.Canceled) && p.API != nil {
				p.API.LogError("Failed to onboard existing users", "error", err.Error())
			}
			timer.Reset(onboardingPollInterval)
		}
	}()
	return job, nil
}

func (p *Plugin) reconcileExistingUsers(ctx context.Context, mutex cancellableMutex) error {
	// Onboarding is opt-in for administrators: while disabled, do nothing
	// and do not stamp the last-run marker, so enabling the setting takes
	// effect on the next poll instead of up to one run interval later.
	if !p.getPluginSettings().SendOnboarding {
		return nil
	}
	if err := mutex.LockWithContext(ctx); err != nil {
		return err
	}
	defer mutex.Unlock()

	lastRunValue, appErr := p.api.KVGet(onboardingLastRunKey)
	if appErr != nil {
		return fmt.Errorf("get onboarding last run: %w", appErr)
	}
	if lastRun, err := strconv.ParseInt(string(lastRunValue), 10, 64); err == nil && time.Since(time.UnixMilli(lastRun)) < onboardingRunInterval {
		return nil
	}
	if err := p.onboardExistingUsers(ctx); err != nil {
		return err
	}
	if appErr := p.api.KVSet(onboardingLastRunKey, []byte(strconv.FormatInt(time.Now().UnixMilli(), 10))); appErr != nil {
		return fmt.Errorf("save onboarding last run: %w", appErr)
	}
	return nil
}

func (p *Plugin) ServeHTTP(_ *plugin.Context, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != notificationSettingsPath {
		http.NotFound(w, r)
		return
	}

	p.handleNotificationSettings(w, r)
}

func (p *Plugin) handleNotificationSettings(w http.ResponseWriter, r *http.Request) {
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
	if a, present := request.Context["action"]; present {
		s, ok := a.(string)
		if !ok {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
		action = s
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

	controlPost, appErr := p.api.GetPost(request.PostId)
	if appErr != nil || controlPost == nil || controlPost.UserId != p.botID || controlPost.ChannelId != request.ChannelId {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}

	directChannel, appErr := p.api.GetDirectChannel(p.botID, userID)
	if appErr != nil || directChannel == nil || directChannel.Id != request.ChannelId {
		http.Error(w, "not authorized", http.StatusUnauthorized)
		return
	}

	messages := currentMessages()
	response := &model.PostActionIntegrationResponse{}

	switch action {
	case "", "enabled":
		enabled, ok := request.Context["enabled"].(bool)
		if !ok {
			http.Error(w, "invalid action", http.StatusBadRequest)
			return
		}
		if err := p.setNotificationsEnabled(userID, enabled); err != nil {
			http.Error(w, "failed to save notification settings", http.StatusInternalServerError)
			return
		}
		status := messages.notificationsDisabled
		if enabled {
			status = messages.notificationsEnabled
		}
		response.EphemeralText = status
		if updateControl {
			response.Update = p.buildSettingsPost(userID)
		} else {
			response.Update = p.updatedReactionNotification(controlPost, enabled)
		}
	case "presence_mode":
		mode, ok := request.Context["mode"].(string)
		if !ok || (mode != presenceModeAway && mode != presenceModeAlways) {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		if err := p.setPresenceMode(userID, mode); err != nil {
			http.Error(w, "failed to save presence mode", http.StatusInternalServerError)
			return
		}
		if mode == presenceModeAway {
			response.EphemeralText = messages.presenceAwaySet
		} else {
			response.EphemeralText = messages.presenceAlwaysSet
		}
		if updateControl {
			response.Update = p.buildSettingsPost(userID)
		}
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil && p.API != nil {
		p.API.LogError("Failed to encode notification settings response", "error", err.Error())
	}
}

func (p *Plugin) notificationsEnabled(userID string) (bool, error) {
	value, appErr := p.api.KVGet(preferenceKeyPrefix + userID)
	if appErr != nil {
		return false, fmt.Errorf("get notification preference: %w", appErr)
	}
	// No explicit user choice stored yet: fall back to the administrator's
	// DefaultEnabled setting. An explicit "false" always wins over it.
	switch string(value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "":
		return p.getPluginSettings().DefaultEnabled, nil
	default:
		return false, nil
	}
}

func (p *Plugin) presenceMode(userID string) (string, error) {
	value, appErr := p.api.KVGet(presenceKeyPrefix + userID)
	if appErr != nil {
		return presenceModeAlways, fmt.Errorf("get presence mode: %w", appErr)
	}
	if string(value) == presenceModeAway {
		return presenceModeAway, nil
	}
	return presenceModeAlways, nil
}

func (p *Plugin) setPresenceMode(userID, mode string) error {
	if mode != presenceModeAway {
		mode = presenceModeAlways
	}
	if appErr := p.api.KVSet(presenceKeyPrefix+userID, []byte(mode)); appErr != nil {
		return fmt.Errorf("save presence mode: %w", appErr)
	}
	return nil
}

// presenceAllows reports whether a notification may be sent given the
// author's presence mode. In "away" mode notifications are suppressed
// while the author is online. A status lookup failure fails open
// (notification is sent): presence is a noise filter, not a security gate.
func (p *Plugin) presenceAllows(userID string) (bool, error) {
	mode, err := p.presenceMode(userID)
	if err != nil {
		return true, err
	}
	if mode != presenceModeAway {
		return true, nil
	}
	status, appErr := p.api.GetUserStatus(userID)
	if appErr != nil {
		return true, fmt.Errorf("get user status: %w", appErr)
	}
	if status != nil && status.Status == model.StatusOnline {
		return false, nil
	}
	return true, nil
}

// sendEnabledUsersReport posts the enabled-users list to channelID,
// including the localized error message on failure.
func (p *Plugin) sendEnabledUsersReport(channelID string) error {
	usernames, err := p.enabledUsernames()
	if err != nil {
		if _, appErr := p.api.CreatePost(&model.Post{
			ChannelId: channelID,
			UserId:    p.botID,
			Message:   currentMessages().adminStatsError,
		}); appErr != nil && p.API != nil {
			p.API.LogError("Failed to send notification statistics error", "error", appErr.Error())
		}
		return err
	}
	for _, message := range enabledUsersReport(usernames) {
		if _, appErr := p.api.CreatePost(&model.Post{ChannelId: channelID, UserId: p.botID, Message: message}); appErr != nil {
			return fmt.Errorf("send notification statistics: %w", appErr)
		}
	}
	return nil
}

func (p *Plugin) setNotificationsEnabled(userID string, enabled bool) error {
	value := []byte("false")
	if enabled {
		value = []byte("true")
	}
	if appErr := p.api.KVSet(preferenceKeyPrefix+userID, value); appErr != nil {
		return fmt.Errorf("save notification preference: %w", appErr)
	}
	return nil
}

func (p *Plugin) enabledUsernames() ([]string, error) {
	var usernames []string
	for page := 0; ; page++ {
		users, appErr := p.api.GetUsers(&model.UserGetOptions{
			Page:    page,
			PerPage: onboardingPageSize,
			Active:  true,
		})
		if appErr != nil {
			return nil, fmt.Errorf("get active users page %d: %w", page, appErr)
		}
		for _, user := range users {
			if !shouldOnboard(user) || user.Username == "" {
				continue
			}
			enabled, err := p.notificationsEnabled(user.Id)
			if err != nil {
				return nil, fmt.Errorf("get notification preference for user %s: %w", user.Id, err)
			}
			if enabled {
				usernames = append(usernames, user.Username)
			}
		}
		if len(users) < onboardingPageSize {
			break
		}
	}
	sort.Strings(usernames)
	return usernames, nil
}

func enabledUsersReport(usernames []string) []string {
	catalog := currentMessages()
	header := catalog.enabledUsersHeader(len(usernames))
	if len(usernames) == 0 {
		return []string{header + "\n\n" + catalog.adminEmptyList}
	}

	reports := make([]string, 0, 1)
	current := header
	for _, username := range usernames {
		line := "\n`" + strings.ReplaceAll(username, "`", "") + "`"
		if len(current)+len(line) > adminReportMaxLength {
			reports = append(reports, current)
			current = catalog.adminContinue
		}
		current += line
	}
	return append(reports, current)
}

func (p *Plugin) onboardExistingUsers(ctx context.Context) error {
	ticker := time.NewTicker(onboardingSendInterval)
	defer ticker.Stop()
	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		users, appErr := p.api.GetUsers(&model.UserGetOptions{
			Page:    page,
			PerPage: onboardingPageSize,
			Active:  true,
		})
		if appErr != nil {
			return fmt.Errorf("get active users page %d: %w", page, appErr)
		}
		for _, user := range users {
			if !shouldOnboard(user) {
				continue
			}
			marker, appErr := p.api.KVGet(onboardingKeyPrefix + user.Id)
			if appErr != nil {
				if p.API != nil {
					p.API.LogError("Failed to check onboarding marker", "user_id", user.Id, "error", appErr.Error())
				}
				continue
			}
			if len(marker) != 0 {
				continue
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
			if err := p.sendOnboarding(user); err != nil && p.API != nil {
				p.API.LogError("Failed to send onboarding message", "user_id", user.Id, "error", err.Error())
			}
		}
		if len(users) < onboardingPageSize {
			return nil
		}
	}
}

func shouldOnboard(user *model.User) bool {
	return user != nil && user.Id != "" && user.DeleteAt == 0 && !user.IsBot && !user.IsRemote()
}

func (p *Plugin) sendOnboarding(user *model.User) error {
	// Covers UserHasBeenCreated and direct onboardExistingUsers calls:
	// without the administrator setting, no onboarding card is claimed
	// or sent (and no marker is written, so a later opt-in still works).
	if !p.getPluginSettings().SendOnboarding {
		return nil
	}
	if !shouldOnboard(user) {
		return errors.New("onboarding user has no id")
	}

	markerKey := onboardingKeyPrefix + user.Id
	lease := []byte("sending_" + model.NewId())
	claimed, appErr := p.api.KVSetWithOptions(markerKey, lease, model.PluginKVSetOptions{
		Atomic:          true,
		OldValue:        nil,
		ExpireInSeconds: 300,
	})
	if appErr != nil {
		return fmt.Errorf("claim onboarding marker: %w", appErr)
	}
	if !claimed {
		return nil
	}
	sent := false
	defer func() {
		if !sent {
			_, _ = p.api.KVCompareAndDelete(markerKey, lease)
		}
	}()

	if _, err := p.notificationsEnabled(user.Id); err != nil {
		return err
	}
	directChannel, appErr := p.api.GetDirectChannel(p.botID, user.Id)
	if appErr != nil {
		return fmt.Errorf("get onboarding direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return errors.New("onboarding direct channel has no id")
	}

	onboardingPost := p.buildSettingsPost(user.Id)
	onboardingPost.ChannelId = directChannel.Id
	if _, appErr = p.api.CreatePost(onboardingPost); appErr != nil {
		return fmt.Errorf("create onboarding post: %w", appErr)
	}
	stored, appErr := p.api.KVCompareAndSet(markerKey, lease, []byte("sent"))
	if appErr != nil {
		return fmt.Errorf("save onboarding marker: %w", appErr)
	}
	if !stored {
		return errors.New("onboarding marker changed while sending")
	}
	sent = true
	return nil
}

func (p *Plugin) notificationAction(enabled, updateControl bool) *model.PostAction {
	messages := currentMessages()
	buttonName := messages.disableButton
	buttonStyle := "danger"
	if enabled {
		buttonName = messages.enableButton
		buttonStyle = "primary"
	}
	return &model.PostAction{
		Id:    "notificationsToggle",
		Type:  model.PostActionTypeButton,
		Name:  buttonName,
		Style: buttonStyle,
		Integration: &model.PostActionIntegration{
			URL: "/plugins/" + pluginID + notificationSettingsPath,
			Context: map[string]any{
				"action":         "enabled",
				"enabled":        enabled,
				"update_control": updateControl,
			},
		},
	}
}

// settingsActions returns both buttons of the settings card:
//
//   - toggle notifications on/off,
//   - toggle presence mode between "always" and "away only".
func (p *Plugin) settingsActions(enabled bool, presence string) []*model.PostAction {
	messages := currentMessages()

	// enabled is the current state; the button offers the opposite action.
	enabledButtonName := messages.disableButton
	enabledButtonStyle := "danger"
	if !enabled {
		enabledButtonName = messages.enableButton
		enabledButtonStyle = "primary"
	}

	mode := presenceButtonName(messages, presence)

	return []*model.PostAction{
		{
			Id:    "notificationsToggle",
			Type:  model.PostActionTypeButton,
			Name:  enabledButtonName,
			Style: enabledButtonStyle,
			Integration: &model.PostActionIntegration{
				URL: "/plugins/" + pluginID + notificationSettingsPath,
				Context: map[string]any{
					"action":         "enabled",
					"enabled":        !enabled,
					"update_control": true,
				},
			},
		},
		{
			Id:    "presenceToggle",
			Type:  model.PostActionTypeButton,
			Name:  mode.name,
			Style: mode.style,
			Integration: &model.PostActionIntegration{
				URL: "/plugins/" + pluginID + notificationSettingsPath,
				Context: map[string]any{
					"action":         "presence_mode",
					"mode":           mode.next,
					"update_control": true,
				},
			},
		},
	}
}

type presenceButtonMode struct {
	name  string
	style string
	next  string
}

func presenceButtonName(messages messages, presence string) presenceButtonMode {
	if presence == presenceModeAway {
		return presenceButtonMode{name: messages.presenceButtonAlways, style: "primary", next: presenceModeAlways}
	}
	return presenceButtonMode{name: messages.presenceButtonAway, style: "secondary", next: presenceModeAway}
}

// buildSettingsPost creates (and returns) the full interactive settings card
// for a user: current notification state, presence mode, and buttons to
// change both at once.
func (p *Plugin) buildSettingsPost(userID string) *model.Post {
	messages := currentMessages()
	enabled, _ := p.notificationsEnabled(userID)
	presence, _ := p.presenceMode(userID)

	message := messages.settingsCardText

	post := &model.Post{
		ChannelId: "",
		UserId:    p.botID,
		Message:   message,
	}
	model.ParseMessageAttachment(post, []*model.MessageAttachment{{
		Fallback: message,
		Text:     message,
		Actions:  p.settingsActions(enabled, presence),
	}})
	return post
}

func (p *Plugin) updatedReactionNotification(post *model.Post, enabled bool) *model.Post {
	update := post.Clone()
	attachments := post.Attachments()
	updatedAttachments := make([]*model.MessageAttachment, 0, len(attachments))
	for _, attachment := range attachments {
		attachmentCopy := *attachment
		attachmentCopy.Actions = []*model.PostAction{p.notificationAction(!enabled, false)}
		updatedAttachments = append(updatedAttachments, &attachmentCopy)
	}
	model.ParseMessageAttachment(update, updatedAttachments)
	return update
}
