package notifications

import (
	"sync"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
)

type claimTestAPI struct {
	fakeAPI
	mu sync.Mutex
	kv map[string][]byte
}

func (a *claimTestAPI) KVSetWithOptions(key string, value []byte, options model.PluginKVSetOptions) (bool, *model.AppError) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.kv == nil {
		a.kv = make(map[string][]byte)
	}
	if options.Atomic && options.OldValue == nil {
		if _, exists := a.kv[key]; exists {
			return false, nil
		}
	}
	a.kv[key] = append([]byte(nil), value...)
	return true, nil
}

func (a *claimTestAPI) KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if string(a.kv[key]) != string(oldValue) {
		return false, nil
	}
	delete(a.kv, key)
	return true, nil
}

func newClaimTestManager(t *testing.T, api API) *Manager {
	t.Helper()
	manager, err := New(Dependencies{
		API: api, BotID: "bot-id", SiteURL: "https://chat.example.com",
		NotificationsEnabled:       func(string) (bool, error) { return true, nil },
		PresenceAllows:             func(string) (bool, error) { return true, nil },
		PauseAllows:                func(string) (bool, error) { return true, nil },
		IsPostMuted:                func(string, string) (bool, error) { return false, nil },
		ChannelAllowsNotifications: func(string, string, model.ChannelType) (bool, error) { return true, nil },
		ThreadAllows:               func(string, *model.Post) (bool, error) { return true, nil },
		SourceChannelType:          func(string) model.ChannelType { return model.ChannelTypeOpen },
		PreviewScope:               func(string) (string, error) { return PreviewScopeOff, nil },
		NotificationActions:        func(string, string, bool) []*model.PostAction { return nil },
		LocalizedText:              func() Text { return Text{} },
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return manager
}

func TestClaimUnsentReactionsDeduplicatesWithinTTL(t *testing.T) {
	t.Parallel()

	api := &claimTestAPI{kv: map[string][]byte{}}
	manager := newClaimTestManager(t, api)
	defer manager.Close()
	batch := batchSnapshot{
		postID:   "83p9qdr4r3bn9e95c75bh58fke",
		authorID: "author-id",
		reactions: []pendingReaction{
			{UserID: "reactor-id", EmojiName: "fire"},
			{UserID: "reactor-id", EmojiName: "heart"},
		},
	}

	fresh, claims, err := manager.claimUnsentReactions(batch)
	if err != nil {
		t.Fatalf("first claimUnsentReactions() error = %v", err)
	}
	if len(fresh) != 2 || len(claims) != 2 {
		t.Fatalf("first claim fresh=%d claims=%d, want 2/2", len(fresh), len(claims))
	}

	fresh, claims, err = manager.claimUnsentReactions(batch)
	if err != nil {
		t.Fatalf("second claimUnsentReactions() error = %v", err)
	}
	if len(fresh) != 0 || len(claims) != 0 {
		t.Fatalf("second claim fresh=%d claims=%d, want 0/0 (already sent)", len(fresh), len(claims))
	}
}

func TestSentReactionKeyStaysWithinLengthLimit(t *testing.T) {
	t.Parallel()

	postID := "83p9qdr4r3bn9e95c75bh58fke"
	key := sentReactionKey(postID, postID, "white_check_mark")
	if n := len([]rune(key)); n > 50 {
		t.Fatalf("sent reaction key %q has %d runes, want <= 50", key, n)
	}
	if sentReactionKey(postID, postID, "fire") == sentReactionKey(postID, postID, "heart") {
		t.Fatal("sent reaction keys collide for different emoji")
	}
}

func TestNewAllowsEmptyBotID(t *testing.T) {
	t.Parallel()

	api := &claimTestAPI{kv: map[string][]byte{}}
	depsManager := newClaimTestManager(t, api)
	deps := depsManager.deps
	depsManager.Close()
	deps.BotID = ""
	manager, err := New(deps)
	if err != nil {
		t.Fatalf("New() with empty BotID error = %v, want nil", err)
	}
	manager.Close()
}

func TestReserveDoesNotRejectEmptyReactionFields(t *testing.T) {
	t.Parallel()

	manager := newTestManager(Text{})
	defer manager.Close()
	reservation, ok := manager.Reserve(&model.Reaction{})
	if !ok {
		t.Fatal("Reserve() rejected an empty but non-nil reaction")
	}
	manager.Cancel(reservation)
}
