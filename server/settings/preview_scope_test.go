package settings

import "testing"

func newPreviewScopeManager(ceiling string, kv map[string][]byte) *Manager {
	if kv == nil {
		kv = map[string][]byte{}
	}
	manager, err := New(Dependencies{
		API:                   &fakeSettingsAPI{kv: kv},
		BotID:                 "bot-id",
		PluginID:              "reactions-notifier",
		MessagePreviewCeiling: func() string { return ceiling },
	})
	if err != nil {
		panic(err)
	}
	return manager
}

func TestPreviewScopeInheritsCeilingAndCapsUserChoice(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		ceiling string
		stored  string // "" means the user never chose
		want    string
	}{
		{"unset inherits all ceiling", PreviewScopeAll, "", PreviewScopeAll},
		{"unset inherits channels ceiling", PreviewScopeChannels, "", PreviewScopeChannels},
		{"unset inherits off ceiling", PreviewScopeOff, "", PreviewScopeOff},
		{"user all capped by channels ceiling", PreviewScopeChannels, PreviewScopeAll, PreviewScopeChannels},
		{"user all capped by off ceiling", PreviewScopeOff, PreviewScopeAll, PreviewScopeOff},
		{"user channels under all ceiling", PreviewScopeAll, PreviewScopeChannels, PreviewScopeChannels},
		{"user off under all ceiling", PreviewScopeAll, PreviewScopeOff, PreviewScopeOff},
		{"unknown stored value means off", PreviewScopeAll, "bogus", PreviewScopeOff},
		{"unknown ceiling means off", "bogus", "", PreviewScopeOff},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			kv := map[string][]byte{}
			if tc.stored != "" {
				kv[MessagePreviewKeyPrefix+"user-id"] = []byte(tc.stored)
			}
			manager := newPreviewScopeManager(tc.ceiling, kv)
			got, err := manager.PreviewScope("user-id")
			if err != nil {
				t.Fatalf("PreviewScope() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("PreviewScope() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNextPreviewScopeCycle(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		current string
		ceiling string
		want    string
	}{
		{PreviewScopeOff, PreviewScopeAll, PreviewScopeAll},
		{PreviewScopeAll, PreviewScopeAll, PreviewScopeChannels},
		{PreviewScopeChannels, PreviewScopeAll, PreviewScopeOff},
		// "all" is skipped when the ceiling is "channels".
		{PreviewScopeOff, PreviewScopeChannels, PreviewScopeChannels},
		{PreviewScopeChannels, PreviewScopeChannels, PreviewScopeOff},
		{PreviewScopeOff, PreviewScopeOff, PreviewScopeOff},
		{PreviewScopeChannels, PreviewScopeOff, PreviewScopeOff},
	} {
		if got := nextPreviewScope(tc.current, tc.ceiling); got != tc.want {
			t.Fatalf("nextPreviewScope(%q, %q) = %q, want %q", tc.current, tc.ceiling, got, tc.want)
		}
	}
}

func TestNextPreviewScopeUsesEffectiveScope(t *testing.T) {
	t.Parallel()

	// Unset user under a channels ceiling effectively has "channels", so
	// the button advances to "off"; from "off" it skips "all" (above the
	// ceiling) back to "channels".
	manager := newPreviewScopeManager(PreviewScopeChannels, map[string][]byte{})
	next, err := manager.NextPreviewScope("user-id")
	if err != nil || next != PreviewScopeOff {
		t.Fatalf("NextPreviewScope() = %q, %v; want %q", next, err, PreviewScopeOff)
	}
	if err := manager.SetPreviewScope("user-id", PreviewScopeOff); err != nil {
		t.Fatalf("SetPreviewScope() error = %v", err)
	}
	next, err = manager.NextPreviewScope("user-id")
	if err != nil || next != PreviewScopeChannels {
		t.Fatalf("NextPreviewScope() = %q, %v; want %q", next, err, PreviewScopeChannels)
	}
}
