package settings

import (
	"fmt"
	"sort"
	"strings"

	"github.com/mattermost/mattermost/server/public/model"
)

// SendEnabledUsersReport delivers the administrator's enabled-users report,
// localized by the requesting administrator's locale.
func (m *Manager) SendEnabledUsersReport(userID, channelID string) error {
	text := m.textFor(userID)
	usernames, err := m.enabledUsernames()
	if err != nil {
		if _, appErr := m.deps.API.CreatePost(&model.Post{
			ChannelId: channelID, UserId: m.deps.BotID, Message: text.AdminStatsError,
		}); appErr != nil {
			m.logError("Failed to send notification statistics error", "error", appErr.Error())
		}
		return err
	}
	for _, message := range enabledUsersReport(usernames, text) {
		if _, appErr := m.deps.API.CreatePost(&model.Post{ChannelId: channelID, UserId: m.deps.BotID, Message: message}); appErr != nil {
			return fmt.Errorf("send notification statistics: %w", appErr)
		}
	}
	return nil
}

func (m *Manager) enabledUsernames() ([]string, error) {
	var usernames []string
	for page := 0; ; page++ {
		users, appErr := m.deps.API.GetUsers(&model.UserGetOptions{Page: page, PerPage: OnboardingPageSize, Active: true})
		if appErr != nil {
			return nil, fmt.Errorf("get active users page %d: %w", page, appErr)
		}
		for _, user := range users {
			if !ShouldOnboard(user) || user.Username == "" {
				continue
			}
			enabled, err := m.NotificationsEnabled(user.Id)
			if err != nil {
				return nil, fmt.Errorf("get notification preference for user %s: %w", user.Id, err)
			}
			if enabled {
				usernames = append(usernames, user.Username)
			}
		}
		if len(users) < OnboardingPageSize {
			break
		}
	}
	sort.Strings(usernames)
	return usernames, nil
}

func enabledUsersReport(usernames []string, text Text) []string {
	header := fmt.Sprintf(text.AdminEnabledHeader, len(usernames))
	if len(usernames) == 0 {
		return []string{header + "\n\n" + text.AdminEmptyList}
	}

	reports := make([]string, 0, 1)
	current := header
	for _, username := range usernames {
		line := "\n`" + strings.ReplaceAll(username, "`", "") + "`"
		if len(current)+len(line) > AdminReportMaxLength {
			reports = append(reports, current)
			current = text.AdminContinue
		}
		current += line
	}
	return append(reports, current)
}
