package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
)

const (
	reactionDebounceInterval = 20 * time.Second
	reactionMaxWait          = 2 * time.Minute
	maxSummaryEmojis         = 5
	// sentReactionKeyPrefix + postID + userID + emojiName marks a reaction
	// that was already included in a sent summary. It suppresses a second
	// notification when someone removes and re-adds the same reaction.
	sentReactionKeyPrefix  = "sent_"
	sentReactionTTLSeconds = 600
)

type reactionKey struct {
	userID    string
	emojiName string
}

type pendingReaction struct {
	userID        string
	emojiName     string
	addedAt       time.Time
	createAt      int64
	reservationID uint64
	confirmed     bool
}

type reactionReservation struct {
	postID string
	key    reactionKey
	id     uint64
}

type reactionBatch struct {
	id         uint64
	postID     string
	authorID   string
	reactions  map[reactionKey]pendingReaction
	startedAt  time.Time
	lastAt     time.Time
	generation uint64
	timer      *time.Timer
}

type reactionBatchSnapshot struct {
	postID    string
	authorID  string
	reactions []pendingReaction
}

type reactionAggregator struct {
	plugin   *Plugin
	debounce time.Duration
	maxWait  time.Duration

	mu       sync.Mutex
	batches  map[string]*reactionBatch
	inflight map[uint64]*reactionBatch
	closed   bool
	sending  sync.WaitGroup
	nextID   uint64
}

func newReactionAggregator(plugin *Plugin, debounce, maxWait time.Duration) *reactionAggregator {
	return &reactionAggregator{
		plugin:   plugin,
		debounce: debounce,
		maxWait:  maxWait,
		batches:  make(map[string]*reactionBatch),
		inflight: make(map[uint64]*reactionBatch),
	}
}

func (a *reactionAggregator) Reserve(reaction *model.Reaction) (reactionReservation, bool) {
	if reaction == nil {
		return reactionReservation{}, false
	}

	now := time.Now()
	key := reactionKey{userID: reaction.UserId, emojiName: reaction.EmojiName}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return reactionReservation{}, false
	}

	batch := a.batches[reaction.PostId]
	if batch == nil {
		a.nextID++
		batch = &reactionBatch{
			id:        a.nextID,
			postID:    reaction.PostId,
			reactions: make(map[reactionKey]pendingReaction),
		}
		a.batches[reaction.PostId] = batch
	}
	if _, exists := batch.reactions[key]; exists {
		return reactionReservation{}, false
	}
	a.nextID++
	reservation := reactionReservation{postID: reaction.PostId, key: key, id: a.nextID}
	batch.reactions[key] = pendingReaction{
		userID:        reaction.UserId,
		emojiName:     reaction.EmojiName,
		addedAt:       now,
		createAt:      reaction.CreateAt,
		reservationID: reservation.id,
	}
	a.recalculateAndScheduleLocked(batch)
	return reservation, true
}

func (a *reactionAggregator) Confirm(reservation reactionReservation, authorID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	batch := a.batches[reservation.postID]
	if batch == nil {
		return false
	}
	reaction, exists := batch.reactions[reservation.key]
	if !exists || reaction.reservationID != reservation.id {
		return false
	}
	reaction.confirmed = true
	batch.reactions[reservation.key] = reaction
	batch.authorID = authorID
	if batch.startedAt.IsZero() || reaction.addedAt.Before(batch.startedAt) {
		batch.startedAt = reaction.addedAt
	}
	a.recalculateAndScheduleLocked(batch)
	return true
}

func (a *reactionAggregator) Cancel(reservation reactionReservation) {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch := a.batches[reservation.postID]
	if batch == nil {
		return
	}
	reaction, exists := batch.reactions[reservation.key]
	if !exists || reaction.reservationID != reservation.id {
		return
	}
	a.removeLocked(batch, reservation.key)
}

