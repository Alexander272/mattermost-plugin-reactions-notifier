package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	mutedUntilKeyPrefix              = "muted_until_"
	emojiFilterKeyPrefix             = "emoji_filter_"
	emojiFilterAll                   = "all"
	emojiFilterSignal                = "signal"
	mutedPostKeyPrefix               = "mp_"
	mutedPostTTLSeconds              = 7 * 24 * 3600
	minMuteDuration                  = 5 * time.Minute
	maxMuteDuration                  = 7 * 24 * time.Hour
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
	sourcePostID := ""
	if v, present := request.Context["post_id"]; present {
		id, ok := v.(string)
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
			response.Update = p.updatedReactionNotification(controlPost, userID, enabled, sourcePostID)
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
	case "pause":
		if clear, _ := request.Context["clear"].(bool); clear {
			if err := p.clearMutedUntil(userID); err != nil {
				http.Error(w, "failed to clear pause", http.StatusInternalServerError)
				return
			}
			response.EphemeralText = messages.pauseCleared
		} else {
			durationText, ok := request.Context["duration"].(string)
			duration, err := time.ParseDuration(durationText)
			if !ok || err != nil || !validMuteDuration(duration) {
				http.Error(w, "invalid duration", http.StatusBadRequest)
				return
			}
			if err := p.setMutedUntil(userID, time.Now().Add(duration)); err != nil {
				http.Error(w, "failed to save pause", http.StatusInternalServerError)
				return
			}
			response.EphemeralText = fmt.Sprintf(messages.pauseSetFormat, messages.formatDuration(duration))
		}
		if updateControl {
			response.Update = p.buildSettingsPost(userID)
		}
	case "emoji_filter":
		mode, ok := request.Context["mode"].(string)
		if !ok || (mode != emojiFilterAll && mode != emojiFilterSignal) {
			http.Error(w, "invalid mode", http.StatusBadRequest)
			return
		}
		if err := p.setEmojiFilter(userID, mode); err != nil {
			http.Error(w, "failed to save emoji filter", http.StatusInternalServerError)
			return
		}
		if mode == emojiFilterSignal {
			response.EphemeralText = messages.filterSignalSet
		} else {
			response.EphemeralText = messages.filterAllSet
		}
		if updateControl {
			response.Update = p.buildSettingsPost(userID)
		}
	case "mute_post":
		if sourcePostID == "" {
			http.Error(w, "invalid post_id", http.StatusBadRequest)
			return
		}
		if err := p.setPostMuted(userID, sourcePostID); err != nil {
			http.Error(w, "failed to mute post", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = messages.postMuted
		currentlyEnabled, _ := p.notificationsEnabled(userID)
		response.Update = p.updatedReactionNotification(controlPost, userID, currentlyEnabled, sourcePostID)
	case "unmute_post":
		if sourcePostID == "" {
			http.Error(w, "invalid post_id", http.StatusBadRequest)
			return
		}
		if err := p.clearPostMuted(userID, sourcePostID); err != nil {
			http.Error(w, "failed to unmute post", http.StatusInternalServerError)
			return
		}
		response.EphemeralText = messages.postUnmuted
		currentlyEnabled, _ := p.notificationsEnabled(userID)
		response.Update = p.updatedReactionNotification(controlPost, userID, currentlyEnabled, sourcePostID)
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
// author's status. Do-not-disturb suppresses in every mode: it is an
// explicit request for absolute quiet. In "away" mode notifications are
// additionally suppressed while the author is online. A status lookup
// failure fails open (notification is sent): presence is a noise
// filter, not a security gate.
func (p *Plugin) presenceAllows(userID string) (bool, error) {
	mode, err := p.presenceMode(userID)
	if err != nil {
		return true, err
	}
	status, appErr := p.api.GetUserStatus(userID)
	if appErr != nil {
		return true, fmt.Errorf("get user status: %w", appErr)
	}
	if status != nil && status.Status == model.StatusDnd {
		return false, nil
	}
	if mode == presenceModeAway && status != nil && status.Status == model.StatusOnline {
		return false, nil
	}
	return true, nil
}

// threadAllows reports whether the author still follows the source
// post's thread. The plugin API has no per-user thread membership
// lookup (GetThreadMembershipForUser is not exposed to plugins), so
// this uses GetThreadFollowers: a non-empty follower list not
// containing the author means they explicitly unfollowed. An empty
// list (no memberships maintained, e.g. collapsed threads disabled
// or older server without the API) and lookup errors fail open.
func (p *Plugin) threadAllows(authorID string, sourcePost *model.Post) (bool, error) {
	if sourcePost == nil {
		return true, nil
	}
	if api := p.effectiveAPI(); api != nil {
		if config := api.GetConfig(); config != nil && config.ServiceSettings.CollapsedThreads != nil &&
			*config.ServiceSettings.CollapsedThreads == model.CollapsedThreadsDisabled {
			return true, nil
		}
	}
	threadID := sourcePost.RootId
	if threadID == "" {
		threadID = sourcePost.Id
	}
	if threadID == "" {
		return true, nil
	}
	followers, appErr := p.api.GetThreadFollowers(threadID)
	if appErr != nil {
		return true, fmt.Errorf("get thread followers: %w", appErr)
	}
	if len(followers) == 0 {
		return true, nil
	}
	for _, followerID := range followers {
		if followerID == authorID {
			return true, nil
		}
	}
	return false, nil
}

// hashedKVKey derives a short, fixed-length KV key from arbitrary parts.
// Mattermost IDs plus emoji names easily exceed conservative KV key
// length limits (50 runes on some versions), so composite keys are
// stored as prefix + truncated SHA-256 hex (32 chars).
func hashedKVKey(prefix, parts string) string {
	sum := sha256.Sum256([]byte(parts))
	return prefix + hex.EncodeToString(sum[:])[:32]
}

func validMuteDuration(d time.Duration) bool {
	return d >= minMuteDuration && d <= maxMuteDuration
}

func (p *Plugin) mutedUntil(userID string) (time.Time, error) {
	value, appErr := p.api.KVGet(mutedUntilKeyPrefix + userID)
	if appErr != nil {
		return time.Time{}, fmt.Errorf("get mute until: %w", appErr)
	}
	millis, err := strconv.ParseInt(string(value), 10, 64)
	if err != nil || millis <= 0 {
		return time.Time{}, nil
	}
	return time.UnixMilli(millis), nil
}

func (p *Plugin) setMutedUntil(userID string, until time.Time) error {
	if appErr := p.api.KVSet(mutedUntilKeyPrefix+userID, []byte(strconv.FormatInt(until.UnixMilli(), 10))); appErr != nil {
		return fmt.Errorf("save mute until: %w", appErr)
	}
	return nil
}

func (p *Plugin) clearMutedUntil(userID string) error {
	return p.setMutedUntil(userID, time.Time{})
}

// pauseAllows reports whether notifications may be sent given a temporary
// user pause ("quiet hours"). A lookup failure fails open, like presence.
func (p *Plugin) pauseAllows(userID string) (bool, error) {
	until, err := p.mutedUntil(userID)
	if err != nil {
		return true, err
	}
	if until.IsZero() {
		return true, nil
	}
	return !time.Now().Before(until), nil
}

func (p *Plugin) emojiFilterMode(userID string) (string, error) {
	value, appErr := p.api.KVGet(emojiFilterKeyPrefix + userID)
	if appErr != nil {
		return emojiFilterAll, fmt.Errorf("get emoji filter: %w", appErr)
	}
	if string(value) == emojiFilterSignal {
		return emojiFilterSignal, nil
	}
	return emojiFilterAll, nil
}

func (p *Plugin) setEmojiFilter(userID, mode string) error {
	if mode != emojiFilterSignal {
		mode = emojiFilterAll
	}
	if appErr := p.api.KVSet(emojiFilterKeyPrefix+userID, []byte(mode)); appErr != nil {
		return fmt.Errorf("save emoji filter: %w", appErr)
	}
	return nil
}

func (p *Plugin) signalEmojiSet() map[string]bool {
	list := p.getPluginSettings().SignalEmojis
	if strings.TrimSpace(list) == "" {
		list = defaultSignalEmojis
	}
	set := make(map[string]bool)
	for _, name := range strings.Split(list, ",") {
		if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
			set[name] = true
		}
	}
	return set
}

// emojiAllowed applies the user's emoji filter. In "all" mode every
// reaction passes; in "signal" mode only administrator-listed signal
// emoji pass.
func (p *Plugin) emojiAllowed(userID, emojiName string) (bool, error) {
	mode, err := p.emojiFilterMode(userID)
	if err != nil || mode != emojiFilterSignal {
		return true, err
	}
	return p.signalEmojiSet()[strings.ToLower(emojiName)], nil
}

func mutedPostKey(userID, postID string) string {
	return hashedKVKey(mutedPostKeyPrefix, userID+"\x00"+postID)
}

func (p *Plugin) isPostMuted(userID, postID string) (bool, error) {
	if postID == "" {
		return false, nil
	}
	value, appErr := p.api.KVGet(mutedPostKey(userID, postID))
	if appErr != nil {
		return false, fmt.Errorf("get muted post: %w", appErr)
	}
	return len(value) > 0, nil
}

func (p *Plugin) setPostMuted(userID, postID string) error {
	_, appErr := p.api.KVSetWithOptions(mutedPostKey(userID, postID), []byte("1"), model.PluginKVSetOptions{
		ExpireInSeconds: mutedPostTTLSeconds,
	})
	if appErr != nil {
		return fmt.Errorf("save muted post: %w", appErr)
	}
	return nil
}

func (p *Plugin) clearPostMuted(userID, postID string) error {
	key := mutedPostKey(userID, postID)
	value, appErr := p.api.KVGet(key)
	if appErr != nil {
		return fmt.Errorf("get muted post: %w", appErr)
	}
	if len(value) == 0 {
		return nil
	}
	if _, appErr := p.api.KVCompareAndDelete(key, value); appErr != nil {
		return fmt.Errorf("clear muted post: %w", appErr)
	}
	return nil
}

// channelAllowsNotifications reports whether the author still wants
// notifications for the source channel: a muted channel
// (mark_unread=mention) or an explicit desktop/push "none" for that
// channel suppresses reaction notifications from it, mirroring the
// user's own channel notification settings. "mention" desktop/push
// levels still allow: a reaction on your own post is a personal ping.
//
// mark_unread is ignored for direct channels, whose members must not be
// treated as muted by default.
//
// A membership lookup error fails closed: the author may have been
// removed from the channel during the aggregation window, and a post
// from a channel without access must not be notified about.
func (p *Plugin) channelAllowsNotifications(userID, channelID string, channelType model.ChannelType) (bool, error) {
	if channelID == "" {
		return true, nil
	}
	member, appErr := p.api.GetChannelMember(channelID, userID)
	if appErr != nil {
		return false, fmt.Errorf("get channel member: %w", appErr)
	}
	if member == nil {
		return false, nil
	}
	props := member.NotifyProps
	if props[model.PushNotifyProp] == model.ChannelNotifyNone || props[model.DesktopNotifyProp] == model.ChannelNotifyNone {
		return false, nil
	}
	if channelType != model.ChannelTypeDirect && props[model.MarkUnreadNotifyProp] == model.ChannelMarkUnreadMention {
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

func (p *Plugin) notificationAction(enabled, updateControl bool, postID string) *model.PostAction {
	messages := currentMessages()
	buttonName := messages.disableButton
	buttonStyle := "danger"
	if enabled {
		buttonName = messages.enableButton
		buttonStyle = "primary"
	}
	context := map[string]any{
		"action":         "enabled",
		"enabled":        enabled,
		"update_control": updateControl,
	}
	if postID != "" {
		context["post_id"] = postID
	}
	return &model.PostAction{
		Id:    "notificationsToggle",
		Type:  model.PostActionTypeButton,
		Name:  buttonName,
		Style: buttonStyle,
		Integration: &model.PostActionIntegration{
			URL:     "/plugins/" + pluginID + notificationSettingsPath,
			Context: context,
		},
	}
}

func (p *Plugin) mutePostAction(postID string) *model.PostAction {
	return &model.PostAction{
		Id:    "mutePost",
		Type:  model.PostActionTypeButton,
		Name:  currentMessages().mutePostButton,
		Style: "secondary",
		Integration: &model.PostActionIntegration{
			URL: "/plugins/" + pluginID + notificationSettingsPath,
			Context: map[string]any{
				"action":  "mute_post",
				"post_id": postID,
			},
		},
	}
}

func (p *Plugin) unmutePostAction(postID string) *model.PostAction {
	return &model.PostAction{
		Id:    "unmutePost",
		Type:  model.PostActionTypeButton,
		Name:  currentMessages().unmutePostButton,
		Style: "primary",
		Integration: &model.PostActionIntegration{
			URL: "/plugins/" + pluginID + notificationSettingsPath,
			Context: map[string]any{
				"action":  "unmute_post",
				"post_id": postID,
			},
		},
	}
}

// settingsActions returns both buttons of the settings card:
//
//   - toggle notifications on/off,
//   - toggle presence mode between "always" and "away only".
func (p *Plugin) settingsActions(enabled bool, presence string, paused bool, filterMode string) []*model.PostAction {
	messages := currentMessages()

	// enabled is the current state; the button offers the opposite action.
	enabledButtonName := messages.disableButton
	enabledButtonStyle := "danger"
	if !enabled {
		enabledButtonName = messages.enableButton
		enabledButtonStyle = "primary"
	}

	pauseName, pauseStyle, pauseContext := messages.pauseButton, "secondary", map[string]any{
		"action":         "pause",
		"duration":       "2h",
		"update_control": true,
	}
	if paused {
		pauseName, pauseStyle = messages.unpauseButton, "primary"
		pauseContext = map[string]any{
			"action":         "pause",
			"clear":          true,
			"update_control": true,
		}
	}
	filterName, filterStyle, filterNext := messages.filterSignalButton, "secondary", emojiFilterSignal
	if filterMode == emojiFilterSignal {
		filterName, filterStyle, filterNext = messages.filterAllButton, "primary", emojiFilterAll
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
		{
			Id:    "pauseToggle",
			Type:  model.PostActionTypeButton,
			Name:  pauseName,
			Style: pauseStyle,
			Integration: &model.PostActionIntegration{
				URL:     "/plugins/" + pluginID + notificationSettingsPath,
				Context: pauseContext,
			},
		},
		{
			Id:    "emojiFilterToggle",
			Type:  model.PostActionTypeButton,
			Name:  filterName,
			Style: filterStyle,
			Integration: &model.PostActionIntegration{
				URL: "/plugins/" + pluginID + notificationSettingsPath,
				Context: map[string]any{
					"action":         "emoji_filter",
					"mode":           filterNext,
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
// for a user: current notification state, presence mode, pause and emoji
// filter, with buttons to change all of them.
func (p *Plugin) buildSettingsPost(userID string) *model.Post {
	messages := currentMessages()
	enabled, _ := p.notificationsEnabled(userID)
	presence, _ := p.presenceMode(userID)
	filterMode, _ := p.emojiFilterMode(userID)
	until, _ := p.mutedUntil(userID)
	paused := !until.IsZero() && time.Now().Before(until)

	message := messages.settingsCardText
	if paused {
		message += "\n\n" + fmt.Sprintf(messages.pausedStatusFormat, messages.formatDuration(time.Until(until)))
	}
	if filterMode == emojiFilterSignal {
		message += "\n\n" + messages.filterSignalSet
	}

	post := &model.Post{
		ChannelId: "",
		UserId:    p.botID,
		Message:   message,
	}
	model.ParseMessageAttachment(post, []*model.MessageAttachment{{
		Fallback: message,
		Text:     message,
		Actions:  p.settingsActions(enabled, presence, paused, filterMode),
	}})
	return post
}

// reactionNotificationActions rebuilds the buttons of a reaction
// notification: the enable/disable toggle plus a mute/unmute-post button
// (the latter only when the source post is known).
func (p *Plugin) reactionNotificationActions(currentEnabled bool, sourcePostID string, muted bool) []*model.PostAction {
	actions := []*model.PostAction{p.notificationAction(!currentEnabled, false, sourcePostID)}
	if sourcePostID == "" {
		return actions
	}
	if muted {
		actions = append(actions, p.unmutePostAction(sourcePostID))
	} else {
		actions = append(actions, p.mutePostAction(sourcePostID))
	}
	return actions
}

func (p *Plugin) updatedReactionNotification(post *model.Post, userID string, enabled bool, sourcePostID string) *model.Post {
	muted := false
	if sourcePostID != "" {
		muted, _ = p.isPostMuted(userID, sourcePostID)
	}
	actions := p.reactionNotificationActions(enabled, sourcePostID, muted)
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
