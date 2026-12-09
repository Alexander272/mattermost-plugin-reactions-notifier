package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

const botDMHintCooldown = time.Minute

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
	if args == nil || p.api == nil || args.UserId == "" {
		return ephemeralCommandResponse(messages.commandUnavailable), nil
	}

	parts := strings.Fields(args.Command)
	subcommand := ""
	if len(parts) > 1 {
		subcommand = strings.ToLower(parts[1])
	}

	switch subcommand {
	case "", "card", "settings":
		return p.showSettingsCard(args.UserId), nil
	case "status":
		enabled, err := p.notificationsEnabled(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		mode, err := p.presenceMode(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		filterMode, err := p.emojiFilterMode(args.UserId)
		if err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		state := messages.stateDisabled
		if enabled {
			state = messages.stateEnabled
		}
		presence := messages.presenceAlways
		if mode == presenceModeAway {
			presence = messages.presenceAwayOnly
		}
		filterState := messages.filterAllState
		if filterMode == emojiFilterSignal {
			filterState = messages.filterSignalState
		}
		text := fmt.Sprintf(messages.commandStatusFormat, state, presence, filterState)
		if until, err := p.mutedUntil(args.UserId); err == nil && !until.IsZero() && time.Now().Before(until) {
			text += "\n\n" + fmt.Sprintf(messages.pausedStatusFormat, messages.formatDuration(time.Until(until)))
		}
		return ephemeralCommandResponse(text + "\n\n" + messages.commandHelp), nil
	case "on", "enable":
		if err := p.setNotificationsEnabled(args.UserId, true); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.notificationsEnabled), nil
	case "off", "disable":
		if err := p.setNotificationsEnabled(args.UserId, false); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.notificationsDisabled), nil
	case "online", "always":
		if err := p.setPresenceMode(args.UserId, presenceModeAlways); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.presenceAlwaysSet), nil
	case "away":
		if err := p.setPresenceMode(args.UserId, presenceModeAway); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.presenceAwaySet), nil
	case "mute":
		durationText := "2h"
		if len(parts) > 2 {
			durationText = strings.ToLower(parts[2])
		}
		duration, err := time.ParseDuration(durationText)
		if err != nil || !validMuteDuration(duration) {
			return ephemeralCommandResponse(messages.pauseInvalid), nil
		}
		if err := p.setMutedUntil(args.UserId, time.Now().Add(duration)); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(fmt.Sprintf(messages.pauseSetFormat, messages.formatDuration(duration))), nil
	case "unmute":
		if err := p.clearMutedUntil(args.UserId); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		return ephemeralCommandResponse(messages.pauseCleared), nil
	case "filter":
		mode := ""
		if len(parts) > 2 {
			mode = strings.ToLower(parts[2])
		}
		switch mode {
		case emojiFilterAll:
			mode = emojiFilterAll
		case emojiFilterSignal, "important":
			mode = emojiFilterSignal
		case "":
			current, err := p.emojiFilterMode(args.UserId)
			if err != nil {
				return ephemeralCommandResponse(messages.commandUnavailable), nil
			}
			mode = emojiFilterAll
			if current != emojiFilterSignal {
				mode = emojiFilterSignal
			}
		default:
			return ephemeralCommandResponse(fmt.Sprintf(messages.invalidFilterFormat, parts[2])), nil
		}
		if err := p.setEmojiFilter(args.UserId, mode); err != nil {
			return ephemeralCommandResponse(messages.commandUnavailable), nil
		}
		if mode == emojiFilterSignal {
			return ephemeralCommandResponse(messages.filterSignalSet), nil
		}
		return ephemeralCommandResponse(messages.filterAllSet), nil
	case "help", "-h", "--help":
		return ephemeralCommandResponse(messages.commandHelp), nil
	case "stats":
		return p.executeStatsCommand(args), nil
	default:
		return ephemeralCommandResponse(fmt.Sprintf(messages.commandUnknownFormat, subcommand)), nil
	}
}

// showSettingsCard posts the interactive settings card into the direct
// conversation with the bot and replies to the command channel with an
// ephemeral confirmation.
func (p *Plugin) showSettingsCard(userID string) *model.CommandResponse {
	messages := currentMessages()
	directChannel, appErr := p.api.GetDirectChannel(p.botID, userID)
	if appErr != nil || directChannel == nil || directChannel.Id == "" {
		return ephemeralCommandResponse(messages.commandUnavailable)
	}
	post := p.buildSettingsPost(userID)
	post.ChannelId = directChannel.Id
	if _, appErr := p.api.CreatePost(post); appErr != nil {
		if p.API != nil {
			p.API.LogError("Failed to post settings card", "user_id", userID, "error", appErr.Error())
		}
		return ephemeralCommandResponse(messages.commandUnavailable)
	}
	return ephemeralCommandResponse(messages.commandSettingsSent)
}

func (p *Plugin) executeStatsCommand(args *model.CommandArgs) *model.CommandResponse {
	messages := currentMessages()
	if !p.api.HasPermissionTo(args.UserId, model.PermissionManageSystem) {
		return ephemeralCommandResponse(messages.commandNoPermission)
	}
	// The report lists usernames: never post it into the channel the
	// command was typed in, always deliver it to the admin's DM with the bot.
	directChannel, appErr := p.api.GetDirectChannel(p.botID, args.UserId)
	if appErr != nil || directChannel == nil || directChannel.Id == "" {
		return ephemeralCommandResponse(messages.adminStatsError)
	}
	if err := p.sendEnabledUsersReport(directChannel.Id); err != nil {
		if p.API != nil {
			p.API.LogError("Failed to collect notification statistics", "error", err.Error())
		}
		return ephemeralCommandResponse(messages.adminStatsError)
	}
	return ephemeralCommandResponse(messages.commandStatsSent)
}

// maybeSendBotDMHint replies to free-form messages in a direct conversation
// with the bot, at most once per botDMHintCooldown per user.
func (p *Plugin) maybeSendBotDMHint(post *model.Post) {
	p.hintMu.Lock()
	if p.hintLastByUser == nil {
		p.hintLastByUser = make(map[string]time.Time)
	}
	if last, ok := p.hintLastByUser[post.UserId]; ok && time.Since(last) < botDMHintCooldown {
		p.hintMu.Unlock()
		return
	}
	p.hintLastByUser[post.UserId] = time.Now()
	p.hintMu.Unlock()

	// The caller verified this is a direct conversation with the bot, so
	// reply there with the interactive settings card.
	postMsg := p.buildSettingsPost(post.UserId)
	postMsg.ChannelId = post.ChannelId
	if _, appErr := p.api.CreatePost(postMsg); appErr != nil && p.API != nil {
		p.API.LogError("Failed to send bot settings card", "user_id", post.UserId, "error", appErr.Error())
	}
}
