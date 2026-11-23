package whatsapp

// This file asks WhatsApp directly for a business's verified name when a
// direct chat reaches resolveDirectTitle with nothing else to name it:
// no saved contact, cached name, synced business name or push name.
// History sync for an old chat often carries none of these on a freshly
// paired device, so without this a business's chat would stay titled by
// its phone number forever, even though a long-lived install would
// eventually learn the name from a live events.BusinessName or message.
// The lookup never runs on the event-handling goroutine that found the
// gap: it is queued, then started on its own goroutine by
// flushBusinessLookups, so a slow or unreachable reply can never block
// message handling.

import (
	"context"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/timlittle/omamessenger/backend/internal/connector"
)

// businessNameLookupTimeout bounds one batched verified-business-name
// request, so a handful of unreachable chats can never hold up the rest
// of a lookup, or outlive Run, for long.
const businessNameLookupTimeout = 5 * time.Second

// businessNameBatchSize is the most JIDs this connector asks WhatsApp to
// resolve verified business names for in a single request.
const businessNameBatchSize = 50

// businessCandidate is one direct chat queueBusinessLookup has queued
// for a verified-business-name lookup: phone is already resolved to its
// phone-number form, which WhatsApp's own lookup needs, and remote is
// the chat's canonical id to retitle once an answer comes back.
type businessCandidate struct {
	phone  types.JID
	remote string
}

// queueBusinessLookup records remote as worth asking WhatsApp for a
// verified business name the next time flushBusinessLookups runs,
// unless this connector has already asked about it before, successfully
// or not, or phone carries no known phone number at all: a LID with no
// mapping yet, which WhatsApp's own lookup cannot be asked about.
func (c *Connector) queueBusinessLookup(phone types.JID, remote string) {
	// "0" is WhatsApp's own account, already titled "WhatsApp".
	if phone.Server != types.DefaultUserServer || phone.User == "0" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.businessAsked == nil {
		c.businessAsked = map[string]bool{}
	}
	if c.businessAsked[remote] {
		return
	}

	c.businessAsked[remote] = true
	c.businessPending = append(c.businessPending, businessCandidate{phone: phone, remote: remote})
}

// flushBusinessLookups starts a background lookup for every chat
// queueBusinessLookup has collected since the last flush: the direct
// chats a history sync or a live chat just left titled by nothing
// better than a phone number. It returns immediately; the request
// itself runs on its own goroutine, tied to ctx and tracked by
// businessWG, so a slow or unreachable reply never blocks the
// event-handling path that called it.
func (c *Connector) flushBusinessLookups(ctx context.Context, sink connector.Sink, dev device, media *mediaStore) {
	c.mu.Lock()
	pending := c.businessPending
	c.businessPending = nil
	c.mu.Unlock()

	if len(pending) == 0 {
		return
	}

	c.businessWG.Go(func() { c.lookupBusinessNames(ctx, sink, dev, media, pending) })
}

// lookupBusinessNames asks WhatsApp for candidates' verified business
// names, businessNameBatchSize at a time, retitling whichever direct
// chat gets an answer the same way a live events.BusinessName does (see
// handleBusinessNameUpdate). A batch that fails, times out, or answers
// with no name for a given chat, simply leaves its phone-number title in
// place: queueBusinessLookup has already made sure it is never retried
// this run.
func (c *Connector) lookupBusinessNames(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, candidates []businessCandidate) {
	for len(candidates) > 0 {
		n := min(len(candidates), businessNameBatchSize)
		batch := candidates[:n]
		candidates = candidates[n:]

		c.lookupBusinessNameBatch(ctx, sink, dev, media, batch)
	}
}

// lookupBusinessNameBatch is lookupBusinessNames' own single bounded
// request for one batch of at most businessNameBatchSize candidates.
func (c *Connector) lookupBusinessNameBatch(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, batch []businessCandidate) {
	phones := make([]types.JID, len(batch))
	for i, cand := range batch {
		phones[i] = cand.phone
	}

	lookupCtx, cancel := context.WithTimeout(ctx, businessNameLookupTimeout)
	defer cancel()

	names, err := dev.verifiedBusinessNames(lookupCtx, phones)
	if err != nil {
		logBusinessLookupFailed(len(batch))
		return
	}

	// retitleDirectChat resolves its own canonical remote id from phone
	// (see chatID), the same way it already does for a live contact,
	// push or business name update, so the chat it retitles is always
	// the one this phone JID actually belongs to.
	upd := nameUpdate{sink: sink, dev: dev, media: media}
	for phone, name := range names {
		if name == "" {
			continue
		}

		c.retitleDirectChat(ctx, upd, phone, name, nameRankBusiness)
	}
}
