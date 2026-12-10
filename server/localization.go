package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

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
	settingsButton        string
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
	pauseButton           string
	unpauseButton         string
	pauseSetFormat        string
	pauseCleared          string
	pauseInvalid          string
	pausedStatusFormat    string
	filterSignalButton    string
	filterAllButton       string
	filterSignalSet       string
	filterAllSet          string
	filterSignalState     string
	filterAllState        string
	invalidFilterFormat   string
	filterUnavailable     string
	previewButtonOff      string
	previewButtonChannels string
	previewButtonAll      string
	previewStateOff       string
	previewStateChannels  string
	previewStateAll       string
	previewSetFormat      string
	invalidPreviewFormat  string
	mutePostButton        string
	unmutePostButton      string
	postMuted             string
	postUnmuted           string
	durationMinutes       string
	durationHours         string
	durationDays          string
	signalEmojis          string
}

func currentMessages() messages {
	return messagesFor(buildLanguage)
}

// messagesForUserLocale maps a Mattermost user locale to a supported
// language; unsupported locales fall back to the build language.
func messagesForUserLocale(locale string) messages {
	switch {
	case strings.HasPrefix(strings.ToLower(locale), "en"):
		return messagesFor("en")
	case strings.HasPrefix(strings.ToLower(locale), "ru"):
		return messagesFor("ru")
	default:
		return currentMessages()
	}
}

