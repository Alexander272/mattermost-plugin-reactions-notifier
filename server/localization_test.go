package main

import (
	"fmt"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

func TestRussianPlural(t *testing.T) {
	t.Parallel()

	messages := messagesFor("ru")
	for value, want := range map[int]string{1: "пользователь", 2: "пользователя", 5: "пользователей", 11: "пользователей", 21: "пользователь", 22: "пользователя", 25: "пользователей"} {
		if got := messages.plural(value, messages.userForms); got != want {
			t.Fatalf("plural(%d) = %q, want %q", value, got, want)
		}
	}
	if got := messages.userVerb(21); got != "поставил" {
		t.Fatalf("verb for 21 users = %q, want %q", got, "поставил")
	}
}

func TestEnglishMessages(t *testing.T) {
	t.Parallel()

	messages := messagesFor("en")
	if got := messages.plural(1, messages.userForms); got != "user" {
		t.Fatalf("singular user = %q", got)
	}
	if got := messages.plural(2, messages.userForms); got != "users" {
		t.Fatalf("plural users = %q", got)
	}
	if got := fmt.Sprintf(messages.singleReaction, "alice", "fire"); got != "@alice reacted with :fire: to your post" {
		t.Fatalf("English reaction message = %q", got)
	}
}

func TestMessagesForUserLocale(t *testing.T) {
	t.Parallel()

	for locale, want := range map[string]string{
		"en": "en", "en-US": "en", "EN-gb": "en",
		"ru": "ru", "ru-RU": "ru",
	} {
		if got := messagesForUserLocale(locale); got.language != want {
			t.Fatalf("messagesForUserLocale(%q) language = %q, want %q", locale, got.language, want)
		}
	}
	if got := messagesForUserLocale("fr"); got.language != currentMessages().language {
		t.Fatalf("unsupported locale language = %q, want build default %q", got.language, currentMessages().language)
	}

	p := &Plugin{api: &fakeMattermostAPI{users: map[string]*model.User{
		"en-user": {Id: "en-user", Locale: "en-US"},
		"ru-user": {Id: "ru-user", Locale: "ru-RU"},
	}}}
	if got := p.messagesForUser("en-user"); got.language != "en" {
		t.Fatalf("messagesForUser(en-user) language = %q, want en", got.language)
	}
	if got := p.messagesForUser("ru-user"); got.language != "ru" {
		t.Fatalf("messagesForUser(ru-user) language = %q, want ru", got.language)
	}
	if got := p.messagesForUser("missing"); got.language != currentMessages().language {
		t.Fatalf("messagesForUser(missing) language = %q, want build default", got.language)
	}
}
