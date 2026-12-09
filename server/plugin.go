package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

const (
	pluginID          = "reactions-notifier"
	botUsername       = "reactions"
	botDisplayName    = "Reactions"
	adminStatsCommand = "getuserspls"
	slashCommand      = "reactions"
)

type mattermostAPI interface {
	EnsureBotUser(bot *model.Bot) (string, error)
	GetConfig() *model.Config
	GetPost(postID string) (*model.Post, *model.AppError)
	GetChannel(channelID string) (*model.Channel, *model.AppError)
	GetChannelMember(channelID, userID string) (*model.ChannelMember, *model.AppError)
	GetThreadFollowers(threadID string) ([]string, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError)
	GetUserStatus(userID string) (*model.Status, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
	HasPermissionTo(userID string, permission *model.Permission) bool
	LoadPluginConfiguration(dest any) error
	RegisterCommand(command *model.Command) error
	KVGet(key string) ([]byte, *model.AppError)
	KVSet(key string, value []byte) *model.AppError
	KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError)
	KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError)
	KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError)
}

type scheduledJob interface {
	Close() error
}

type onboardingStarter func(ctx context.Context) (scheduledJob, error)

type Plugin struct {
	plugin.MattermostPlugin

	api     mattermostAPI
	botID   string
	siteURL string

	onboardingCancel context.CancelFunc
	onboardingJob    scheduledJob
	startOnboarding  onboardingStarter
	reactions        *reactionAggregator

	settingsMu     sync.RWMutex
	settings       pluginSettings
	settingsLoaded bool
	hintMu         sync.Mutex
	hintLastByUser map[string]time.Time
}

func (p *Plugin) OnActivate() error {
	if p.api == nil {
		p.api = p.API
	}
	if p.api == nil {
		return errors.New("Mattermost API is not initialized")
	}

	if err := p.loadPluginSettings(); err != nil {
		return err
	}

	config := p.api.GetConfig()
	if config == nil || config.ServiceSettings.SiteURL == nil || strings.TrimSpace(*config.ServiceSettings.SiteURL) == "" {
		return errors.New("Mattermost SiteURL is not configured")
	}
	p.siteURL = strings.TrimRight(strings.TrimSpace(*config.ServiceSettings.SiteURL), "/")

	botID, err := p.api.EnsureBotUser(&model.Bot{
		Username:    botUsername,
		DisplayName: botDisplayName,
		Description: currentMessages().botDescription,
	})
	if err != nil {
		return fmt.Errorf("ensure reactions bot: %w", err)
	}

	p.botID = botID
	if err := p.api.RegisterCommand(&model.Command{
		CreatorId:        botID,
		Trigger:          slashCommand,
		AutoComplete:     true,
		AutoCompleteDesc: currentMessages().commandDescription,
		AutoCompleteHint: "[on|off|away|online|mute|unmute|filter|status|help|stats]",
	}); err != nil {
		return fmt.Errorf("register /%s command: %w", slashCommand, err)
	}
	p.reactions = newReactionAggregator(p, reactionDebounceInterval, reactionMaxWait)
	ctx, cancel := context.WithCancel(context.Background())
	p.onboardingCancel = cancel
	start := p.startOnboarding
	if start == nil {
		start = p.startOnboardingReconciler
	}
	job, err := start(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("schedule user onboarding: %w", err)
	}
	p.onboardingJob = job
	return nil
}

func (p *Plugin) OnDeactivate() error {
	if p.onboardingCancel != nil {
		p.onboardingCancel()
	}
	if p.reactions != nil {
		p.reactions.Close()
	}
	if p.onboardingJob != nil {
		return p.onboardingJob.Close()
	}
	return nil
}

func (p *Plugin) UserHasBeenCreated(_ *plugin.Context, user *model.User) {
	if !shouldOnboard(user) {
		return
	}
	if err := p.sendOnboarding(user); err != nil && p.API != nil {
		p.API.LogError("Failed to onboard new user", "user_id", user.Id, "error", err.Error())
	}
}

