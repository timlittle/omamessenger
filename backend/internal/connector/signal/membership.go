package signal

// membership.go guards a Signal group's live content against anyone
// who is not a current member. signalmeow derives a group message's
// chat purely from the group master key the sender supplies in the
// message itself, and neither it nor Signal's own servers check that
// the sender actually belongs to that group (see docs/decisions.md).
// A group's member set is fetched once and cached here, refreshed on
// a bounded TTL or when a message claims a revision newer than the
// cached one, and a group whose info cannot be fetched at all (the
// account is not a member, or the key is unknown or forged) is
// remembered as failing with a backoff, instead of being retried on
// every message.

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
)

// groupMemberTTL bounds how long a fetched member set is trusted
// before it is fetched again, even with no claimed revision change.
const groupMemberTTL = 10 * time.Minute

// groupFetchMinInterval bounds how often a group already in cache is
// refetched for a claimed newer revision, so a forged revision number
// in a message cannot force a fetch on every message.
const groupFetchMinInterval = 5 * time.Second

// groupFailureBackoff bounds how long a group whose info could not be
// fetched at all is left alone before the next message tries again.
const groupFailureBackoff = time.Minute

// maxTrackedGroupFailures bounds how many failed group keys are
// remembered at once, the same way reaction tracking is bounded (see
// reaction.go).
const maxTrackedGroupFailures = 256

// groupSnapshot is one group's cached title, members, revision and
// disappearing timer.
type groupSnapshot struct {
	title     string
	members   map[uuid.UUID]bool
	count     int
	seconds   int64
	revision  uint32
	fetchedAt time.Time
}

// groupState is the connector's cache of group snapshots and recent
// fetch failures, touched from every incoming group event.
type groupState struct {
	mu sync.Mutex

	snapshots    map[string]*groupSnapshot
	failedAt     map[string]time.Time
	failureOrder []string
}

// fresh returns key's cached snapshot when it is not stale and not
// outdated by claimedRevision, or found false when it must be
// refetched.
func (g *groupState) fresh(key string, claimedRevision uint32) (snap groupSnapshot, found bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cached, ok := g.snapshots[key]
	if !ok {
		return groupSnapshot{}, false
	}

	age := time.Since(cached.fetchedAt)
	outdated := claimedRevision > cached.revision && age > groupFetchMinInterval
	if age > groupMemberTTL || outdated {
		return groupSnapshot{}, false
	}

	return *cached, true
}

// recentlyFailed reports whether key's last fetch failed within
// groupFailureBackoff, so the caller can drop the event without
// hitting the network again.
func (g *groupState) recentlyFailed(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	failedAt, ok := g.failedAt[key]

	return ok && time.Since(failedAt) < groupFailureBackoff
}

// recordFailure remembers that key's group info could not be fetched
// just now, evicting the oldest failure once the bound is reached.
func (g *groupState) recordFailure(key string) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.failedAt == nil {
		g.failedAt = map[string]time.Time{}
	}
	if _, exists := g.failedAt[key]; !exists {
		if len(g.failedAt) >= maxTrackedGroupFailures {
			oldest, rest := g.failureOrder[0], g.failureOrder[1:]
			delete(g.failedAt, oldest)
			g.failureOrder = rest
		}
		g.failureOrder = append(g.failureOrder, key)
	}
	g.failedAt[key] = time.Now()
}

// store remembers snap as key's current snapshot, clearing any
// earlier failure now that a fetch has succeeded.
func (g *groupState) store(key string, snap groupSnapshot) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.snapshots == nil {
		g.snapshots = map[string]*groupSnapshot{}
	}
	g.snapshots[key] = &snap
	delete(g.failedAt, key)
}

// groupMembership returns gid's current member set, title, member
// count and disappearing timer, from cache when still fresh or
// freshly fetched otherwise, or ok false when the group could not be
// fetched at all and the caller must drop the event without creating
// a conversation.
func (c *Connector) groupMembership(ctx context.Context, gid types.GroupIdentifier, claimedRevision uint32) (snap groupSnapshot, ok bool) {
	key := string(gid)

	if cached, found := c.groups.fresh(key, claimedRevision); found {
		return cached, true
	}

	if c.groups.recentlyFailed(key) {
		return groupSnapshot{}, false
	}

	dev, _, err := c.session()
	if err != nil {
		return groupSnapshot{}, false
	}

	title, members, revision, seconds, err := dev.groupInfo(ctx, gid, claimedRevision)
	if err != nil {
		c.groups.recordFailure(key)
		logGroupFetchFailed()

		return groupSnapshot{}, false
	}

	set := make(map[uuid.UUID]bool, len(members))
	for _, m := range members {
		set[m.ACI] = true
	}

	fresh := groupSnapshot{
		title: title, members: set, count: len(members),
		seconds: seconds, revision: revision, fetchedAt: time.Now(),
	}
	c.groups.store(key, fresh)

	return fresh, true
}

// allowedGroupContent reports whether a group content event from info
// may be acted on. A message or edit synced from the user's own other
// device is always allowed, since it already passed through Signal
// with the account's own authority; a direct chat has no equivalent
// check here because the library and Signal's own servers already
// gate those by contact state.
func (c *Connector) allowedGroupContent(ctx context.Context, info events.MessageInfo, outgoing bool) bool {
	if outgoing || !isGroupChat(info.ChatID) {
		return true
	}

	gid := types.GroupIdentifier(info.ChatID)

	snap, ok := c.groupMembership(ctx, gid, info.GroupRevision)
	if !ok || !snap.members[info.Sender] {
		return false
	}

	return !c.senderBlocked(ctx, info.Sender)
}

// senderBlocked reports whether aci is on this account's block list.
// A lookup failure is treated as not blocked, the same as signalmeow
// itself does for a direct chat (receiving.go logs and carries on
// with its zero value), since this is a courtesy filter, not the
// membership check that actually keeps content out.
func (c *Connector) senderBlocked(ctx context.Context, aci uuid.UUID) bool {
	dev, _, err := c.session()
	if err != nil {
		return false
	}

	blocked, err := dev.isBlocked(ctx, aci)

	return err == nil && blocked
}

// logGroupFetchFailed reports that a group's info could not be
// fetched, without logging the group's own identifier or any message
// content.
func logGroupFetchFailed() {
	log.Print("signal: group info fetch failed")
}

// logGroupContentDropped reports a group content event dropped
// because its sender is not a current member or is blocked, logging
// only the chat and sender ids, never message content.
func logGroupContentDropped(chatID string, sender uuid.UUID) {
	log.Printf("signal: dropped group content chat=%s sender=%s", chatID, sender)
}
