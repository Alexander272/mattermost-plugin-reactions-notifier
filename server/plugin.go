package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

const (
	pluginID          = "com.github.sechexx.reactions-notifier"
	botUsername       = "reactions"
	botDisplayName    = "Reactions"
	adminStatsCommand = "getuserspls"
)

type mattermostAPI interface {
	EnsureBotUser(bot *model.Bot) (string, error)
	GetConfig() *model.Config
	GetPost(postID string) (*model.Post, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
	HasPermissionTo(userID string, permission *model.Permission) bool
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
}

func (p *Plugin) OnActivate() error {
	if p.api == nil {
		p.api = p.API
	}
	if p.api == nil {
		return errors.New("Mattermost API is not initialized")
	}

	config := p.api.GetConfig()
	if config == nil || config.ServiceSettings.SiteURL == nil || strings.TrimSpace(*config.ServiceSettings.SiteURL) == "" {
		return errors.New("Mattermost SiteURL is not configured")
	}
	p.siteURL = strings.TrimRight(strings.TrimSpace(*config.ServiceSettings.SiteURL), "/")

	botID, err := p.api.EnsureBotUser(&model.Bot{
		Username:    botUsername,
		DisplayName: botDisplayName,
		Description: "Уведомляет авторов сообщений о новых реакциях.",
	})
	if err != nil {
		return fmt.Errorf("ensure reactions bot: %w", err)
	}

	p.botID = botID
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
	if post == nil || p.api == nil || p.botID == "" || post.UserId == p.botID || strings.TrimSpace(post.Message) != adminStatsCommand {
		return
	}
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

	usernames, err := p.enabledUsernames()
	if err != nil {
		if p.API != nil {
			p.API.LogError("Failed to collect notification statistics", "error", err.Error())
		}
		_, appErr = p.api.CreatePost(&model.Post{
			ChannelId: post.ChannelId,
			UserId:    p.botID,
			Message:   "Не удалось получить список пользователей.",
		})
		if appErr != nil && p.API != nil {
			p.API.LogError("Failed to send notification statistics error", "error", appErr.Error())
		}
		return
	}

	for _, message := range enabledUsersReport(usernames) {
		if _, appErr = p.api.CreatePost(&model.Post{ChannelId: post.ChannelId, UserId: p.botID, Message: message}); appErr != nil {
			if p.API != nil {
				p.API.LogError("Failed to send notification statistics", "error", appErr.Error())
			}
			return
		}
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

func (p *Plugin) notifyReaction(reaction *model.Reaction) error {
	if p.api == nil || p.botID == "" {
		return errors.New("plugin is not activated")
	}
	if reaction == nil || reaction.PostId == "" || reaction.UserId == "" || reaction.EmojiName == "" {
		return errors.New("reaction is incomplete")
	}

	sourcePost, appErr := p.api.GetPost(reaction.PostId)
	if appErr != nil {
		return fmt.Errorf("get source post: %w", appErr)
	}
	if sourcePost == nil || sourcePost.UserId == "" {
		return errors.New("source post has no author")
	}
	if sourcePost.GetProp(model.PostPropsFromWebhook) == "true" {
		return nil
	}

	// A user's own reaction is not "someone else", and bot messages must not create noise.
	if sourcePost.UserId == reaction.UserId || sourcePost.UserId == p.botID {
		return nil
	}

	enabled, err := p.notificationsEnabled(sourcePost.UserId)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}

	reactingUser, appErr := p.api.GetUser(reaction.UserId)
	if appErr != nil {
		return fmt.Errorf("get reacting user: %w", appErr)
	}
	if reactingUser == nil || reactingUser.Username == "" {
		return errors.New("reacting user has no username")
	}
	sourceAuthor, appErr := p.api.GetUser(sourcePost.UserId)
	if appErr != nil {
		return fmt.Errorf("get source post author: %w", appErr)
	}
	if sourceAuthor == nil || sourceAuthor.Username == "" {
		return errors.New("source post author has no username")
	}

	directChannel, appErr := p.api.GetDirectChannel(p.botID, sourcePost.UserId)
	if appErr != nil {
		return fmt.Errorf("get direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return errors.New("direct channel has no id")
	}

	permalink := fmt.Sprintf("%s/_redirect/pl/%s", p.siteURL, reaction.PostId)
	message := fmt.Sprintf(
		"@%s поставил реакцию :%s: на ваше сообщение:\n\n%s",
		reactingUser.Username,
		reaction.EmojiName,
		permalink,
	)
	notificationPost := &model.Post{
		ChannelId: directChannel.Id,
		UserId:    p.botID,
		Message:   message,
	}
	footer := "Исходное сообщение"
	if sourcePost.RootId != "" {
		footer = "Ответ в треде"
	}
	model.ParseSlackAttachment(notificationPost, []*model.SlackAttachment{{
		AuthorName: sourceAuthor.GetDisplayName(model.ShowNicknameFullName),
		AuthorIcon: fmt.Sprintf("%s/api/v4/users/%s/image", p.siteURL, sourceAuthor.Id),
		Title:      "Перейти к сообщению",
		TitleLink:  permalink,
		Text:       sourcePost.Message,
		Footer:     footer,
		Timestamp:  sourcePost.CreateAt / 1000,
		Actions:    []*model.PostAction{p.notificationAction(false, false)},
	}})
	_, appErr = p.api.CreatePost(notificationPost)
	if appErr != nil {
		return fmt.Errorf("create notification post: %w", appErr)
	}

	return nil
}
