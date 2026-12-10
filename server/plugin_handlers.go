package main

import (
	"net/http"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func (p *Plugin) UserHasBeenCreated(_ *plugin.Context, user *model.User) {
	if !settings.ShouldOnboard(user) {
		return
	}
	if err := p.ensureSettingsManager(); err != nil {
		if p.API != nil {
			p.API.LogError("Failed to initialize settings manager", "error", err.Error())
		}
		return
	}
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		return
	}
	if err := settingsManager.SendOnboarding(user); err != nil && p.API != nil {
		p.API.LogError("Failed to onboard new user", "user_id", user.Id, "error", err.Error())
	}
}

func (p *Plugin) MessageHasBeenPosted(_ *plugin.Context, post *model.Post) {
	api, botID, _, available := p.runtimeSnapshot()
	if post == nil || !available || api == nil || botID == "" || post.UserId == botID {
		return
	}

	if strings.TrimSpace(post.Message) == adminStatsCommand {
		p.handleAdminStatsMessage(post, api, botID)
		return
	}

	// Any other message in a direct conversation with the bot gets the
	// interactive settings card (at most once per minute per user): most
	// users type "hello" or "enable notifications" here instead of using
	// slash commands or buttons.
	directChannel, appErr := api.GetDirectChannel(botID, post.UserId)
	if appErr != nil || directChannel == nil || directChannel.Id != post.ChannelId {
		return
	}
	p.maybeSendBotDMHint(post)
}

func (p *Plugin) handleAdminStatsMessage(post *model.Post, api mattermostAPI, botID string) {
	if err := p.ensureSettingsManager(); err != nil {
		if p.API != nil {
			p.API.LogError("Failed to initialize settings manager", "error", err.Error())
		}
		return
	}
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		return
	}
	if !api.HasPermissionTo(post.UserId, model.PermissionManageSystem) {
		return
	}

	directChannel, appErr := api.GetDirectChannel(botID, post.UserId)
	if appErr != nil {
		if p.API != nil {
			p.API.LogError("Failed to get admin direct channel", "error", appErr.Error())
		}
		return
	}
	if directChannel == nil || directChannel.Id != post.ChannelId {
		return
	}

	if err := settingsManager.SendEnabledUsersReport(post.UserId, post.ChannelId); err != nil && p.API != nil {
		p.API.LogError("Failed to collect notification statistics", "error", err.Error())
	}
}

// ServeHTTP delegates interactive notification settings callbacks to the
// settings subpackage.
func (p *Plugin) ServeHTTP(_ *plugin.Context, w http.ResponseWriter, r *http.Request) {
	if err := p.ensureSettingsManager(); err != nil {
		http.Error(w, "settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		http.Error(w, "settings are unavailable", http.StatusServiceUnavailable)
		return
	}
	settingsManager.ServeHTTP(w, r)
}
