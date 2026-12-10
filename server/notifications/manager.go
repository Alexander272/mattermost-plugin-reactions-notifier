// Package notifications implements reaction aggregation and delivery for the
// Mattermost Reactions plugin. It has no dependency on the plugin's main package.
package notifications

import (
	"errors"
	"sync"
	"time"
)

// Manager owns timers, pending reaction batches and asynchronous sends.
type Manager struct {
	deps     Dependencies
	debounce time.Duration
	maxWait  time.Duration
	mu       sync.Mutex
	batches  map[string]*batch
	inflight map[uint64]*batch
	closed   bool
	sending  sync.WaitGroup
	nextID   uint64
}

// New creates a manager and validates its dependencies.
func New(deps Dependencies) (*Manager, error) {
	if deps.API == nil {
		return nil, errors.New("notifications: Mattermost API is required")
	}
	if deps.NotificationsEnabled == nil || deps.PresenceAllows == nil || deps.PauseAllows == nil ||
		deps.IsPostMuted == nil || deps.ChannelAllowsNotifications == nil || deps.ThreadAllows == nil ||
		deps.SourceChannelType == nil || deps.IncludeMessagePreview == nil ||
		deps.NotificationActions == nil || deps.LocalizedText == nil {
		return nil, errors.New("notifications: one or more required callbacks are nil")
	}
	if deps.Debounce <= 0 {
		deps.Debounce = DefaultDebounce
	}
	if deps.MaxWait <= 0 {
		deps.MaxWait = DefaultMaxWait
	}
	return &Manager{deps: deps, debounce: deps.Debounce, maxWait: deps.MaxWait,
		batches: make(map[string]*batch), inflight: make(map[uint64]*batch)}, nil
}

// Reservation identifies a reserved but not yet confirmed reaction.
type Reservation struct{ value reservation }

func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, b := range m.batches {
		if b.timer != nil {
			b.timer.Stop()
		}
	}
	m.batches = nil
	m.inflight = nil
	m.mu.Unlock()
	m.sending.Wait()
}
func (m *Manager) localizedTextFor(userID string) Text {
	if m.deps.LocalizedTextForUser != nil {
		return m.deps.LocalizedTextForUser(userID)
	}
	return m.deps.LocalizedText()
}

func (m *Manager) log(message string, fields ...any) {
	if m.deps.LogError != nil {
		m.deps.LogError(message, fields...)
	}
}