func (a *reactionAggregator) Remove(reaction *model.Reaction) {
	if reaction == nil || reaction.PostId == "" || reaction.UserId == "" || reaction.EmojiName == "" {
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	key := reactionKey{userID: reaction.UserId, emojiName: reaction.EmojiName}
	if batch := a.batches[reaction.PostId]; batch != nil {
		if pending, exists := batch.reactions[key]; exists && sameReactionEvent(pending, reaction) {
			a.removeLocked(batch, key)
		}
	}
	for _, batch := range a.inflight {
		if batch.postID != reaction.PostId {
			continue
		}
		if pending, exists := batch.reactions[key]; exists && sameReactionEvent(pending, reaction) {
			delete(batch.reactions, key)
			batch.generation++
		}
	}
}

func sameReactionEvent(pending pendingReaction, reaction *model.Reaction) bool {
	return pending.createAt == 0 || reaction.CreateAt == 0 || pending.createAt == reaction.CreateAt
}

func (a *reactionAggregator) removeLocked(batch *reactionBatch, key reactionKey) {
	delete(batch.reactions, key)
	if len(batch.reactions) == 0 {
		if batch.timer != nil {
			batch.timer.Stop()
		}
		delete(a.batches, batch.postID)
		return
	}
	a.recalculateAndScheduleLocked(batch)
}

func (a *reactionAggregator) recalculateAndScheduleLocked(batch *reactionBatch) {
	batch.generation++
	batch.lastAt = time.Time{}
	confirmed := 0
	for _, reaction := range batch.reactions {
		if batch.lastAt.IsZero() || reaction.addedAt.After(batch.lastAt) {
			batch.lastAt = reaction.addedAt
		}
		if reaction.confirmed {
			confirmed++
		}
	}
	if confirmed == 0 {
		batch.startedAt = time.Time{}
		if batch.timer != nil {
			batch.timer.Stop()
			batch.timer = nil
		}
		return
	}

	generation := batch.generation
	nextRun := batch.lastAt.Add(a.debounce)
	maxRun := batch.startedAt.Add(a.maxWait)
	if maxRun.Before(nextRun) {
		nextRun = maxRun
	}
	if batch.timer != nil {
		batch.timer.Stop()
	}
	delay := time.Until(nextRun)
	if delay < 0 {
		delay = 0
	}
	batch.timer = time.AfterFunc(delay, func() {
		a.flush(batch.postID, generation)
	})
}

func (a *reactionAggregator) scheduleAtLocked(batch *reactionBatch, runAt time.Time) {
	batch.generation++
	generation := batch.generation
	if batch.timer != nil {
		batch.timer.Stop()
	}
	delay := time.Until(runAt)
	if delay < 0 {
		delay = 0
	}
	batch.timer = time.AfterFunc(delay, func() {
		a.flush(batch.postID, generation)
	})
}

func (a *reactionAggregator) flush(postID string, generation uint64) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return
	}
	batch := a.batches[postID]
	if batch == nil || batch.generation != generation {
		a.mu.Unlock()
		return
	}
	now := time.Now()
	if now.Before(batch.lastAt.Add(a.debounce)) && now.Before(batch.startedAt.Add(a.maxWait)) {
		a.recalculateAndScheduleLocked(batch)
		a.mu.Unlock()
		return
	}
	if batchHasUnconfirmedReactions(batch) && now.Before(batch.startedAt.Add(a.maxWait)) {
		a.scheduleAtLocked(batch, batch.startedAt.Add(a.maxWait))
		a.mu.Unlock()
		return
	}

	a.sealBatchLocked(batch)
	a.inflight[batch.id] = batch
	a.sending.Add(1)
	a.mu.Unlock()

	defer a.sending.Done()
	a.sendInflight(batch.id)
}

func batchHasUnconfirmedReactions(batch *reactionBatch) bool {
	for _, reaction := range batch.reactions {
		if !reaction.confirmed {
			return true
		}
	}
	return false
}

func (a *reactionAggregator) sealBatchLocked(batch *reactionBatch) {
	delete(a.batches, batch.postID)
	batch.timer = nil

	var nextBatch *reactionBatch
	for key, reaction := range batch.reactions {
		if reaction.confirmed {
			continue
		}
		if nextBatch == nil {
			a.nextID++
			nextBatch = &reactionBatch{
				id:        a.nextID,
				postID:    batch.postID,
				reactions: make(map[reactionKey]pendingReaction),
			}
		}
		nextBatch.reactions[key] = reaction
		delete(batch.reactions, key)
	}
	if nextBatch != nil {
		a.batches[nextBatch.postID] = nextBatch
	}
}

type sentClaim struct {
	key   string
	lease []byte
}

// sentReactionKey is a short hashed dedup key: post/user IDs plus an
// emoji name easily exceed conservative KV key length limits.
func sentReactionKey(postID, userID, emojiName string) string {
	return hashedKVKey(sentReactionKeyPrefix, postID+"\x00"+userID+"\x00"+emojiName)
}

