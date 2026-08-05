package main

import "fmt"

var buildLanguage = "ru"

type messages struct {
	language              string
	botDescription        string
	adminStatsError       string
	notificationsDisabled string
	notificationsEnabled  string
	adminEnabledHeader    string
	adminEmptyList        string
	adminContinue         string
	onboardingDisabled    string
	onboardingEnabled     string
	disableButton         string
	enableButton          string
	singleReaction        string
	sameUserReactions     string
	multipleReactions     string
	singularUserVerb      string
	pluralUserVerb        string
	userForms             [3]string
	reactionForms         [3]string
	sourcePost            string
	threadReply           string
	goToPost              string
	more                  string
}

func currentMessages() messages {
	return messagesFor(buildLanguage)
}

func messagesFor(language string) messages {
	if language == "en" {
		return messages{
			language:              "en",
			botDescription:        "Notifies post authors about new reactions.",
			adminStatsError:       "Could not retrieve the user list.",
			notificationsDisabled: "Reaction notifications are disabled.",
			notificationsEnabled:  "Reaction notifications are enabled.",
			adminEnabledHeader:    "Users with notifications enabled: **%d**",
			adminEmptyList:        "The list is empty.",
			adminContinue:         "List continued:",
			onboardingDisabled:    "Enable notifications if you want to know when someone reacts to your posts. Notifications are disabled by default.",
			onboardingEnabled:     "Reaction notifications for your posts are enabled.",
			disableButton:         "Disable notifications",
			enableButton:          "Enable notifications",
			singleReaction:        "@%s reacted with :%s: to your post:\n\n%s",
			sameUserReactions:     "@%s reacted with %s to your post:\n\n%s",
			multipleReactions:     "%d %s %s %d %s to your post: %s\n\n%s",
			singularUserVerb:      "added",
			pluralUserVerb:        "added",
			userForms:             [3]string{"user", "users", "users"},
			reactionForms:         [3]string{"reaction", "reactions", "reactions"},
			sourcePost:            "Source post",
			threadReply:           "Thread reply",
			goToPost:              "Open post",
			more:                  "and %d more",
		}
	}

	return messages{
		language:              "ru",
		botDescription:        "Уведомляет авторов сообщений о новых реакциях.",
		adminStatsError:       "Не удалось получить список пользователей.",
		notificationsDisabled: "Уведомления о реакциях выключены.",
		notificationsEnabled:  "Уведомления о реакциях включены.",
		adminEnabledHeader:    "Уведомления включили: **%d**",
		adminEmptyList:        "Список пуст.",
		adminContinue:         "Продолжение списка:",
		onboardingDisabled:    "Если вы хотите получать уведомления о реакциях на ваши сообщения, включите их кнопкой ниже. По умолчанию уведомления выключены.",
		onboardingEnabled:     "Уведомления о реакциях на ваши сообщения включены.",
		disableButton:         "Выключить уведомления",
		enableButton:          "Включить уведомления",
		singleReaction:        "@%s поставил реакцию :%s: на ваше сообщение:\n\n%s",
		sameUserReactions:     "@%s поставил реакции %s на ваше сообщение:\n\n%s",
		multipleReactions:     "%d %s %s %d %s на ваше сообщение: %s\n\n%s",
		singularUserVerb:      "поставил",
		pluralUserVerb:        "поставили",
		userForms:             [3]string{"пользователь", "пользователя", "пользователей"},
		reactionForms:         [3]string{"реакцию", "реакции", "реакций"},
		sourcePost:            "Исходное сообщение",
		threadReply:           "Ответ в треде",
		goToPost:              "Перейти к сообщению",
		more:                  "и ещё %d",
	}
}

func (m messages) plural(value int, forms [3]string) string {
	if m.language == "en" {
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

func (m messages) enabledUsersHeader(count int) string {
	return fmt.Sprintf(m.adminEnabledHeader, count)
}

func (m messages) userVerb(count int) string {
	if m.plural(count, m.userForms) == m.userForms[0] {
		return m.singularUserVerb
	}
	return m.pluralUserVerb
}
