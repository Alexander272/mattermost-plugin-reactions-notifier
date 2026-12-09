package main

import (
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

func TestNotifyReactionSkipsOwnReaction(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "user-id"}, kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "thumbsup"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for the author's own reaction")
	}
}

func TestNotifyReactionSkipsBotPost(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "bot-id"}, kv: map[string][]byte{}}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "heart"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for a reaction to the bot post")
	}
}

func TestNotifyReactionSkipsWebhookPost(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post: &model.Post{
			Id:     "post-id",
			UserId: "webhook-owner-id",
			Props: model.StringInterface{
				model.PostPropsFromWebhook: "true",
			},
		},
		kv: map[string][]byte{
			settings.PreferenceKeyPrefix + "webhook-owner-id": []byte("true"),
		},
	}
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "heart"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if len(api.createdPosts) != 0 {
		t.Fatal("notification was created for a reaction to a webhook post")
	}
}
