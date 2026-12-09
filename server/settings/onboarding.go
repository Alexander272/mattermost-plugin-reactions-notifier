package settings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

type backgroundJob struct {
	done chan struct{}
}

func (j *backgroundJob) Close() error {
	<-j.done
	return nil
}

// StartOnboardingReconciler periodically sends the settings card to existing
// users, coordinating the job across plugin instances with a cluster mutex.
func (m *Manager) StartOnboardingReconciler(ctx context.Context) (ScheduledJob, error) {
	if m.deps.NewMutex == nil {
		return nil, errors.New("onboarding mutex factory is required")
	}
	mutex, err := m.deps.NewMutex("onboard_users")
	if err != nil {
		return nil, fmt.Errorf("create onboarding mutex: %w", err)
	}
	job := &backgroundJob{done: make(chan struct{})}
	go func() {
		defer close(job.done)
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if err := m.reconcileExistingUsers(ctx, mutex); err != nil && !errors.Is(err, context.Canceled) {
				m.logError("Failed to onboard existing users", "error", err.Error())
			}
			timer.Reset(onboardingPollInterval)
		}
	}()
	return job, nil
}

func (m *Manager) reconcileExistingUsers(ctx context.Context, mutex CancellableMutex) error {
	if !m.onboardingEnabled() {
		return nil
	}
	if err := mutex.LockWithContext(ctx); err != nil {
		return err
	}
	defer mutex.Unlock()

	lastRunValue, appErr := m.deps.API.KVGet(OnboardingLastRunKey)
	if appErr != nil {
		return fmt.Errorf("get onboarding last run: %w", appErr)
	}
	if lastRun, err := strconv.ParseInt(string(lastRunValue), 10, 64); err == nil && time.Since(time.UnixMilli(lastRun)) < onboardingRunInterval {
		return nil
	}
	if err := m.onboardExistingUsers(ctx); err != nil {
		return err
	}
	if appErr := m.deps.API.KVSet(OnboardingLastRunKey, []byte(strconv.FormatInt(time.Now().UnixMilli(), 10))); appErr != nil {
		return fmt.Errorf("save onboarding last run: %w", appErr)
	}
	return nil
}

func (m *Manager) onboardExistingUsers(ctx context.Context) error {
	ticker := time.NewTicker(onboardingSendInterval)
	defer ticker.Stop()
	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		users, appErr := m.deps.API.GetUsers(&model.UserGetOptions{Page: page, PerPage: OnboardingPageSize, Active: true})
		if appErr != nil {
			return fmt.Errorf("get active users page %d: %w", page, appErr)
		}
		for _, user := range users {
			if !ShouldOnboard(user) {
				continue
			}
			marker, appErr := m.deps.API.KVGet(OnboardingKeyPrefix + user.Id)
			if appErr != nil {
				m.logError("Failed to check onboarding marker", "user_id", user.Id, "error", appErr.Error())
				continue
			}
			if len(marker) != 0 {
				continue
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
			if err := m.SendOnboarding(user); err != nil {
				m.logError("Failed to send onboarding message", "user_id", user.Id, "error", err.Error())
			}
		}
		if len(users) < OnboardingPageSize {
			return nil
		}
	}
}

// OnboardExistingUsers sends the settings card to eligible existing users.
// It is exposed so the host plugin can trigger a reconciliation directly when
// needed; the regular background path uses the same implementation.
func (m *Manager) OnboardExistingUsers(ctx context.Context) error {
	return m.onboardExistingUsers(ctx)
}

// ShouldOnboard filters users eligible for the initial settings card.
func ShouldOnboard(user *model.User) bool {
	return user != nil && user.Id != "" && user.DeleteAt == 0 && !user.IsBot && !user.IsRemote()
}

// SendOnboarding claims an idempotency marker and delivers the settings card.
func (m *Manager) SendOnboarding(user *model.User) error {
	if !m.onboardingEnabled() {
		return nil
	}
	if !ShouldOnboard(user) {
		return errors.New("onboarding user has no id")
	}

	markerKey := OnboardingKeyPrefix + user.Id
	lease := []byte("sending_" + model.NewId())
	claimed, appErr := m.deps.API.KVSetWithOptions(markerKey, lease, model.PluginKVSetOptions{
		Atomic: true, OldValue: nil, ExpireInSeconds: 300,
	})
	if appErr != nil {
		return fmt.Errorf("claim onboarding marker: %w", appErr)
	}
	if !claimed {
		return nil
	}
	sent := false
	defer func() {
		if !sent {
			_, _ = m.deps.API.KVCompareAndDelete(markerKey, lease)
		}
	}()

	if _, err := m.NotificationsEnabled(user.Id); err != nil {
		return err
	}
	directChannel, appErr := m.deps.API.GetDirectChannel(m.deps.BotID, user.Id)
	if appErr != nil {
		return fmt.Errorf("get onboarding direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return errors.New("onboarding direct channel has no id")
	}
	onboardingPost := m.BuildSettingsPost(user.Id)
	onboardingPost.ChannelId = directChannel.Id
	if _, appErr = m.deps.API.CreatePost(onboardingPost); appErr != nil {
		return fmt.Errorf("create onboarding post: %w", appErr)
	}
	stored, appErr := m.deps.API.KVCompareAndSet(markerKey, lease, []byte("sent"))
	if appErr != nil {
		return fmt.Errorf("save onboarding marker: %w", appErr)
	}
	if !stored {
		return errors.New("onboarding marker changed while sending")
	}
	sent = true
	return nil
}
