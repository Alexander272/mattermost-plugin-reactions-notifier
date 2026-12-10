package main

import (
	"errors"
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/notifications"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func (p *Plugin) ReactionHasBeenAdded(_ *plugin.Context, reaction *model.Reaction) {
	if err := p.notifyReaction(reaction); err != nil && p.API != nil {
		postID := ""
		if reaction != nil {
			postID = reaction.PostId
		}
		p.API.LogError("Failed to send reaction notification", "post_id", postID, "error", err.Error())
	}
}

func (p *Plugin) ReactionHasBeenRemoved(_ *plugin.Context, reaction *model.Reaction) {
	if manager := p.reactionManagerSnapshot(); manager != nil {
		manager.RemoveReaction(reaction)
	}
}

func (p *Plugin) notifyReaction(reaction *model.Reaction) error {
	p.managerMu.RLock()
	api, botID, unavailable := p.api, p.botID, p.deactivated || p.activating
	p.managerMu.RUnlock()
	if api == nil || botID == "" || unavailable {
		return errors.New("plugin is not activated")
	}
	if reaction == nil || reaction.PostId == "" || reaction.UserId == "" || reaction.EmojiName == "" {
		return errors.New("reaction is incomplete")
	}
	if err := p.ensureSettingsManager(); err != nil {
		return fmt.Errorf("initialize settings manager: %w", err)
	}
	manager, err := p.ensureReactionManager()
	if err != nil {
		return fmt.Errorf("initialize reaction notifications: %w", err)
	}
	settingsManager := p.settingsManagerSnapshot()
	reservation, reserved := manager.Reserve(reaction)
	if !reserved {
		return nil
	}
	confirmed := false
	defer func() {
		if !confirmed {
			manager.Cancel(reservation)
		}
	}()

	sourcePost, appErr := api.GetPost(reaction.PostId)
	if appErr != nil {
		return fmt.Errorf("get source post: %w", appErr)
	}
	if sourcePost == nil || sourcePost.UserId == "" {
		return errors.New("source post has no author")
	}
	if sourcePost.GetProp(model.PostPropsFromWebhook) == "true" || sourcePost.IsSystemMessage() || sourcePost.DeleteAt != 0 {
		return nil
	}
	if sourcePost.UserId == reaction.UserId || sourcePost.UserId == botID {
		return nil
	}
	// Service bots must not trigger reaction notifications.
	reactor, appErr := api.GetUser(reaction.UserId)
	if appErr != nil {
		return fmt.Errorf("get reacting user: %w", appErr)
	}
	if reactor != nil && reactor.IsBot {
		return nil
	}
	channelType := p.sourceChannelType(sourcePost.ChannelId)
	if !p.getPluginSettings().AllowDirectMessages && isDirectOrGroupChannel(channelType) {
		return nil
	}
	enabled, err := settingsManager.NotificationsEnabled(sourcePost.UserId)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	muted, err := settingsManager.IsPostMuted(sourcePost.UserId, sourcePost.Id)
	if err != nil {
		return err
	}
	if muted {
		return nil
	}
	allowed, err := settingsManager.EmojiAllowed(sourcePost.UserId, reaction.EmojiName)
	if err != nil {
		return err
	}
	if !allowed {
		return nil
	}
	confirmed = manager.Confirm(reservation, sourcePost.UserId)
	return nil
}

func notificationsTextFromMessages(m messages) notifications.Text {
	return notifications.Text{
		Language: m.language, SingleReaction: m.singleReaction, SameUserReactions: m.sameUserReactions,
		MultipleReactions: m.multipleReactions, SingularUserVerb: m.singularUserVerb,
		PluralUserVerb: m.pluralUserVerb, UserForms: m.userForms, ReactionForms: m.reactionForms,
		SourcePost: m.sourcePost, ThreadReply: m.threadReply, GoToPost: m.goToPost, More: m.more,
	}
}

func (p *Plugin) notificationDependencies() notifications.Dependencies {
	return p.notificationDependenciesFor(p.settingsManagerSnapshot())
}

func (p *Plugin) notificationDependenciesFor(settingsManager *settings.Manager) notifications.Dependencies {
	return notifications.Dependencies{
		API: p.api, BotID: p.botID, SiteURL: p.siteURL,
		Debounce: notifications.DefaultDebounce, MaxWait: notifications.DefaultMaxWait,
		NotificationsEnabled:       settingsManager.NotificationsEnabled,
		PresenceAllows:             settingsManager.PresenceAllows,
		PauseAllows:                settingsManager.PauseAllows,
		IsPostMuted:                settingsManager.IsPostMuted,
		ChannelAllowsNotifications: settingsManager.ChannelAllowsNotifications,
		ThreadAllows:               settingsManager.ThreadAllows,
		SourceChannelType:          p.sourceChannelType,
		IncludeMessagePreview:      func() bool { return p.getPluginSettings().IncludeMessagePreview },
		NotificationActions:        settingsManager.ReactionNotificationActions,
		LocalizedText:              func() notifications.Text { return notificationsTextFromMessages(currentMessages()) },
		LocalizedTextForUser: func(userID string) notifications.Text {
			return notificationsTextFromMessages(p.messagesForUser(userID))
		},
		LogError: func(message string, keyValuePairs ...any) {
			if p.API != nil {
				p.API.LogError(message, keyValuePairs...)
			}
		},
	}
}
