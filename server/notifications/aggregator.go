package notifications

import (
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

func (m *Manager) Reserve(reaction *model.Reaction) (Reservation, bool) {
	if reaction == nil {
		return Reservation{}, false
	}
	now := time.Now()
	key := reactionKey{userID: reaction.UserId, emojiName: reaction.EmojiName}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Reservation{}, false
	}
	b := m.batches[reaction.PostId]
	if b == nil {
		m.nextID++
		b = &batch{id: m.nextID, postID: reaction.PostId, reactions: make(map[reactionKey]pendingReaction)}
		m.batches[reaction.PostId] = b
	}
	if _, exists := b.reactions[key]; exists {
		return Reservation{}, false
	}
	m.nextID++
	r := reservation{postID: reaction.PostId, key: key, id: m.nextID}
	b.reactions[key] = pendingReaction{UserID: reaction.UserId, EmojiName: reaction.EmojiName, AddedAt: now, CreateAt: reaction.CreateAt, reserveID: r.id}
	m.recalculateAndScheduleLocked(b)
	return Reservation{value: r}, true
}

// Confirm marks a reserved reaction eligible for notification delivery.
func (m *Manager) Confirm(r Reservation, authorID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	b := m.batches[r.value.postID]
	if b == nil {
		return false
	}
	item, ok := b.reactions[r.value.key]
	if !ok || item.reserveID != r.value.id {
		return false
	}
	item.confirmed = true
	b.reactions[r.value.key] = item
	b.authorID = authorID
	if b.startedAt.IsZero() || item.AddedAt.Before(b.startedAt) {
		b.startedAt = item.AddedAt
	}
	m.recalculateAndScheduleLocked(b)
	return true
}

// Cancel removes a reservation that failed the caller's eligibility checks.
func (m *Manager) Cancel(r Reservation) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.batches[r.value.postID]
	if b == nil {
		return
	}
	item, ok := b.reactions[r.value.key]
	if !ok || item.reserveID != r.value.id {
		return
	}
	m.removeLocked(b, r.value.key)
}

// RemoveReaction removes a reaction that Mattermost reports as deleted.
func (m *Manager) RemoveReaction(reaction *model.Reaction) {
	if reaction == nil || reaction.PostId == "" || reaction.UserId == "" || reaction.EmojiName == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	key := reactionKey{userID: reaction.UserId, emojiName: reaction.EmojiName}
	if b := m.batches[reaction.PostId]; b != nil {
		if item, ok := b.reactions[key]; ok && sameReactionEvent(item, reaction) {
			m.removeLocked(b, key)
		}
	}
	for _, b := range m.inflight {
		if b.postID != reaction.PostId {
			continue
		}
		if item, ok := b.reactions[key]; ok && sameReactionEvent(item, reaction) {
			delete(b.reactions, key)
			b.generation++
		}
	}
}
func sameReactionEvent(item pendingReaction, reaction *model.Reaction) bool {
	return item.CreateAt == 0 || reaction.CreateAt == 0 || item.CreateAt == reaction.CreateAt
}
func (m *Manager) removeLocked(b *batch, key reactionKey) {
	delete(b.reactions, key)
	if len(b.reactions) == 0 {
		if b.timer != nil {
			b.timer.Stop()
		}
		delete(m.batches, b.postID)
		return
	}
	m.recalculateAndScheduleLocked(b)
}
