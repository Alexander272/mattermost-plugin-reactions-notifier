package settings

import "errors"

// New creates the settings manager using the Mattermost API and callbacks
// provided by the host plugin.
func New(deps Dependencies) (*Manager, error) {
	if deps.API == nil {
		return nil, errors.New("settings API is required")
	}
	return &Manager{deps: deps}, nil
}

func (m *Manager) text() Text {
	if m.deps.Text == nil {
		return Text{}
	}
	return m.deps.Text()
}

func (m *Manager) textFor(userID string) Text {
	if m.deps.TextForUser != nil {
		return m.deps.TextForUser(userID)
	}
	return m.text()
}

func (m *Manager) logError(message string, keyValuePairs ...any) {
	if m.deps.LogError != nil {
		m.deps.LogError(message, keyValuePairs...)
	}
}

func (m *Manager) defaultEnabled() bool {
	return m.deps.DefaultEnabled != nil && m.deps.DefaultEnabled()
}

func (m *Manager) onboardingEnabled() bool {
	return m.deps.SendOnboarding != nil && m.deps.SendOnboarding()
}

// ImportantFilterAllowed reports the administrator gate for the
// important-only filter feature. A nil callback (tests, partial wiring)
// means the feature is off, matching the plugin default.
func (m *Manager) ImportantFilterAllowed() bool {
	return m.deps.ImportantFilterAllowed != nil && m.deps.ImportantFilterAllowed()
}

func (m *Manager) signalEmojis() string {
	if m.deps.SignalEmojis != nil {
		return m.deps.SignalEmojis()
	}
	return ""
}
