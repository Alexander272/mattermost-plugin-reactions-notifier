package settings

import (
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
)

// ThreadAllows reports whether the author still follows the source post's
// thread. Missing follower data and lookup errors fail open, as in the plugin.
func (m *Manager) ThreadAllows(authorID string, sourcePost *model.Post) (bool, error) {
	if sourcePost == nil {
		return true, nil
	}
	if m.deps.CollapsedThreadsDisabled != nil && m.deps.CollapsedThreadsDisabled() {
		return true, nil
	}
	threadID := sourcePost.RootId
	if threadID == "" {
		threadID = sourcePost.Id
	}
	if threadID == "" {
		return true, nil
	}
	followers, appErr := m.deps.API.GetThreadFollowers(threadID)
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

// ChannelAllowsNotifications mirrors the author's channel-level notification
// preferences. A missing membership or lookup error fails closed.
func (m *Manager) ChannelAllowsNotifications(userID, channelID string, channelType model.ChannelType) (bool, error) {
	if channelID == "" {
		return true, nil
	}
	member, appErr := m.deps.API.GetChannelMember(channelID, userID)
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