func (p *Plugin) claimUnsentReactions(batch reactionBatchSnapshot) ([]pendingReaction, []sentClaim, error) {
	filtered := make([]pendingReaction, 0, len(batch.reactions))
	var claims []sentClaim
	release := func() {
		for _, claim := range claims {
			_, _ = p.api.KVCompareAndDelete(claim.key, claim.lease)
		}
	}
	for _, reaction := range batch.reactions {
		key := sentReactionKey(batch.postID, reaction.userID, reaction.emojiName)
		lease := []byte("sending_" + model.NewId())
		claimed, appErr := p.api.KVSetWithOptions(key, lease, model.PluginKVSetOptions{
			Atomic:          true,
			OldValue:        nil,
			ExpireInSeconds: sentReactionTTLSeconds,
		})
		if appErr != nil {
			release()
			return nil, nil, fmt.Errorf("claim sent reaction marker: %w", appErr)
		}
		if !claimed {
			// Already notified about this exact reaction within the TTL.
			continue
		}
		claims = append(claims, sentClaim{key: key, lease: lease})
		filtered = append(filtered, reaction)
	}
	return filtered, claims, nil
}

func (p *Plugin) releaseSentClaims(claims []sentClaim) {
	for _, claim := range claims {
		_, _ = p.api.KVCompareAndDelete(claim.key, claim.lease)
	}
}

func (a *reactionAggregator) sendInflight(batchID uint64) {
	for {
		snapshot, generation, exists := a.inflightSnapshot(batchID)
		if !exists {
			return
		}
		if len(snapshot.reactions) == 0 {
			if a.finishInflight(batchID, generation) {
				return
			}
			continue
		}

		fresh, claims, err := a.plugin.claimUnsentReactions(snapshot)
		if err != nil {
			if !a.finishInflight(batchID, generation) {
				continue
			}
			if a.plugin.API != nil {
				a.plugin.API.LogError("Failed to claim reaction notification", "post_id", snapshot.postID, "error", err.Error())
			}
			return
		}
		if len(fresh) == 0 {
			if a.finishInflight(batchID, generation) {
				return
			}
			continue
		}
		snapshot.reactions = fresh

		notification, err := a.plugin.prepareReactionBatch(snapshot)
		if err != nil {
			a.plugin.releaseSentClaims(claims)
			if !a.finishInflight(batchID, generation) {
				continue
			}
			if a.plugin.API != nil {
				a.plugin.API.LogError("Failed to prepare reaction summary", "post_id", snapshot.postID, "error", err.Error())
			}
			return
		}
		enabled, err := a.plugin.notificationsEnabled(snapshot.authorID)
		if err != nil {
			a.plugin.releaseSentClaims(claims)
			if !a.finishInflight(batchID, generation) {
				continue
			}
			if a.plugin.API != nil {
				a.plugin.API.LogError("Failed to check reaction notification setting", "post_id", snapshot.postID, "error", err.Error())
			}
			return
		}
		presenceAllowed, err := a.plugin.presenceAllows(snapshot.authorID)
		if err != nil && a.plugin.API != nil {
			a.plugin.API.LogError("Failed to check author presence", "post_id", snapshot.postID, "error", err.Error())
		}
		pausedAllowed, err := a.plugin.pauseAllows(snapshot.authorID)
		if err != nil && a.plugin.API != nil {
			a.plugin.API.LogError("Failed to check notification pause", "post_id", snapshot.postID, "error", err.Error())
		}
		postMuted, err := a.plugin.isPostMuted(snapshot.authorID, snapshot.postID)
		if err != nil && a.plugin.API != nil {
			a.plugin.API.LogError("Failed to check muted post", "post_id", snapshot.postID, "error", err.Error())
		}
		if !a.finishInflight(batchID, generation) {
			a.plugin.releaseSentClaims(claims)
			continue
		}
		if !enabled || !presenceAllowed || !pausedAllowed || postMuted || notification == nil {
			a.plugin.releaseSentClaims(claims)
			return
		}
		// Claims intentionally stay in KV until their TTL expires: they
		// suppress repeat notifications for remove-and-re-add cycles.
		// If sending fails, release them instead: nobody was notified, so
		// the same reaction may still notify on a later re-add rather
		// than being silently swallowed for the whole TTL.
		if _, appErr := a.plugin.api.CreatePost(notification); appErr != nil {
			a.plugin.releaseSentClaims(claims)
			if a.plugin.API != nil {
				a.plugin.API.LogError("Failed to send reaction summary", "post_id", snapshot.postID, "error", appErr.Error())
			}
		}
		return
	}
}

