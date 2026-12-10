package notifications

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// reactionBatchMessage renders the notification text without a raw
// permalink: the "go to post" link is appended to the message body in
// reactionNotificationPost.
func (m *Manager) reactionBatchMessage(reactions []pendingReaction, authorID string) (string, error) {
	text := m.localizedTextFor(authorID)
	userIDs := make(map[string]struct{})
	for _, reaction := range reactions {
		userIDs[reaction.UserID] = struct{}{}
	}
	if len(userIDs) == 1 {
		var userID string
		for userID = range userIDs {
		}
		user, appErr := m.deps.API.GetUser(userID)
		if appErr != nil {
			return "", fmt.Errorf("get reacting user: %w", appErr)
		}
		if user == nil || user.Username == "" {
			return "", errors.New("reacting user has no username")
		}
		if len(reactions) == 1 {
			return fmt.Sprintf(text.SingleReaction, user.Username, reactions[0].EmojiName), nil
		}
		return fmt.Sprintf(text.SameUserReactions, user.Username, formatSingleUserEmojis(reactions, text)), nil
	}
	userCount, reactionCount := len(userIDs), len(reactions)
	return fmt.Sprintf(text.MultipleReactions, userCount, plural(text.Language, userCount, text.UserForms), userVerb(text, userCount), reactionCount, plural(text.Language, reactionCount, text.ReactionForms), formatEmojiDistribution(reactions, text)), nil
}

func plural(language string, value int, forms [3]string) string {
	if language == "en" {
		if value == 1 {
			return forms[0]
		}
		return forms[1]
	}
	lastTwo := value % 100
	if lastTwo >= 11 && lastTwo <= 14 {
		return forms[2]
	}
	switch value % 10 {
	case 1:
		return forms[0]
	case 2, 3, 4:
		return forms[1]
	default:
		return forms[2]
	}
}

func userVerb(text Text, count int) string {
	if plural(text.Language, count, text.UserForms) == text.UserForms[0] {
		return text.SingularUserVerb
	}
	return text.PluralUserVerb
}

func formatSingleUserEmojis(reactions []pendingReaction, text Text) string {
	sorted := append([]pendingReaction(nil), reactions...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].AddedAt.Equal(sorted[j].AddedAt) {
			return sorted[i].EmojiName < sorted[j].EmojiName
		}
		return sorted[i].AddedAt.Before(sorted[j].AddedAt)
	})
	limit := min(len(sorted), maxSummaryEmojis)
	parts := make([]string, 0, limit)
	for _, reaction := range sorted[:limit] {
		parts = append(parts, ":"+reaction.EmojiName+":")
	}
	result := strings.Join(parts, " ")
	if remaining := len(sorted) - limit; remaining > 0 {
		result += " " + fmt.Sprintf(text.More, remaining)
	}
	return result
}

func formatEmojiDistribution(reactions []pendingReaction, text Text) string {
	type emojiStat struct {
		name    string
		count   int
		firstAt time.Time
	}
	statsByName := make(map[string]*emojiStat)
	for _, reaction := range reactions {
		stat := statsByName[reaction.EmojiName]
		if stat == nil {
			stat = &emojiStat{name: reaction.EmojiName, firstAt: reaction.AddedAt}
			statsByName[reaction.EmojiName] = stat
		}
		stat.count++
		if reaction.AddedAt.Before(stat.firstAt) {
			stat.firstAt = reaction.AddedAt
		}
	}
	stats := make([]emojiStat, 0, len(statsByName))
	for _, stat := range statsByName {
		stats = append(stats, *stat)
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].count != stats[j].count {
			return stats[i].count > stats[j].count
		}
		if !stats[i].firstAt.Equal(stats[j].firstAt) {
			return stats[i].firstAt.Before(stats[j].firstAt)
		}
		return stats[i].name < stats[j].name
	})
	limit := min(len(stats), maxSummaryEmojis)
	parts := make([]string, 0, limit)
	for _, stat := range stats[:limit] {
		parts = append(parts, fmt.Sprintf(":%s: ×%d", stat.name, stat.count))
	}
	result := strings.Join(parts, ", ")
	if remaining := len(stats) - limit; remaining > 0 {
		result += ", " + fmt.Sprintf(text.More, remaining)
	}
	return result
}