// messagesForUser resolves localized texts by the user's Mattermost locale,
// falling back to the build language when the user cannot be loaded.
func (p *Plugin) messagesForUser(userID string) messages {
	api := p.effectiveAPI()
	if api == nil || userID == "" {
		return currentMessages()
	}
	user, appErr := api.GetUser(userID)
	if appErr != nil || user == nil {
		return currentMessages()
	}
	return messagesForUserLocale(user.Locale)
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
			settingsButton:        "Settings",
			singleReaction:        "@%s reacted with :%s: to your post",
			sameUserReactions:     "@%s reacted with %s to your post",
			multipleReactions:     "%d %s %s %d %s to your post: %s",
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
				"`/reactions mute 8h` — pause notifications (5m to 168h), `unmute` to resume\n" +
				"`/reactions filter signal|all` — only important reactions or all reactions\n" +
				"`/reactions preview off|channels|all` — quote the reacted-to post: never, in channels only, or everywhere (within the admin limit)\n" +
				"`/reactions stats` — (system admins) list users with notifications enabled",
			commandStatusFormat:   "Reaction notifications: **%s**. Presence mode: **%s**. Emoji filter: **%s**. Message preview: **%s**.",
			commandUnknownFormat:  "Unknown subcommand: %s. Try `/reactions help`.",
			commandNoPermission:   "This command requires the Manage System permission.",
			commandStatsSent:      "The list of users with notifications enabled was sent to your direct messages with the Reactions bot.",
			commandUnavailable:    "Reactions notifications are unavailable right now. Please try again later.",
			stateEnabled:          "enabled",
			stateDisabled:         "disabled",
			presenceAlways:        "always",
			presenceAwayOnly:      "only when away or offline",
			presenceAlwaysSet:     "Notifications will be sent regardless of your status.",
			presenceAwaySet:       "Notifications will be sent only when your status is away, do-not-disturb or offline.",
			presenceButtonAway:    "Only when away",
			presenceButtonAlways:  "Notify always",
			settingsCardText:      "When enabled, I'll send you a direct message when someone reacts to your posts. Changes apply immediately when you press the buttons below.",
			commandSettingsSent:   "The settings card was sent to your direct conversation with the Reactions bot.",
			pauseButton:           "Pause for 2 hours",
			unpauseButton:         "Resume notifications",
			pauseSetFormat:        "Notifications paused for %s. They will resume automatically.",
			pauseCleared:          "Notification pause cleared.",
			pauseInvalid:          "Invalid pause duration. Use a value between 5m and 168h, for example `/reactions mute 8h`.",
			pausedStatusFormat:    "Status: paused (%s left).",
			filterSignalButton:    "Important reactions only",
			filterAllButton:       "All reactions",
			filterSignalSet:       "Only important reactions will be notified.",
			filterAllSet:          "All reactions will be notified.",
			filterSignalState:     "important only",
			filterAllState:        "all",
			invalidFilterFormat:   "Invalid filter: %s. Use `/reactions filter all` or `/reactions filter signal`.",
			filterUnavailable:     "The important-only filter is disabled by this server's administrator.",
			previewButtonOff:      "Text preview: off",
			previewButtonChannels: "Text preview: channels only",
			previewButtonAll:      "Text preview: everywhere",
			previewStateOff:       "off",
			previewStateChannels:  "channels only",
			previewStateAll:       "everywhere incl. direct chats",
			previewSetFormat:      "Message text preview: %s.",
			invalidPreviewFormat:  "Invalid preview scope: %s. Use `/reactions preview off|channels|all`.",
			mutePostButton:        "Stop following this post",
			unmutePostButton:      "Follow this post again",
			postMuted:             "Notifications for this post are disabled for 7 days.",
			postUnmuted:           "Notifications for this post are enabled again.",
			durationMinutes:       "%d min",
			durationHours:         "%d h",
			durationDays:          "%d d",
			signalEmojis:          settings.DefaultSignalEmojis,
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
		settingsButton:        "Настройки",
		singleReaction:        "@%s поставил реакцию :%s: на ваше сообщение",
		sameUserReactions:     "@%s поставил реакции %s на ваше сообщение",
		multipleReactions:     "%d %s %s %d %s на ваше сообщение: %s",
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
			"`/reactions mute 8h` — пауза уведомлений (от 5m до 168h), `unmute` — возобновить\n" +
			"`/reactions filter signal|all` — только важные реакции или все реакции\n" +
			"`/reactions preview off|channels|all` — цитировать сообщение с реакцией: никогда, только в каналах или везде (в пределах лимита администратора)\n" +
			"`/reactions stats` — (системным администраторам) список пользователей с включёнными уведомлениями",
		commandStatusFormat:   "Уведомления о реакциях: **%s**. Режим присутствия: **%s**. Фильтр реакций: **%s**. Превью текста: **%s**.",
		commandUnknownFormat:  "Неизвестная подкоманда: %s. Попробуйте `/reactions help`.",
		commandNoPermission:   "Для этой команды нужно право Manage System.",
		commandStatsSent:      "Список пользователей с включёнными уведомлениями отправлен вам в личные сообщения с ботом Reactions.",
		commandUnavailable:    "Уведомления о реакциях сейчас недоступны. Попробуйте позже.",
		stateEnabled:          "включены",
		stateDisabled:         "выключены",
		presenceAlways:        "всегда",
		presenceAwayOnly:      "только когда вас нет онлайн",
		presenceAlwaysSet:     "Уведомления будут приходить независимо от вашего статуса.",
		presenceAwaySet:       "Уведомления будут приходить только когда ваш статус — «нет на месте», «не беспокоить» или «не в сети».",
		presenceButtonAway:    "Только когда меня нет онлайн",
		presenceButtonAlways:  "Уведомлять всегда",
		settingsCardText:      "Когда уведомления включены, я буду писать вам в личные сообщения, когда кто-то отреагирует на ваши сообщения. Все изменения применяются сразу после нажатия кнопок ниже.",
		commandSettingsSent:   "Карточка настроек отправлена вам в личные сообщения с ботом Reactions.",
		pauseButton:           "Пауза на 2 часа",
		unpauseButton:         "Возобновить уведомления",
		pauseSetFormat:        "Уведомления поставлены на паузу на %s. Они возобновятся автоматически.",
		pauseCleared:          "Пауза уведомлений снята.",
		pauseInvalid:          "Некорректная длительность паузы. Укажите значение от 5m до 168h, например `/reactions mute 8h`.",
		pausedStatusFormat:    "Статус: пауза (осталось %s).",
		filterSignalButton:    "Только важные реакции",
		filterAllButton:       "Все реакции",
		filterSignalSet:       "Будут приходить уведомления только о важных реакциях.",
		filterAllSet:          "Будут приходить уведомления обо всех реакциях.",
		filterSignalState:     "только важные",
		filterAllState:        "все",
		invalidFilterFormat:   "Некорректный фильтр: %s. Используйте `/reactions filter all` или `/reactions filter signal`.",
		filterUnavailable:     "Фильтр «только важные реакции» отключён администратором сервера.",
		previewButtonOff:      "Превью текста: выключено",
		previewButtonChannels: "Превью текста: только каналы",
		previewButtonAll:      "Превью текста: везде",
		previewStateOff:       "выключено",
		previewStateChannels:  "только каналы",
		previewStateAll:       "везде, включая личные чаты",
		previewSetFormat:      "Превью текста сообщений: %s.",
		invalidPreviewFormat:  "Некорректный режим превью: %s. Используйте `/reactions preview off|channels|all`.",
		mutePostButton:        "Не следить за этим постом",
		unmutePostButton:      "Снова следить за этим постом",
		postMuted:             "Уведомления для этого поста отключены на 7 дней.",
		postUnmuted:           "Уведомления для этого поста снова включены.",
		durationMinutes:       "%d мин",
		durationHours:         "%d ч",
		durationDays:          "%d дн.",
		signalEmojis:          settings.DefaultSignalEmojis,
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

// previewState renders an effective preview scope for status lines and
// confirmations.
func (m messages) previewState(scope string) string {
	switch settings.NormalizePreviewScope(scope) {
	case settings.PreviewScopeAll:
		return m.previewStateAll
	case settings.PreviewScopeChannels:
		return m.previewStateChannels
	default:
		return m.previewStateOff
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

// formatDuration renders a remaining pause duration relative and
// timezone-independent (for example "1 h 45 min"), instead of an
// absolute server-local clock time.
func (m messages) formatDuration(d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	if minutes <= 0 {
		return fmt.Sprintf(m.durationMinutes, 0)
	}
	if minutes%1440 == 0 {
		return fmt.Sprintf(m.durationDays, minutes/1440)
	}
	hours := minutes / 60
	mins := minutes % 60
	if hours == 0 {
		return fmt.Sprintf(m.durationMinutes, mins)
	}
	if mins == 0 {
		return fmt.Sprintf(m.durationHours, hours)
	}
	return fmt.Sprintf(m.durationHours, hours) + " " + fmt.Sprintf(m.durationMinutes, mins)
}