func (a *reactionAggregator) inflightSnapshot(batchID uint64) (reactionBatchSnapshot, uint64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch := a.inflight[batchID]
	if batch == nil {
		return reactionBatchSnapshot{}, 0, false
	}
	snapshot := reactionBatchSnapshot{
		postID:    batch.postID,
		authorID:  batch.authorID,
		reactions: make([]pendingReaction, 0, len(batch.reactions)),
	}
	for _, reaction := range batch.reactions {
		if reaction.confirmed {
			snapshot.reactions = append(snapshot.reactions, reaction)
		}
	}
	return snapshot, batch.generation, true
}

func (a *reactionAggregator) finishInflight(batchID uint64, generation uint64) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	batch := a.inflight[batchID]
	if batch == nil || batch.generation != generation {
		return false
	}
	delete(a.inflight, batchID)
	return true
}

func (a *reactionAggregator) Close() {
	a.mu.Lock()
	a.closed = true
	for _, batch := range a.batches {
		if batch.timer != nil {
			batch.timer.Stop()
		}
	}
	a.batches = nil
	a.inflight = nil
	a.mu.Unlock()
	a.sending.Wait()
}

func (p *Plugin) prepareReactionBatch(batch reactionBatchSnapshot) (*model.Post, error) {
	if len(batch.reactions) == 0 {
		return nil, nil
	}

	sourcePost, appErr := p.api.GetPost(batch.postID)
	if appErr != nil {
		return nil, fmt.Errorf("get source post: %w", appErr)
	}
	if sourcePost == nil || sourcePost.UserId != batch.authorID {
		return nil, errors.New("source post author changed")
	}
	if sourcePost.DeleteAt != 0 || sourcePost.GetProp(model.PostPropsFromWebhook) == "true" || sourcePost.IsSystemMessage() || sourcePost.UserId == p.botID {
		return nil, nil
	}

	channelType := p.sourceChannelType(sourcePost.ChannelId)
	allowed, err := p.channelAllowsNotifications(batch.authorID, sourcePost.ChannelId, channelType)
	if err != nil {
		// Fail closed: no notification for a channel the author may
		// no longer belong to. sendInflight releases the dedup claims
		// for a nil notification.
		if p.API != nil {
			p.API.LogError("Failed to check source channel membership", "post_id", batch.postID, "channel_id", sourcePost.ChannelId, "error", err.Error())
		}
		return nil, nil
	}
	if !allowed {
		return nil, nil
	}

	follows, err := p.threadAllows(batch.authorID, sourcePost)
	if err != nil {
		if p.API != nil {
			p.API.LogError("Failed to check thread following", "post_id", batch.postID, "error", err.Error())
		}
	} else if !follows {
		return nil, nil
	}

	permalink := fmt.Sprintf("%s/_redirect/pl/%s", p.siteURL, batch.postID)
	message, err := p.reactionBatchMessage(batch.reactions, permalink)
	if err != nil {
		return nil, err
	}
	// Privacy: the source text is never quoted for posts from direct or
	// group conversations (unknown channel type counts as private too),
	// and only when the administrator enabled previews at all.
	includePreview := p.getPluginSettings().IncludeMessagePreview &&
		channelType != "" && !isDirectOrGroupChannel(channelType)
	return p.reactionNotificationPost(sourcePost, message, permalink, includePreview)
}

func (p *Plugin) reactionBatchMessage(reactions []pendingReaction, permalink string) (string, error) {
	messages := currentMessages()
	userIDs := make(map[string]struct{})
	for _, reaction := range reactions {
		userIDs[reaction.userID] = struct{}{}
	}
	if len(userIDs) == 1 {
		var userID string
		for userID = range userIDs {
		}
		user, appErr := p.api.GetUser(userID)
		if appErr != nil {
			return "", fmt.Errorf("get reacting user: %w", appErr)
		}
		if user == nil || user.Username == "" {
			return "", errors.New("reacting user has no username")
		}
		if len(reactions) == 1 {
			return fmt.Sprintf(messages.singleReaction, user.Username, reactions[0].emojiName, permalink), nil
		}
		return fmt.Sprintf(messages.sameUserReactions, user.Username, formatSingleUserEmojis(reactions, messages), permalink), nil
	}

	userCount := len(userIDs)
	reactionCount := len(reactions)
	return fmt.Sprintf(
		messages.multipleReactions,
		userCount,
		messages.plural(userCount, messages.userForms),
		messages.userVerb(userCount),
		reactionCount,
		messages.plural(reactionCount, messages.reactionForms),
		formatEmojiDistribution(reactions, messages),
		permalink,
	), nil
}

