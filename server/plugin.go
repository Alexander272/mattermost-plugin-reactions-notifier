package main

import (
	"errors"
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
)

const (
	botUsername    = "reactions"
	botDisplayName = "Reactions"
)

type mattermostAPI interface {
	EnsureBotUser(bot *model.Bot) (string, error)
	GetPost(postID string) (*model.Post, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
}

type Plugin struct {
	plugin.MattermostPlugin

	api   mattermostAPI
	botID string
}

func (p *Plugin) OnActivate() error {
	if p.api == nil {
		p.api = p.API
	}
	if p.api == nil {
		return errors.New("Mattermost API is not initialized")
	}

	botID, err := p.api.EnsureBotUser(&model.Bot{
		Username:    botUsername,
		DisplayName: botDisplayName,
		Description: "Уведомляет авторов сообщений о новых реакциях.",
	})
	if err != nil {
		return fmt.Errorf("ensure reactions bot: %w", err)
	}

	p.botID = botID
	return nil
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

	// A user's own reaction is not "someone else", and bot messages must not create noise.
	if sourcePost.UserId == reaction.UserId || sourcePost.UserId == p.botID {
		return nil
	}

	reactingUser, appErr := p.api.GetUser(reaction.UserId)
	if appErr != nil {
		return fmt.Errorf("get reacting user: %w", appErr)
	}
	if reactingUser == nil || reactingUser.Username == "" {
		return errors.New("reacting user has no username")
	}

	directChannel, appErr := p.api.GetDirectChannel(p.botID, sourcePost.UserId)
	if appErr != nil {
		return fmt.Errorf("get direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return errors.New("direct channel has no id")
	}

	message := fmt.Sprintf(
		"Пользователь **%s** поставил реакцию :%s: на [ваше сообщение](/_redirect/pl/%s).",
		reactingUser.Username,
		reaction.EmojiName,
		sourcePost.Id,
	)
	_, appErr = p.api.CreatePost(&model.Post{
		ChannelId: directChannel.Id,
		UserId:    p.botID,
		Message:   message,
	})
	if appErr != nil {
		return fmt.Errorf("create notification post: %w", appErr)
	}

	return nil
}
