package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

const (
	botDMHintCooldown  = time.Minute
	botDMHintKeyPrefix = "dm_hint_"
	botDMIntentEnable  = "enable"
	botDMIntentDisable = "disable"
	botDMIntentHelp    = "help"
)

func ephemeralCommandResponse(text string) *model.CommandResponse {
	return &model.CommandResponse{
		ResponseType: model.CommandResponseTypeEphemeral,
		Text:         text,
	}
}

// ExecuteCommand handles the /reactions slash command. Bare "/reactions"
// opens the interactive settings card in the user's direct conversation
// with the bot. "/reactions status" shows the current settings as an
// ephemeral message.
func (p *Plugin) ExecuteCommand(_ *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, *model.AppError) {
	messages := currentMessages()
	api, botID, _, available := p.runtimeSnapshot()
	if args == nil || !available || api == nil || botID == "" || args.UserId == "" {
		return ephemeralCommandResponse(messages.commandUnavailable), nil
	}
	if err := p.ensureSettingsManager(); err != nil {
		return ephemeralCommandResponse(messages.commandUnavailable), nil
	}
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		return ephemeralCommandResponse(messages.commandUnavailable), nil
	}
	messages = p.messagesForUser(args.UserId)

	parts := strings.Fields(args.Command)
	subcommand := ""
	if len(parts) > 1 {
		subcommand = strings.ToLower(parts[1])
	}

	switch subcommand {
	case "", "card", "settings":
		return p.showSettingsCard(api, botID, args.UserId), nil
	case "status":
		enabled, err := settingsManager.NotificationsEnabled(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		mode, err := settingsManager.PresenceMode(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		filterMode, err := settingsManager.EmojiFilterMode(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		previewScope, err := settingsManager.PreviewScope(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		state := messages.stateDisabled
		if enabled {
			state = messages.stateEnabled
		}
		presence := messages.presenceAlways
		if mode == settings.PresenceModeAway {
			presence = messages.presenceAwayOnly
		}
		filterState := messages.filterAllState
		if filterMode == settings.EmojiFilterSignal {
			filterState = messages.filterSignalState
		}
		text := fmt.Sprintf(messages.commandStatusFormat, state, presence, filterState, messages.previewState(previewScope))
		if until, err := settingsManager.MutedUntil(args.UserId); err == nil && !until.IsZero() && time.Now().Before(until) {
			text += "\n\n" + fmt.Sprintf(messages.pausedStatusFormat, messages.formatDuration(time.Until(until)))
		}
		return ephemeralCommandResponse(text), nil
	case "on", "enable":
		if err := settingsManager.SetNotificationsEnabled(args.UserId, true); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.notificationsEnabled), nil
	case "off", "disable":
		if err := settingsManager.SetNotificationsEnabled(args.UserId, false); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.notificationsDisabled), nil
	case "online", "always":
		if err := settingsManager.SetPresenceMode(args.UserId, settings.PresenceModeAlways); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.presenceAlwaysSet), nil
	case "away":
		if err := settingsManager.SetPresenceMode(args.UserId, settings.PresenceModeAway); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.presenceAwaySet), nil
	case "mute":
		durationText := "2h"
		if len(parts) > 2 {
			durationText = strings.ToLower(parts[2])
		}
		duration, err := time.ParseDuration(durationText)
		if err != nil || !settings.ValidMuteDuration(duration) {
			return ephemeralCommandResponse(messages.pauseInvalid), nil
		}
		if err := settingsManager.SetMutedUntil(args.UserId, time.Now().Add(duration)); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(fmt.Sprintf(messages.pauseSetFormat, messages.formatDuration(duration))), nil
	case "unmute":
		if err := settingsManager.ClearMutedUntil(args.UserId); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.pauseCleared), nil
	case "filter":
		if !settingsManager.ImportantFilterAllowed() {
			return ephemeralCommandResponse(messages.filterUnavailable), nil
		}
		mode := ""
		if len(parts) > 2 {
			mode = strings.ToLower(parts[2])
		}
		switch mode {
		case settings.EmojiFilterAll:
			mode = settings.EmojiFilterAll
		case settings.EmojiFilterSignal, "important":
			mode = settings.EmojiFilterSignal
		case "":
			current, err := settingsManager.EmojiFilterMode(args.UserId)
			if err != nil {
				return ephemeralCommandResponse(messages.commandUnavailable), nil
			}
			mode = settings.EmojiFilterAll
			if current != settings.EmojiFilterSignal {
				mode = settings.EmojiFilterSignal
			}
		default:
			return ephemeralCommandResponse(fmt.Sprintf(messages.invalidFilterFormat, parts[2])), nil
		}
		if err := settingsManager.SetEmojiFilter(args.UserId, mode); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		if mode == settings.EmojiFilterSignal {
			return ephemeralCommandResponse(messages.filterSignalSet), nil
		}
		return ephemeralCommandResponse(messages.filterAllSet), nil
	case "preview":
		mode := ""
		if len(parts) > 2 {
			mode = strings.ToLower(parts[2])
		}
		switch mode {
		case settings.PreviewScopeOff, "none", "never", "disable":
			mode = settings.PreviewScopeOff
		case settings.PreviewScopeChannels, "channel":
			mode = settings.PreviewScopeChannels
		case settings.PreviewScopeAll, "everywhere":
			mode = settings.PreviewScopeAll
		case "":
			// Bare "/reactions preview" advances the button cycle.
			next, err := settingsManager.NextPreviewScope(args.UserId)
			if err != nil {
				return ephemeralCommandResponse(messages.commandUnavailable), nil
			}
			mode = next
		default:
			return ephemeralCommandResponse(fmt.Sprintf(messages.invalidPreviewFormat, parts[2])), nil
		}
		if err := settingsManager.SetPreviewScope(args.UserId, mode); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		effective, err := settingsManager.PreviewScope(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(fmt.Sprintf(messages.previewSetFormat, messages.previewState(effective))), nil
	case "help", "-h", "--help":
		return ephemeralCommandResponse(messages.commandHelp), nil
	case "stats":
		return p.executeStatsCommand(api, botID, args), nil
	default:
		return ephemeralCommandResponse(fmt.Sprintf(messages.commandUnknownFormat, subcommand)), nil
	}
}