func (p *Plugin) reactionNotificationPost(sourcePost *model.Post, message, permalink string, includePreview bool) (*model.Post, error) {
	sourceAuthor, appErr := p.api.GetUser(sourcePost.UserId)
	if appErr != nil {
		return nil, fmt.Errorf("get source post author: %w", appErr)
	}
	if sourceAuthor == nil || sourceAuthor.Username == "" {
		return nil, errors.New("source post author has no username")
	}
	directChannel, appErr := p.api.GetDirectChannel(p.botID, sourcePost.UserId)
	if appErr != nil {
		return nil, fmt.Errorf("get direct channel: %w", appErr)
	}
	if directChannel == nil || directChannel.Id == "" {
		return nil, errors.New("direct channel has no id")
	}

	notificationPost := &model.Post{ChannelId: directChannel.Id, UserId: p.botID, Message: message}
	messages := currentMessages()
	footer := messages.sourcePost
	if sourcePost.RootId != "" {
		footer = messages.threadReply
	}
	previewText := ""
	if includePreview {
		previewText = sourcePost.Message
	}
	model.ParseMessageAttachment(notificationPost, []*model.MessageAttachment{{
		AuthorName: sourceAuthor.GetDisplayName(model.ShowNicknameFullName),
		AuthorIcon: fmt.Sprintf("%s/api/v4/users/%s/image", p.siteURL, sourceAuthor.Id),
		Title:      messages.goToPost,
		TitleLink:  permalink,
		Text:       previewText,
		Footer:     footer,
		Timestamp:  sourcePost.CreateAt / 1000,
		Actions:    p.reactionNotificationActions(true, sourcePost.Id, false),
	}})
	return notificationPost, nil
}

func formatSingleUserEmojis(reactions []pendingReaction, messages messages) string {
	sorted := append([]pendingReaction(nil), reactions...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].addedAt.Equal(sorted[j].addedAt) {
			return sorted[i].emojiName < sorted[j].emojiName
		}
		return sorted[i].addedAt.Before(sorted[j].addedAt)
	})
	limit := min(len(sorted), maxSummaryEmojis)
	parts := make([]string, 0, limit)
	for _, reaction := range sorted[:limit] {
		parts = append(parts, ":"+reaction.emojiName+":")
	}
	result := strings.Join(parts, " ")
	if remaining := len(sorted) - limit; remaining > 0 {
		result += " " + fmt.Sprintf(messages.more, remaining)
	}
	return result
}

func formatEmojiDistribution(reactions []pendingReaction, messages messages) string {
	type emojiStat struct {
		name    string
		count   int
		firstAt time.Time
	}
	statsByName := make(map[string]*emojiStat)
	for _, reaction := range reactions {
		stat := statsByName[reaction.emojiName]
		if stat == nil {
			stat = &emojiStat{name: reaction.emojiName, firstAt: reaction.addedAt}
			statsByName[reaction.emojiName] = stat
		}
		stat.count++
		if reaction.addedAt.Before(stat.firstAt) {
			stat.firstAt = reaction.addedAt
		}
	}
	stats := make([]emojiStat, 0, len(statsByName))
	for _, stat := range statsByName {
		stats = append(stats, *stat)
	}
	sort.Slice(stats, func(i, j int) bool {
		if stats[i].count != stats[j].count {
			return stats[i].count > stats[j].count
		}
		if !stats[i].firstAt.Equal(stats[j].firstAt) {
			return stats[i].firstAt.Before(stats[j].firstAt)
		}
		return stats[i].name < stats[j].name
	})
	limit := min(len(stats), maxSummaryEmojis)
	parts := make([]string, 0, limit)
	for _, stat := range stats[:limit] {
		parts = append(parts, fmt.Sprintf(":%s: ×%d", stat.name, stat.count))
	}
	result := strings.Join(parts, ", ")
	if remaining := len(stats) - limit; remaining > 0 {
		result += ", " + fmt.Sprintf(messages.more, remaining)
	}
	return result
}
