package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi/cluster"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/notifications"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

const (
	pluginID          = "reactions-notifier"
	botUsername       = "reactions"
	botDisplayName    = "Reactions"
	adminStatsCommand = "getuserspls"
	slashCommand      = "reactions"
)

type mattermostAPI interface {
	EnsureBotUser(bot *model.Bot) (string, error)
	GetConfig() *model.Config
	GetPost(postID string) (*model.Post, *model.AppError)
	GetChannel(channelID string) (*model.Channel, *model.AppError)
	GetChannelMember(channelID, userID string) (*model.ChannelMember, *model.AppError)
	GetThreadFollowers(threadID string) ([]string, *model.AppError)
	GetUser(userID string) (*model.User, *model.AppError)
	GetUsers(options *model.UserGetOptions) ([]*model.User, *model.AppError)
	GetUserStatus(userID string) (*model.Status, *model.AppError)
	GetDirectChannel(userID1, userID2 string) (*model.Channel, *model.AppError)
	CreatePost(post *model.Post) (*model.Post, *model.AppError)
	HasPermissionTo(userID string, permission *model.Permission) bool
	LoadPluginConfiguration(dest any) error
	RegisterCommand(command *model.Command) error
	KVGet(key string) ([]byte, *model.AppError)
	KVSet(key string, value []byte) *model.AppError
	KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError)
	KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError)
	KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError)
}

type scheduledJob = settings.ScheduledJob

type onboardingStarter func(ctx context.Context) (settings.ScheduledJob, error)

type Plugin struct {
	plugin.MattermostPlugin

	api     mattermostAPI
	botID   string
	siteURL string

	onboardingCancel context.CancelFunc
	onboardingJob    scheduledJob
	startOnboarding  onboardingStarter
	reactions        *notifications.Manager
	settingsManager  *settings.Manager

	lifecycleMu    sync.Mutex
	managerMu      sync.RWMutex
	activating     bool
	deactivated    bool
	settingsMu     sync.RWMutex
	settings       pluginSettings
	settingsLoaded bool
}

func (p *Plugin) settingsManagerSnapshot() *settings.Manager {
	p.managerMu.RLock()
	defer p.managerMu.RUnlock()
	return p.settingsManager
}

func (p *Plugin) reactionManagerSnapshot() *notifications.Manager {
	p.managerMu.RLock()
	defer p.managerMu.RUnlock()
	return p.reactions
}

// runtimeSnapshot returns the fields that identify the active Mattermost
// plugin runtime. Callers must use the returned values rather than reading
// api/botID/siteURL while activation or deactivation can run concurrently.
func (p *Plugin) runtimeSnapshot() (mattermostAPI, string, string, bool) {
	p.managerMu.RLock()
	defer p.managerMu.RUnlock()
	return p.api, p.botID, p.siteURL, !p.activating && !p.deactivated
}

func (p *Plugin) installReactionManager(manager *notifications.Manager) {
	p.managerMu.Lock()
	p.reactions = manager
	p.managerMu.Unlock()
}

func (p *Plugin) ensureSettingsManager() error {
	p.managerMu.Lock()
	defer p.managerMu.Unlock()
	if p.deactivated || p.activating {
		return errors.New("plugin is not ready")
	}
	if p.settingsManager != nil {
		return nil
	}
	manager, err := settings.New(p.settingsDependencies())
	if err != nil {
		return err
	}
	p.settingsManager = manager
	return nil
}

func (p *Plugin) ensureReactionManager() (*notifications.Manager, error) {
	p.managerMu.Lock()
	defer p.managerMu.Unlock()
	if p.deactivated || p.activating {
		return nil, errors.New("plugin is not ready")
	}
	if p.reactions != nil {
		return p.reactions, nil
	}
	if p.settingsManager == nil {
		return nil, errors.New("settings manager is not initialized")
	}
	manager, err := notifications.New(p.notificationDependenciesFor(p.settingsManager))
	if err != nil {
		return nil, err
	}
	p.reactions = manager
	return manager, nil
}

func (p *Plugin) settingsDependencies() settings.Dependencies {
	return settings.Dependencies{
		API: p.api, BotID: p.botID, PluginID: pluginID,
		DefaultEnabled: func() bool { return p.getPluginSettings().DefaultEnabled },
		SignalEmojis:   func() string { return p.getPluginSettings().SignalEmojis },
		SendOnboarding: func() bool { return p.getPluginSettings().SendOnboarding },
		MessagePreviewCeiling: func() string {
			return p.getPluginSettings().MessagePreviewScope
		},
		ImportantFilterAllowed: func() bool {
			return p.getPluginSettings().AllowImportantFilter
		},
		CollapsedThreadsDisabled: func() bool {
			api := p.effectiveAPI()
			if api == nil {
				return false
			}
			config := api.GetConfig()
			return config != nil && config.ServiceSettings.CollapsedThreads != nil &&
				*config.ServiceSettings.CollapsedThreads == model.CollapsedThreadsDisabled
		},
		NewMutex: func(name string) (settings.CancellableMutex, error) {
			if p.API == nil {
				return nil, errors.New("Mattermost plugin API is not initialized")
			}
			return cluster.NewMutex(p.API, name)
		},
		Text: func() settings.Text { return settingsTextFromMessages(currentMessages()) },
		TextForUser: func(userID string) settings.Text {
			return settingsTextFromMessages(p.messagesForUser(userID))
		},
		LogError: func(message string, keyValuePairs ...any) {
			if p.API != nil {
				p.API.LogError(message, keyValuePairs...)
			}
		},
	}
}