// showSettingsCard posts the interactive settings card into the direct
// conversation with the bot and replies to the command channel with an
// ephemeral confirmation.
func (p *Plugin) showSettingsCard(api mattermostAPI, botID, userID string) *model.CommandResponse {
	messages := p.messagesForUser(userID)
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		return ephemeralCommandResponse(messages.commandUnavailable)
	}
	directChannel, appErr := api.GetDirectChannel(botID, userID)
	if appErr != nil || directChannel == nil || directChannel.Id == "" {
		return ephemeralCommandResponse(messages.commandUnavailable)
	}
	post := settingsManager.BuildSettingsPost(userID)
	post.ChannelId = directChannel.Id
	if _, appErr := api.CreatePost(post); appErr != nil {
		if p.API != nil {
			p.API.LogError("Failed to post settings card", "user_id", userID, "error", appErr.Error())
		}
		return ephemeralCommandResponse(messages.commandUnavailable)
	}
	return ephemeralCommandResponse(messages.commandSettingsSent)
}

func (p *Plugin) executeStatsCommand(api mattermostAPI, botID string, args *model.CommandArgs) *model.CommandResponse {
	messages := p.messagesForUser(args.UserId)
	settingsManager := p.settingsManagerSnapshot()
	if settingsManager == nil {
		return ephemeralCommandResponse(messages.adminStatsError)
	}
	if !api.HasPermissionTo(args.UserId, model.PermissionManageSystem) {
		return ephemeralCommandResponse(messages.commandNoPermission)
	}
	// The report lists usernames: never post it into the channel the
	// command was typed in, always deliver it to the admin's DM with the bot.
	directChannel, appErr := api.GetDirectChannel(botID, args.UserId)
	if appErr != nil || directChannel == nil || directChannel.Id == "" {
		return ephemeralCommandResponse(messages.adminStatsError)
	}
	if err := settingsManager.SendEnabledUsersReport(args.UserId, directChannel.Id); err != nil {
		if p.API != nil {
			p.API.LogError("Failed to collect notification statistics", "error", err.Error())
		}
		return ephemeralCommandResponse(messages.adminStatsError)
	}
	return ephemeralCommandResponse(messages.commandStatsSent)
}

