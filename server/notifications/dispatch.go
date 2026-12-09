package notifications

import (
	"fmt"

	"github.com/mattermost/mattermost/server/public/model"
)

func (m *Manager) claimUnsentReactions(snapshot batchSnapshot) ([]pendingReaction, []sentClaim, error) {
	filtered := make([]pendingReaction, 0, len(snapshot.reactions))
	var claims []sentClaim
	release := func() { m.releaseSentClaims(claims) }
	for _, item := range snapshot.reactions {
		key := sentReactionKey(snapshot.postID, item.UserID, item.EmojiName)
		lease := []byte("sending_" + model.NewId())
		claimed, appErr := m.deps.API.KVSetWithOptions(key, lease, model.PluginKVSetOptions{Atomic: true, OldValue: nil, ExpireInSeconds: sentReactionTTL})
		if appErr != nil {
			release()
			return nil, nil, fmt.Errorf("claim sent reaction marker: %w", appErr)
		}
		if !claimed {
			continue
		}
		claims = append(claims, sentClaim{key: key, lease: lease})
		filtered = append(filtered, item)
	}
	return filtered, claims, nil
}
func (m *Manager) releaseSentClaims(claims []sentClaim) {
	for _, claim := range claims {
		_, _ = m.deps.API.KVCompareAndDelete(claim.key, claim.lease)
	}
}
func (m *Manager) sendInflight(batchID uint64) {
	for {
		snapshot, generation, exists := m.inflightSnapshot(batchID)
		if !exists {
			return
		}
		if len(snapshot.reactions) == 0 {
			if m.finishInflight(batchID, generation) {
				return
			}
			continue
		}
		fresh, claims, err := m.claimUnsentReactions(snapshot)
		if err != nil {
			if !m.finishInflight(batchID, generation) {
				continue
			}
			m.log("Failed to claim reaction notification", "post_id", snapshot.postID, "error", err.Error())
			return
		}
		if len(fresh) == 0 {
			if m.finishInflight(batchID, generation) {
				return
			}
			continue
		}
		snapshot.reactions = fresh
		notification, err := m.prepareReactionBatch(snapshot)
		if err != nil {
			m.releaseSentClaims(claims)
			if !m.finishInflight(batchID, generation) {
				continue
			}
			m.log("Failed to prepare reaction summary", "post_id", snapshot.postID, "error", err.Error())
			return
		}
		enabled, err := m.deps.NotificationsEnabled(snapshot.authorID)
		if err != nil {
			m.releaseSentClaims(claims)
			if !m.finishInflight(batchID, generation) {
				continue
			}
			m.log("Failed to check reaction notification setting", "post_id", snapshot.postID, "error", err.Error())
			return
		}
		presenceAllowed, err := m.deps.PresenceAllows(snapshot.authorID)
		if err != nil {
			m.log("Failed to check author presence", "post_id", snapshot.postID, "error", err.Error())
		}
		pausedAllowed, err := m.deps.PauseAllows(snapshot.authorID)
		if err != nil {
			m.log("Failed to check notification pause", "post_id", snapshot.postID, "error", err.Error())
		}
		postMuted, err := m.deps.IsPostMuted(snapshot.authorID, snapshot.postID)
		if err != nil {
			m.log("Failed to check muted post", "post_id", snapshot.postID, "error", err.Error())
		}
		if !m.finishInflight(batchID, generation) {
			m.releaseSentClaims(claims)
			continue
		}
		if !enabled || !presenceAllowed || !pausedAllowed || postMuted || notification == nil {
			m.releaseSentClaims(claims)
			return
		}
		if _, appErr := m.deps.API.CreatePost(notification); appErr != nil {
			m.releaseSentClaims(claims)
			m.log("Failed to send reaction summary", "post_id", snapshot.postID, "error", appErr.Error())
		}
		return
	}
}
