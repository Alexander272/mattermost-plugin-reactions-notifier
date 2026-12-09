package notifications

import "time"

func (m *Manager) recalculateAndScheduleLocked(b *batch) {
	b.generation++
	b.lastAt = time.Time{}
	confirmed := 0
	for _, item := range b.reactions {
		if b.lastAt.IsZero() || item.AddedAt.After(b.lastAt) {
			b.lastAt = item.AddedAt
		}
		if item.confirmed {
			confirmed++
		}
	}
	if confirmed == 0 {
		b.startedAt = time.Time{}
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
		return
	}
	generation := b.generation
	nextRun := b.lastAt.Add(m.debounce)
	maxRun := b.startedAt.Add(m.maxWait)
	if maxRun.Before(nextRun) {
		nextRun = maxRun
	}
	if b.timer != nil {
		b.timer.Stop()
	}
	delay := time.Until(nextRun)
	if delay < 0 {
		delay = 0
	}
	b.timer = time.AfterFunc(delay, func() { m.flush(b.postID, generation) })
}
func (m *Manager) scheduleAtLocked(b *batch, runAt time.Time) {
	b.generation++
	generation := b.generation
	if b.timer != nil {
		b.timer.Stop()
	}
	delay := time.Until(runAt)
	if delay < 0 {
		delay = 0
	}
	b.timer = time.AfterFunc(delay, func() { m.flush(b.postID, generation) })
}
func (m *Manager) flush(postID string, generation uint64) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	b := m.batches[postID]
	if b == nil || b.generation != generation {
		m.mu.Unlock()
		return
	}
	now := time.Now()
	if now.Before(b.lastAt.Add(m.debounce)) && now.Before(b.startedAt.Add(m.maxWait)) {
		m.recalculateAndScheduleLocked(b)
		m.mu.Unlock()
		return
	}
	if batchHasUnconfirmedReactions(b) && now.Before(b.startedAt.Add(m.maxWait)) {
		m.scheduleAtLocked(b, b.startedAt.Add(m.maxWait))
		m.mu.Unlock()
		return
	}
	m.sealBatchLocked(b)
	m.inflight[b.id] = b
	m.sending.Add(1)
	m.mu.Unlock()
	defer m.sending.Done()
	m.sendInflight(b.id)
}
func batchHasUnconfirmedReactions(b *batch) bool {
	for _, item := range b.reactions {
		if !item.confirmed {
			return true
		}
	}
	return false
}
func (m *Manager) sealBatchLocked(b *batch) {
	delete(m.batches, b.postID)
	b.timer = nil
	var next *batch
	for key, item := range b.reactions {
		if item.confirmed {
			continue
		}
		if next == nil {
			m.nextID++
			next = &batch{id: m.nextID, postID: b.postID, reactions: make(map[reactionKey]pendingReaction)}
		}
		next.reactions[key] = item
		delete(b.reactions, key)
	}
	if next != nil {
		m.batches[next.postID] = next
	}
}
func (m *Manager) inflightSnapshot(batchID uint64) (batchSnapshot, uint64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.inflight[batchID]
	if b == nil {
		return batchSnapshot{}, 0, false
	}
	snapshot := batchSnapshot{postID: b.postID, authorID: b.authorID, reactions: make([]pendingReaction, 0, len(b.reactions))}
	for _, item := range b.reactions {
		if item.confirmed {
			snapshot.reactions = append(snapshot.reactions, item)
		}
	}
	return snapshot, b.generation, true
}
func (m *Manager) finishInflight(batchID, generation uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.inflight[batchID]
	if b == nil || b.generation != generation {
		return false
	}
	delete(m.inflight, batchID)
	return true
}