// classifyBotDMIntent recognizes short direct commands typed to the bot
// ("on", "enable notifications", "выключи", "help", ...). Anything else
// returns "" and falls through to the settings-card hint.
func classifyBotDMIntent(message string) string {
	switch strings.ToLower(strings.TrimSpace(message)) {
	case "enable", "on", "enable notifications", "turn on",
		"включи", "включить", "включить уведомления", "включи уведомления":
		return botDMIntentEnable
	case "disable", "off", "disable notifications", "turn off",
		"выключи", "выключить", "выключить уведомления", "выключи уведомления":
		return botDMIntentDisable
	case "help", "помощь", "справка":
		return botDMIntentHelp
	default:
		return ""
	}
}

func (p *Plugin) sendBotDMReply(api mattermostAPI, botID, channelID, userID, text string) {
	if _, appErr := api.CreatePost(&model.Post{ChannelId: channelID, UserId: botID, Message: text}); appErr != nil && p.API != nil {
		p.API.LogError("Failed to send bot DM reply", "user_id", userID, "error", appErr.Error())
	}
}

// sendBotDMSettingsCard posts a fresh settings card into the DM. Its status
// line confirms the just-applied change and the buttons allow undoing it.
func (p *Plugin) sendBotDMSettingsCard(api mattermostAPI, settingsManager *settings.Manager, post *model.Post) {
	postMsg := settingsManager.BuildSettingsPost(post.UserId)
	postMsg.ChannelId = post.ChannelId
	if _, appErr := api.CreatePost(postMsg); appErr != nil && p.API != nil {
		p.API.LogError("Failed to send bot settings card", "user_id", post.UserId, "error", appErr.Error())
	}
}

// maybeSendBotDMHint replies to direct messages sent to the bot. Obvious
// one-word intents are applied directly with a short reply; anything else
// gets the interactive settings card at most once per botDMHintCooldown
// per user. The cooldown lives in plugin KV so it is shared across plugin
// instances and survives restarts.
func (p *Plugin) maybeSendBotDMHint(post *model.Post) {
	api, botID, _, available := p.runtimeSnapshot()
	if !available || api == nil {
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
	messages := p.messagesForUser(post.UserId)
	switch classifyBotDMIntent(post.Message) {
	case botDMIntentEnable:
		if err := settingsManager.SetNotificationsEnabled(post.UserId, true); err != nil {
			if p.API != nil {
				p.API.LogError("Failed to enable notifications from DM", "user_id", post.UserId, "error", err.Error())
			}
			return
		}
		p.sendBotDMSettingsCard(api, settingsManager, post)
		return
	case botDMIntentDisable:
		if err := settingsManager.SetNotificationsEnabled(post.UserId, false); err != nil {
			if p.API != nil {
				p.API.LogError("Failed to disable notifications from DM", "user_id", post.UserId, "error", err.Error())
			}
			return
		}
		p.sendBotDMSettingsCard(api, settingsManager, post)
		return
	case botDMIntentHelp:
		p.sendBotDMReply(api, botID, post.ChannelId, post.UserId, messages.commandHelp)
		return
	}

	claimed, appErr := api.KVSetWithOptions(botDMHintKeyPrefix+post.UserId, []byte("1"), model.PluginKVSetOptions{
		Atomic: true, OldValue: nil, ExpireInSeconds: int64(botDMHintCooldown / time.Second),
	})
	if appErr != nil {
		if p.API != nil {
			p.API.LogError("Failed to claim bot DM hint cooldown", "user_id", post.UserId, "error", appErr.Error())
		}
		return
	}
	if !claimed {
		return
	}

	// The caller verified this is a direct conversation with the bot, so
	// reply there with the interactive settings card.
	p.sendBotDMSettingsCard(api, settingsManager, post)
}
