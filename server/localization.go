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
	commandDescription    string
	commandHelp           string
	commandStatusFormat   string
	commandUnknownFormat  string
	commandNoPermission   string
	commandStatsSent      string
	commandUnavailable    string
	stateEnabled          string
	stateDisabled         string
	presenceAlways        string
	presenceAwayOnly      string
	presenceAlwaysSet     string
	presenceAwaySet       string
	presenceButtonAway    string
	presenceButtonAlways  string
	settingsCardText      string
	commandSettingsSent   string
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
			commandDescription:    "Manage reaction notifications for your posts.",
			commandHelp: "Reaction notifications:\n" +
				"`/reactions on` — enable notifications\n" +
				"`/reactions off` — disable notifications\n" +
				"`/reactions away` — notify only when you are away/offline\n" +
				"`/reactions online` — always notify (default)\n" +
				"`/reactions status` — show current settings\n" +
				"`/reactions stats` — (system admins) list users with notifications enabled",
			commandStatusFormat:  "Reaction notifications: **%s**. Presence mode: **%s**.",
			commandUnknownFormat: "Unknown subcommand: %s. Try `/reactions help`.",
			commandNoPermission:  "This command requires the Manage System permission.",
			commandStatsSent:     "The list of users with notifications enabled was sent to your direct messages with the Reactions bot.",
			commandUnavailable:   "Reactions notifications are unavailable right now. Please try again later.",
			stateEnabled:         "enabled",
			stateDisabled:        "disabled",
			presenceAlways:       "always",
			presenceAwayOnly:     "only when away or offline",
			presenceAlwaysSet:    "Notifications will be sent regardless of your status.",
			presenceAwaySet:      "Notifications will be sent only when your status is away, do-not-disturb or offline.",
			presenceButtonAway:   "Only when away",
			presenceButtonAlways: "Notify always",
			settingsCardText:     "When enabled, I'll send you a direct message when someone reacts to your posts. Use the buttons below or the `/reactions` command to change this anytime.",
			commandSettingsSent:  "The settings card was sent to your direct conversation with the Reactions bot.",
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
		commandDescription:    "Управление уведомлениями о реакциях на ваши сообщения.",
		commandHelp: "Уведомления о реакциях:\n" +
			"`/reactions on` — включить уведомления\n" +
			"`/reactions off` — выключить уведомления\n" +
			"`/reactions away` — уведомлять только когда вас нет онлайн\n" +
			"`/reactions online` — уведомлять всегда (по умолчанию)\n" +
			"`/reactions status` — показать текущие настройки\n" +
			"`/reactions stats` — (системным администраторам) список пользователей с включёнными уведомлениями",
		commandStatusFormat:  "Уведомления о реакциях: **%s**. Режим присутствия: **%s**.",
		commandUnknownFormat: "Неизвестная подкоманда: %s. Попробуйте `/reactions help`.",
		commandNoPermission:  "Для этой команды нужно право Manage System.",
		commandStatsSent:     "Список пользователей с включёнными уведомлениями отправлен вам в личные сообщения с ботом Reactions.",
		commandUnavailable:   "Уведомления о реакциях сейчас недоступны. Попробуйте позже.",
		stateEnabled:         "включены",
		stateDisabled:        "выключены",
		presenceAlways:       "всегда",
		presenceAwayOnly:     "только когда вас нет онлайн",
		presenceAlwaysSet:    "Уведомления будут приходить независимо от вашего статуса.",
		presenceAwaySet:      "Уведомления будут приходить только когда ваш статус — «нет на месте», «не беспокоить» или «не в сети».",
		presenceButtonAway:   "Только когда меня нет онлайн",
		presenceButtonAlways: "Уведомлять всегда",
		settingsCardText:     "Когда уведомления включены, я буду писать вам в личные сообщения, когда кто-то отреагирует на ваши сообщения. Кнопки ниже или команда `/reactions` позволяют изменить это в любой момент.",
		commandSettingsSent:  "Карточка настроек отправлена вам в личные сообщения с ботом Reactions.",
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
