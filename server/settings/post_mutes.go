package settings

import (
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
)

func mutedPostKey(userID, postID string) string {
	return hashedKVKey(MutedPostKeyPrefix, userID+"\x00"+postID)
}

func (m *Manager) IsPostMuted(userID, postID string) (bool, error) {
	if postID == "" {
		return false, nil
	}
	value, appErr := m.deps.API.KVGet(mutedPostKey(userID, postID))
	if appErr != nil {
		return false, fmt.Errorf("get muted post: %w", appErr)
	}
	return len(value) > 0, nil
}

func (m *Manager) SetPostMuted(userID, postID string) error {
	_, appErr := m.deps.API.KVSetWithOptions(mutedPostKey(userID, postID), []byte("1"), model.PluginKVSetOptions{
		ExpireInSeconds: MutedPostTTLSeconds,
	})
	if appErr != nil {
		return fmt.Errorf("save muted post: %w", appErr)
	}
	return nil
}

func (m *Manager) ClearPostMuted(userID, postID string) error {
	key := mutedPostKey(userID, postID)
	value, appErr := m.deps.API.KVGet(key)
	if appErr != nil {
		return fmt.Errorf("get muted post: %w", appErr)
	}
	if len(value) == 0 {
		return nil
	}
	if _, appErr := m.deps.API.KVCompareAndDelete(key, value); appErr != nil {
		return fmt.Errorf("clear muted post: %w", appErr)
	}
	return nil
}