func settingsTextFromMessages(m messages) settings.Text {
	return settings.Text{
		DisableButton: m.disableButton, EnableButton: m.enableButton,
		SettingsButton: m.settingsButton, SettingsCardSent: m.commandSettingsSent,
		PresenceButtonAway: m.presenceButtonAway, PresenceButtonAlways: m.presenceButtonAlways,
		PauseButton: m.pauseButton, UnpauseButton: m.unpauseButton,
		FilterSignalButton: m.filterSignalButton, FilterAllButton: m.filterAllButton,
		MutePostButton: m.mutePostButton, UnmutePostButton: m.unmutePostButton,
		SettingsCardText: m.settingsCardText, PausedStatusFormat: m.pausedStatusFormat,
		StatusFormat: m.commandStatusFormat, StateEnabled: m.stateEnabled, StateDisabled: m.stateDisabled,
		PresenceAlwaysState: m.presenceAlways, PresenceAwayOnlyState: m.presenceAwayOnly,
		FilterSignalState: m.filterSignalState, FilterAllState: m.filterAllState,
		PreviewButtonOff: m.previewButtonOff, PreviewButtonChannels: m.previewButtonChannels,
		PreviewButtonAll: m.previewButtonAll, PreviewStateOff: m.previewStateOff,
		PreviewStateChannels: m.previewStateChannels, PreviewStateAll: m.previewStateAll,
		PreviewSetFormat: m.previewSetFormat, FilterUnavailable: m.filterUnavailable,
		FilterSignalSet: m.filterSignalSet, NotificationsDisabled: m.notificationsDisabled,
		NotificationsEnabled: m.notificationsEnabled, PresenceAwaySet: m.presenceAwaySet,
		PresenceAlwaysSet: m.presenceAlwaysSet, PauseCleared: m.pauseCleared,
		PauseSetFormat: m.pauseSetFormat, FilterAllSet: m.filterAllSet,
		PostMuted: m.postMuted, PostUnmuted: m.postUnmuted,
		AdminStatsError: m.adminStatsError, AdminEnabledHeader: m.adminEnabledHeader,
		AdminEmptyList: m.adminEmptyList, AdminContinue: m.adminContinue,
		DurationMinutes: m.durationMinutes, DurationHours: m.durationHours, DurationDays: m.durationDays,
		SignalEmojis: m.signalEmojis,
	}
}

func (p *Plugin) OnActivate() (activationErr error) {
	p.lifecycleMu.Lock()
	defer p.lifecycleMu.Unlock()

	p.managerMu.Lock()
	p.activating = true
	p.deactivated = false
	if p.api == nil {
		p.api = p.API
	}
	api := p.api
	p.managerMu.Unlock()
	activated := false
	defer func() {
		var manager *notifications.Manager
		p.managerMu.Lock()
		p.activating = false
		if !activated {
			p.deactivated = true
			manager = p.reactions
		}
		p.managerMu.Unlock()
		if manager != nil {
			manager.Close()
		}
	}()
	if api == nil {
		return errors.New("Mattermost API is not initialized")
	}

	if err := p.loadPluginSettings(); err != nil {
		return err
	}

	config := api.GetConfig()
	if config == nil || config.ServiceSettings.SiteURL == nil || strings.TrimSpace(*config.ServiceSettings.SiteURL) == "" {
		return errors.New("Mattermost SiteURL is not configured")
	}
	p.managerMu.Lock()
	p.siteURL = strings.TrimRight(strings.TrimSpace(*config.ServiceSettings.SiteURL), "/")
	p.managerMu.Unlock()

	botID, err := api.EnsureBotUser(&model.Bot{
		Username:    botUsername,
		DisplayName: botDisplayName,
		Description: currentMessages().botDescription,
	})
	if err != nil {
		return fmt.Errorf("ensure reactions bot: %w", err)
	}

	p.managerMu.Lock()
	p.botID = botID
	settingsManager, err := settings.New(p.settingsDependencies())
	if err == nil {
		p.settingsManager = settingsManager
	}
	p.managerMu.Unlock()
	if err != nil {
		return fmt.Errorf("initialize settings manager: %w", err)
	}
	if err := api.RegisterCommand(&model.Command{
		CreatorId:        botID,
		Trigger:          slashCommand,
		AutoComplete:     true,
		AutoCompleteDesc: currentMessages().commandDescription,
		AutoCompleteHint: "[on|off|away|online|mute|unmute|filter|status|help|stats]",
	}); err != nil {
		return fmt.Errorf("register /%s command: %w", slashCommand, err)
	}
	manager, err := notifications.New(p.notificationDependenciesFor(settingsManager))
	if err != nil {
		return fmt.Errorf("initialize reaction notifications: %w", err)
	}
	p.managerMu.Lock()
	p.reactions = manager
	p.managerMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	p.onboardingCancel = cancel
	start := p.startOnboarding
	if start == nil {
		start = settingsManager.StartOnboardingReconciler
	}
	job, err := start(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("schedule user onboarding: %w", err)
	}
	p.onboardingJob = job
	activated = true
	return nil
}

func (p *Plugin) OnDeactivate() error {
	p.lifecycleMu.Lock()
	defer p.lifecycleMu.Unlock()

	if p.onboardingCancel != nil {
		p.onboardingCancel()
	}
	p.managerMu.Lock()
	p.deactivated = true
	manager := p.reactions
	p.managerMu.Unlock()
	if manager != nil {
		manager.Close()
	}
	if p.onboardingJob != nil {
		return p.onboardingJob.Close()
	}
	return nil
}