func (p *Plugin) MessageHasBeenPosted(_ *plugin.Context, post *model.Post) {
	if post == nil || p.api == nil || p.botID == "" || post.UserId == p.botID {
		return
	}

	if strings.TrimSpace(post.Message) == adminStatsCommand {
		p.handleAdminStatsMessage(post)
		return
	}

	// Any other message in a direct conversation with the bot gets the
	// interactive settings card (at most once per minute per user): most
	// users type "hello" or "enable notifications" here instead of using
	// slash commands or buttons.
	directChannel, appErr := p.api.GetDirectChannel(p.botID, post.UserId)
	if appErr != nil || directChannel == nil || directChannel.Id != post.ChannelId {
		return
	}
	p.maybeSendBotDMHint(post)
}

func (p *Plugin) handleAdminStatsMessage(post *model.Post) {
	if !p.api.HasPermissionTo(post.UserId, model.PermissionManageSystem) {
		return
	}

	directChannel, appErr := p.api.GetDirectChannel(p.botID, post.UserId)
	if appErr != nil {
		if p.API != nil {
			p.API.LogError("Failed to get admin direct channel", "error", appErr.Error())
		}
		return
	}
	if directChannel == nil || directChannel.Id != post.ChannelId {
		return
	}

	if err := p.sendEnabledUsersReport(post.ChannelId); err != nil && p.API != nil {
		p.API.LogError("Failed to collect notification statistics", "error", err.Error())
	}
}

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
	if p.reactions != nil {
		p.reactions.Remove(reaction)
	}
}

func (p *Plugin) notifyReaction(reaction *model.Reaction) error {
	if p.api == nil || p.botID == "" {
		return errors.New("plugin is not activated")
	}
	if reaction == nil || reaction.PostId == "" || reaction.UserId == "" || reaction.EmojiName == "" {
		return errors.New("reaction is incomplete")
	}
	if p.reactions == nil {
		p.reactions = newReactionAggregator(p, reactionDebounceInterval, reactionMaxWait)
	}
	reservation, reserved := p.reactions.Reserve(reaction)
	if !reserved {
		return nil
	}
	confirmed := false
	defer func() {
		if !confirmed {
			p.reactions.Cancel(reservation)
		}
	}()

	sourcePost, appErr := p.api.GetPost(reaction.PostId)
	if appErr != nil {
		return fmt.Errorf("get source post: %w", appErr)
	}
	if sourcePost == nil || sourcePost.UserId == "" {
		return errors.New("source post has no author")
	}
	if sourcePost.GetProp(model.PostPropsFromWebhook) == "true" || sourcePost.IsSystemMessage() || sourcePost.DeleteAt != 0 {
		return nil
	}

	// A user's own reaction is not "someone else", and bot messages must not create noise.
	if sourcePost.UserId == reaction.UserId || sourcePost.UserId == p.botID {
		return nil
	}

	// Service bots must not trigger notifications either.
	reactor, appErr := p.api.GetUser(reaction.UserId)
	if appErr != nil {
		return fmt.Errorf("get reacting user: %w", appErr)
	}
	if reactor != nil && reactor.IsBot {
		return nil
	}

	if !p.getPluginSettings().AllowDirectMessages && isDirectOrGroupChannel(p.sourceChannelType(sourcePost.ChannelId)) {
		return nil
	}

	enabled, err := p.notificationsEnabled(sourcePost.UserId)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	muted, err := p.isPostMuted(sourcePost.UserId, sourcePost.Id)
	if err != nil {
		return err
	}
	if muted {
		return nil
	}
	allowed, err := p.emojiAllowed(sourcePost.UserId, reaction.EmojiName)
	if err != nil {
		return err
	}
	if !allowed {
		return nil
	}
	confirmed = p.reactions.Confirm(reservation, sourcePost.UserId)
	return nil
}
