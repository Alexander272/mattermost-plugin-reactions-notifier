package main

import (
	"fmt"
	"testing"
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
	if got := fmt.Sprintf(messages.singleReaction, "alice", "fire", "https://example.com/post"); got != "@alice reacted with :fire: to your post:\n\nhttps://example.com/post" {
		t.Fatalf("English reaction message = %q", got)
	}
}
