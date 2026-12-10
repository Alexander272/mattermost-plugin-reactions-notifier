package notifications

import (
	"errors"
	"fmt"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

func (m *Manager) prepareReactionBatch(snapshot batchSnapshot) (*model.Post, error) {
	if len(snapshot.reactions) == 0 {
		return nil, nil
	}
	sourcePost, appErr := m.deps.API.GetPost(snapshot.postID)
	if appErr != nil {
		return nil, fmt.Errorf("get source post: %w", appErr)
	}
	if sourcePost == nil || sourcePost.UserId != snapshot.authorID {
		return nil, errors.New("source post author changed")
	}
	if sourcePost.DeleteAt != 0 || sourcePost.GetProp(model.PostPropsFromWebhook) == "true" || sourcePost.IsSystemMessage() || sourcePost.UserId == m.deps.BotID {
		return nil, nil
	}
	channelType := m.deps.SourceChannelType(sourcePost.ChannelId)
	allowed, err := m.deps.ChannelAllowsNotifications(snapshot.authorID, sourcePost.ChannelId, channelType)
	if err != nil {
		m.log("Failed to check source channel membership", "post_id", snapshot.postID, "channel_id", sourcePost.ChannelId, "error", err.Error())
		return nil, nil
	}
	if !allowed {
		return nil, nil
	}
	follows, err := m.deps.ThreadAllows(snapshot.authorID, sourcePost)
	if err != nil {
		m.log("Failed to check thread following", "post_id", snapshot.postID, "error", err.Error())
	} else if !follows {
		return nil, nil
	}
	permalink := fmt.Sprintf("%s/_redirect/pl/%s", m.deps.SiteURL, snapshot.postID)
	message, err := m.reactionBatchMessage(snapshot.reactions, snapshot.authorID)
	if err != nil {
		return nil, err
	}
	includePreview := m.deps.IncludeMessagePreview() && channelType != "" && channelType != model.ChannelTypeDirect && channelType != model.ChannelTypeGroup
	return m.reactionNotificationPost(sourcePost, message, permalink, includePreview)
}
func (m *Manager) reactionNotificationPost(sourcePost *model.Post, message, permalink string, includePreview bool) (*model.Post, error) {
	sourceAuthor, appErr := m.deps.API.GetUser(sourcePost.UserId)
	if appErr != nil {
		return nil, fmt.Errorf("get source post author: %w", appErr)
	}
	if sourceAuthor == nil || sourceAuthor.Username == "" {
		return nil, errors.New("source post author has no username")
	}
	directChannel, appErr := m.deps.API.GetDirectChannel(m.deps.BotID, sourcePost.UserId)
	if appErr != nil {
		return nil, fmt.Errorf("get direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return nil, errors.New("direct channel has no id")
	}
	text := m.localizedTextFor(sourcePost.UserId)

	// The "go to post" link lives in the message body (new line), not in the
	// attachment title: attachment TitleLinks always open in a new tab,
	// while a body markdown link is handled by the client like any other
	// link in the conversation the user is leaving anyway.
	fullMessage := message
	if permalink != "" {
		fullMessage = fmt.Sprintf("%s\n\n[%s](%s)", message, text.GoToPost, permalink)
	}
	post := &model.Post{ChannelId: directChannel.Id, UserId: m.deps.BotID, Message: fullMessage}

	// Show the preview and its footer label only together: when the preview
	// is suppressed (DMs/groups, or an empty source post) a bare
	// "Source post" footer would be noise.
	preview := ""
	footer := ""
	if includePreview && strings.TrimSpace(sourcePost.Message) != "" {
		preview = truncatePreview(sourcePost.Message)
		footer = text.SourcePost
		if sourcePost.RootId != "" {
			footer = text.ThreadReply
		}
	}
	model.ParseMessageAttachment(post, []*model.MessageAttachment{{
		Fallback:   fullMessage,
		AuthorName: sourceAuthor.GetDisplayName(model.ShowNicknameFullName),
		AuthorIcon: fmt.Sprintf("%s/api/v4/users/%s/image", m.deps.SiteURL, sourceAuthor.Id),
		Text:       preview, Footer: footer,
		Timestamp: sourcePost.CreateAt / 1000,
		Actions:   m.deps.NotificationActions(sourcePost.UserId, sourcePost.Id, false),
	}})
	return post, nil
}

// truncatePreview limits the quoted source-post preview to maxPreviewRunes
// runes so long posts or large markdown blocks do not flood the DM.
func truncatePreview(message string) string {
	runes := []rune(message)
	if len(runes) <= maxPreviewRunes {
		return message
	}
	return string(runes[:maxPreviewRunes]) + "…"
}
