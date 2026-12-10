package main

import (
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/settings"
)

// pluginSettings mirrors the settings_schema declared in plugin.json /
// plugin.rus.json. Keys must match the schema "key" values exactly.
type pluginSettings struct {
	DefaultEnabled       bool   `json:"DefaultEnabled"`
	AllowDirectMessages  bool   `json:"AllowDirectMessages"`
	MessagePreviewScope  string `json:"MessagePreviewScope"`
	AllowImportantFilter bool   `json:"AllowImportantFilter"`
	SendOnboarding       bool   `json:"SendOnboarding"`
	SignalEmojis         string `json:"SignalEmojis"`
}

func defaultPluginSettings() pluginSettings {
	return pluginSettings{
		AllowDirectMessages: true,
		MessagePreviewScope: settings.PreviewScopeOff,
	}
}

func (p *Plugin) effectiveAPI() mattermostAPI {
	api, _, _, _ := p.runtimeSnapshot()
	if api != nil {
		return api
	}
	return p.API
}

func (p *Plugin) getPluginSettings() pluginSettings {
	p.settingsMu.RLock()
	defer p.settingsMu.RUnlock()
	if !p.settingsLoaded {
		return defaultPluginSettings()
	}
	return p.settings
}

func (p *Plugin) setPluginSettings(settings pluginSettings) {
	p.settingsMu.Lock()
	defer p.settingsMu.Unlock()
	p.settings = settings
	p.settingsLoaded = true
}

// loadPluginSettings (re)reads the plugin configuration from the System
// Console settings. It is called from OnActivate (p.api points at the real
// plugin API there) and from OnConfigurationChange.
func (p *Plugin) loadPluginSettings() error {
	settings := defaultPluginSettings()
	if api := p.effectiveAPI(); api != nil {
		if err := api.LoadPluginConfiguration(&settings); err != nil {
			return fmt.Errorf("load plugin settings: %w", err)
		}
	}
	p.setPluginSettings(settings)
	return nil
}

// OnConfigurationChange reloads plugin settings when an administrator
// changes them in the System Console, without requiring a restart.
func (p *Plugin) OnConfigurationChange() error {
	if err := p.loadPluginSettings(); err != nil {
		if p.API != nil {
			p.API.LogError("Failed to reload plugin settings", "error", err.Error())
		}
		return err
	}
	return nil
}

// sourceChannelType returns the type of the channel a post belongs to.
// An empty type means "unknown" (empty channel ID or lookup failure);
// callers must treat unknown as private for preview purposes.
func (p *Plugin) sourceChannelType(channelID string) model.ChannelType {
	if channelID == "" {
		return ""
	}
	api, _, _, _ := p.runtimeSnapshot()
	if api == nil {
		return ""
	}
	channel, appErr := api.GetChannel(channelID)
	if appErr != nil || channel == nil {
		return ""
	}
	return channel.Type
}

func isDirectOrGroupChannel(channelType model.ChannelType) bool {
	return channelType == model.ChannelTypeDirect || channelType == model.ChannelTypeGroup
}
