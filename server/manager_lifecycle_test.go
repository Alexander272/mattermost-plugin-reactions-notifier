package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/sechexx/mattermost-plugin-reactions-notifier/server/notifications"
)

func TestEnsureSettingsManagerIsSafeForConcurrentCalls(t *testing.T) {
	t.Parallel()

	p := &Plugin{api: &fakeMattermostAPI{kv: map[string][]byte{}}, botID: "bot-id"}
	const callers = 64
	var wait sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			errs <- p.ensureSettingsManager()
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("ensureSettingsManager() error = %v", err)
		}
	}
	if p.settingsManagerSnapshot() == nil {
		t.Fatal("settings manager was not initialized")
	}
}

func TestOnDeactivateDoesNotRecreateReactionManager(t *testing.T) {
	t.Parallel()

	api := reactionTestAPI()
	p := &Plugin{api: api, botID: "bot-id", siteURL: testSiteURL}
	newTestReactionManager(t, p, time.Hour, time.Hour)
	manager := p.reactionManagerSnapshot()
	if manager == nil {
		t.Fatal("reaction manager was not initialized")
	}
	if err := p.OnDeactivate(); err != nil {
		t.Fatalf("OnDeactivate() error = %v", err)
	}
	if err := p.notifyReaction(&model.Reaction{PostId: testPostID, UserId: "reactor-id", EmojiName: "fire"}); err == nil {
		t.Fatal("notifyReaction() after deactivation error = nil, want not-activated error")
	}
	if got := p.reactionManagerSnapshot(); got != manager {
		t.Fatal("reaction manager was replaced after deactivation")
	}
}

func TestEnsureReactionManagerIsSafeForConcurrentCalls(t *testing.T) {
	t.Parallel()

	p := &Plugin{api: reactionTestAPI(), botID: "bot-id", siteURL: testSiteURL}
	if err := p.ensureSettingsManager(); err != nil {
		t.Fatalf("ensureSettingsManager() error = %v", err)
	}

	const callers = 64
	var wait sync.WaitGroup
	managers := make(chan *notifications.Manager, callers)
	errs := make(chan error, callers)
	for range callers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			manager, err := p.ensureReactionManager()
			if err != nil {
				errs <- err
				return
			}
			managers <- manager
		}()
	}
	wait.Wait()
	close(managers)
	close(errs)
	for err := range errs {
		t.Fatalf("ensureReactionManager() error = %v", err)
	}

	var first *notifications.Manager
	for manager := range managers {
		if first == nil {
			first = manager
			continue
		}
		if manager != first {
			t.Fatal("concurrent initialization returned multiple reaction managers")
		}
	}
	if first == nil {
		t.Fatal("reaction manager was not initialized")
	}
	defer first.Close()
}

func TestFailedActivationClosesReactionManager(t *testing.T) {
	t.Parallel()

	api := &fakeMattermostAPI{botID: "bot-id", config: testConfig(), kv: map[string][]byte{}}
	p := &Plugin{api: api}
	p.startOnboarding = func(context.Context) (scheduledJob, error) {
		return nil, errors.New("scheduler unavailable")
	}
	if err := p.OnActivate(); err == nil {
		t.Fatal("OnActivate() error = nil, want onboarding scheduler error")
	}
	manager := p.reactionManagerSnapshot()
	if manager == nil {
		t.Fatal("reaction manager was not created before onboarding failed")
	}
	if _, ok := manager.Reserve(&model.Reaction{PostId: testPostID, UserId: "user-id", EmojiName: "fire"}); ok {
		t.Fatal("reaction manager accepted a reservation after failed activation")
	}
}
