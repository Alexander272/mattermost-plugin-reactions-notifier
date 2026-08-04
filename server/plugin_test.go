package main

import (
	"errors"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestOnActivateEnsuresBot(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{botID: "bot-id"}
	p := &Plugin{api: api}

	if err := p.OnActivate(); err != nil {
		t.Fatalf("OnActivate() error = %v", err)
	}
	if p.botID != "bot-id" {
		t.Fatalf("botID = %q, want %q", p.botID, "bot-id")
	}
	if api.ensuredBot == nil {
		t.Fatal("bot was not ensured")
	}
	if api.ensuredBot.Username != botUsername || api.ensuredBot.DisplayName != botDisplayName {
		t.Fatalf("unexpected bot: %#v", api.ensuredBot)
	}
}

func TestOnActivateReturnsBotError(t *testing.T) {
	t.Parallel()

	p := &Plugin{api: &fakeMattermostAPI{ensureBotErr: errors.New("create failed")}}

	if err := p.OnActivate(); err == nil {
		t.Fatal("OnActivate() error = nil, want an error")
	}
}

func TestNotifyReactionSendsDirectMessage(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{
		post:    &model.Post{Id: "post-id", UserId: "author-id"},
		user:    &model.User{Id: "reactor-id", Username: "alice"},
		channel: &model.Channel{Id: "dm-id"},
	}
	p := &Plugin{api: api, botID: "bot-id"}

	err := p.notifyReaction(&model.Reaction{
		PostId:    "post-id",
		UserId:    "reactor-id",
		EmojiName: "fire",
	})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if api.createdPost == nil {
		t.Fatal("notification post was not created")
	}
	if api.createdPost.ChannelId != "dm-id" || api.createdPost.UserId != "bot-id" {
		t.Fatalf("unexpected notification destination: %#v", api.createdPost)
	}
	wantMessage := "Пользователь **alice** поставил реакцию :fire: на [ваше сообщение](/_redirect/pl/post-id)."
	if api.createdPost.Message != wantMessage {
		t.Fatalf("message = %q, want %q", api.createdPost.Message, wantMessage)
	}
}

func TestNotifyReactionSkipsOwnReaction(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "user-id"}}
	p := &Plugin{api: api, botID: "bot-id"}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "thumbsup"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if api.createdPost != nil {
		t.Fatal("notification was created for the author's own reaction")
	}
}

func TestNotifyReactionSkipsBotPost(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{post: &model.Post{Id: "post-id", UserId: "bot-id"}}
	p := &Plugin{api: api, botID: "bot-id"}

	err := p.notifyReaction(&model.Reaction{PostId: "post-id", UserId: "user-id", EmojiName: "heart"})
	if err != nil {
		t.Fatalf("notifyReaction() error = %v", err)
	}
	if api.createdPost != nil {
		t.Fatal("notification was created for a reaction to the bot post")
	}
}

type fakeMattermostAPI struct {
	botID        string
	ensureBotErr error
	ensuredBot   *model.Bot
	post         *model.Post
	postErr      *model.AppError
	user         *model.User
	userErr      *model.AppError
	channel      *model.Channel
	channelErr   *model.AppError
	createdPost  *model.Post
	createErr    *model.AppError
}

func (f *fakeMattermostAPI) EnsureBotUser(bot *model.Bot) (string, error) {
	botCopy := *bot
	f.ensuredBot = &botCopy
	return f.botID, f.ensureBotErr
}

func (f *fakeMattermostAPI) GetPost(_ string) (*model.Post, *model.AppError) {
	return f.post, f.postErr
}

func (f *fakeMattermostAPI) GetUser(_ string) (*model.User, *model.AppError) {
	return f.user, f.userErr
}

func (f *fakeMattermostAPI) GetDirectChannel(_, _ string) (*model.Channel, *model.AppError) {
	return f.channel, f.channelErr
}

func (f *fakeMattermostAPI) CreatePost(post *model.Post) (*model.Post, *model.AppError) {
	f.createdPost = post
	return post, f.createErr
}
