package notifications

import (
	"testing"
	"time"
)

func TestReactionSummaryIncludesTopFiveEmojiDistribution(t *testing.T) {
	t.Parallel()

	now := time.Now()
	reactions := []pendingReaction{
		{UserID: "alice-id", EmojiName: "fire", AddedAt: now},
		{UserID: "bob-id", EmojiName: "fire", AddedAt: now.Add(time.Millisecond)},
		{UserID: "alice-id", EmojiName: "heart", AddedAt: now.Add(2 * time.Millisecond)},
		{UserID: "bob-id", EmojiName: "heart", AddedAt: now.Add(3 * time.Millisecond)},
		{UserID: "alice-id", EmojiName: "thumbsup", AddedAt: now.Add(4 * time.Millisecond)},
		{UserID: "alice-id", EmojiName: "tada", AddedAt: now.Add(5 * time.Millisecond)},
		{UserID: "alice-id", EmojiName: "eyes", AddedAt: now.Add(6 * time.Millisecond)},
		{UserID: "alice-id", EmojiName: "rocket", AddedAt: now.Add(7 * time.Millisecond)},
	}

	for language, want := range map[string]string{
		"ru": "2 пользователя поставили 8 реакций на ваше сообщение: :fire: ×2, :heart: ×2, :thumbsup: ×1, :tada: ×1, :eyes: ×1, и ещё 1\n\nhttps://chat.example.com/post",
		"en": "2 users added 8 reactions to your post: :fire: ×2, :heart: ×2, :thumbsup: ×1, :tada: ×1, :eyes: ×1, and 1 more\n\nhttps://chat.example.com/post",
	} {
		text := formattingTestText(language)
		manager := newTestManager(text)
		message, err := manager.reactionBatchMessage(reactions, "https://chat.example.com/post")
		manager.Close()
		if err != nil {
			t.Fatalf("reactionBatchMessage(%s) error = %v", language, err)
		}
		if message != want {
			t.Fatalf("%s message = %q, want %q", language, message, want)
		}
	}
}

func TestRussianPlural(t *testing.T) {
	t.Parallel()

	forms := [3]string{"пользователь", "пользователя", "пользователей"}
	for value, want := range map[int]string{1: "пользователь", 2: "пользователя", 5: "пользователей", 11: "пользователей", 21: "пользователь", 22: "пользователя", 25: "пользователей"} {
		if got := plural("ru", value, forms); got != want {
			t.Fatalf("plural(%d) = %q, want %q", value, got, want)
		}
	}
	text := formattingTestText("ru")
	if got := userVerb(text, 21); got != "поставил" {
		t.Fatalf("verb for 21 users = %q, want %q", got, "поставил")
	}
}

func formattingTestText(language string) Text {
	if language == "en" {
		return Text{
			Language:          language,
			MultipleReactions: "%d %s %s %d %s to your post: %s\n\n%s",
			SingularUserVerb:  "added", PluralUserVerb: "added",
			UserForms:     [3]string{"user", "users", "users"},
			ReactionForms: [3]string{"reaction", "reactions", "reactions"},
			More:          "and %d more",
		}
	}
	return Text{
		Language:          language,
		MultipleReactions: "%d %s %s %d %s на ваше сообщение: %s\n\n%s",
		SingularUserVerb:  "поставил", PluralUserVerb: "поставили",
		UserForms:     [3]string{"пользователь", "пользователя", "пользователей"},
		ReactionForms: [3]string{"реакцию", "реакции", "реакций"},
		More:          "и ещё %d",
	}
}
