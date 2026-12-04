package whatsapp

// mediasenderrepair.go runs, once per account, a repair pass over
// every message_keys row this account has ever saved, asking the
// app's own store to clear a message's media when its recorded sender
// disagrees with this key's own: v0.3.0-v0.3.5's addMessage merged a
// later message's media into an existing row by (conversation, remote
// id) alone, with no sender check, so a database kept since then can
// still show one sender's photo, sticker, poll or file under another
// sender's message (see docs/decisions.md). It runs as its own
// goroutine, in batches, so a large table never blocks Run's own
// startup or holds up a live write with one long transaction. A row
// left genuinely ambiguous - no known mapping, and not settled by kind
// or by the row being this account's own outgoing message - is
// retried on a later connect rather than the pass marking itself done,
// since whatsmeow may still learn the missing mapping; see
// mediaSenderRepairMaxAttempts for the cap on how long it keeps trying.

import (
	"context"
	"log"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/connector"
)

// mediaSenderRepairBatchSize bounds how many message_keys rows one
// read and one round of repair calls covers at a time.
const mediaSenderRepairBatchSize = 200

// mediaSenderRepairMaxAttempts caps how many separate connects the
// repair pass retries rows it still finds ambiguous before giving up
// on them for good, so a pair this account can never resolve (the
// mapping whatsmeow would need is simply never going to arrive) does
// not scan the whole table on every connect forever.
const mediaSenderRepairMaxAttempts = 30

// mediaSenderRepairMaxAge is the same cap, by elapsed time rather than
// attempts, for a connector that reconnects far more often than
// mediaSenderRepairMaxAttempts expects.
const mediaSenderRepairMaxAge = 30 * 24 * time.Hour

// repairMediaSenders runs this account's media-sender repair pass over
// every message_keys row, if it has not already finished and the
// current sink can perform it. Does nothing for a connector under
// test built without a media store, or a sink fake that does not
// implement the capability.
func (c *Connector) repairMediaSenders(ctx context.Context) {
	media := c.mediaFor()
	if media == nil {
		return
	}

	dev, sink, err := c.session()
	if err != nil {
		return
	}
	repairer, ok := sink.(connector.MediaSenderRepairer)
	if !ok {
		return
	}

	done, err := media.mediaSenderRepairDone(ctx)
	if err != nil || done {
		return
	}

	cleared, ambiguous, completed := c.runMediaSenderRepairBatches(ctx, dev, media, repairer)
	if !completed {
		return
	}
	if cleared > 0 {
		log.Printf("whatsapp: media sender repair cleared %d message(s)", cleared)
	}

	finishMediaSenderRepairPass(ctx, media, repairer, c.account.ID, ambiguous)
}

// runMediaSenderRepairBatches walks every message_keys row in
// mediaSenderRepairBatchSize batches, asking repairer to clear each
// one's message unless its sender agrees. ambiguous names every row
// repairer could not yet decide either way, for finishMediaSenderRepairPass
// to force-clear if this pass ends up giving up on them. completed is
// false when ctx is cancelled or a batch could not be read, so the
// caller leaves the pass unmarked and a later run retries from the
// start.
func (c *Connector) runMediaSenderRepairBatches(ctx context.Context, dev device, media *mediaStore, repairer connector.MediaSenderRepairer) (cleared int, ambiguous []messageLocation, completed bool) {
	var after int64
	for {
		if ctx.Err() != nil {
			return cleared, ambiguous, false
		}

		batch, err := media.mediaSenderRepairBatch(ctx, after, mediaSenderRepairBatchSize)
		if err != nil {
			return cleared, ambiguous, false
		}
		if len(batch) == 0 {
			return cleared, ambiguous, true
		}

		for _, cand := range batch {
			sender := repairSenderMatch(ctx, dev, cand)
			changed, stillAmbiguous, _ := repairer.ClearMediaUnlessSender(ctx, c.account.ID, cand.conversationRemoteID, cand.messageRemoteID, sender)
			if changed {
				cleared++
			}
			if stillAmbiguous {
				ambiguous = append(ambiguous, messageLocation{conversationRemoteID: cand.conversationRemoteID, messageRemoteID: cand.messageRemoteID})
			}
			after = cand.rowID
		}

		if len(batch) < mediaSenderRepairBatchSize {
			return cleared, ambiguous, true
		}
	}
}

// finishMediaSenderRepairPass marks this run's outcome once a full
// walk of message_keys has completed: done for good once nothing is
// left ambiguous, or once mediaSenderRepairMaxAttempts or
// mediaSenderRepairMaxAge is reached, clearing every still-ambiguous
// row's media first (see clearGivenUpMedia) rather than keep serving
// it from a connector that will never decide it; otherwise it records
// one more attempt and leaves the pass to retry on a later connect.
func finishMediaSenderRepairPass(ctx context.Context, media *mediaStore, repairer connector.MediaSenderRepairer, accountID string, ambiguous []messageLocation) {
	now := time.Now().Unix()

	if len(ambiguous) == 0 {
		if err := media.markMediaSenderRepairDone(ctx, now); err != nil {
			log.Printf("whatsapp: media sender repair finished but its state was not saved, will retry")
		}
		return
	}

	attempts, firstAttemptAt, err := media.recordMediaSenderRepairAttempt(ctx, now)
	if err != nil {
		log.Printf("whatsapp: media sender repair could not save its retry state, will retry")
		return
	}

	age := time.Duration(now-firstAttemptAt) * time.Second
	if attempts < mediaSenderRepairMaxAttempts && age < mediaSenderRepairMaxAge {
		log.Printf("whatsapp: media sender repair left %d message(s) ambiguous, will retry", len(ambiguous))
		return
	}

	clearGivenUpMedia(ctx, repairer, accountID, ambiguous)

	if err := media.markMediaSenderRepairDone(ctx, now); err != nil {
		log.Printf("whatsapp: media sender repair gave up but its state was not saved, will retry")
		return
	}
	log.Printf("whatsapp: media sender repair gave up and cleared %d still-ambiguous message(s)", len(ambiguous))
}

// clearGivenUpMedia force-clears every still-ambiguous row's media
// once the repair pass gives up deciding its sender: FetchMediaAs
// already refuses these forever, so keeping their old cache and
// thumbnail only pretends they are still safe to show (see
// docs/decisions.md).
func clearGivenUpMedia(ctx context.Context, repairer connector.MediaSenderRepairer, accountID string, ambiguous []messageLocation) {
	for _, loc := range ambiguous {
		if _, err := repairer.ClearMedia(ctx, accountID, loc.conversationRemoteID, loc.messageRemoteID); err != nil {
			log.Printf("whatsapp: media sender repair could not clear a given-up message")
		}
	}
}

// repairSenderMatch resolves every form the repair pass should accept
// as agreeing with cand's own saved sender: "self" alone for one of
// this account's own messages, or cand's raw sender id plus whichever
// phone or hidden-id form whatsmeow's LID store already maps it to
// (see actorIdentities). Ambiguous is true when cand names a real
// sender but no such mapping was found: the one form on record might
// simply be the unmapped counterpart of whatever the app itself stored
// for the same genuine person, so a non-match must never be trusted on
// its own to clear anything (see connector.MediaSenderRepairer's own
// doc comment and docs/decisions.md). Kind, cand's own JID server,
// goes with it so the app can still settle a plain mismatch within the
// same address kind without any mapping at all.
func repairSenderMatch(ctx context.Context, dev device, cand repairCandidate) connector.SenderMatch {
	if cand.senderIdentity == "self" {
		return connector.SenderMatch{Identities: []string{"self"}}
	}

	ids := actorIdentities(ctx, dev, cand.senderIdentity)
	if len(ids) > 1 {
		return connector.SenderMatch{Identities: ids}
	}

	return connector.SenderMatch{Identities: ids, Ambiguous: true, Kind: senderKind(cand.senderIdentity)}
}

// senderKind is senderID's own JID server ("lid" or "s.whatsapp.net"),
// or "" when senderID does not parse as a JID at all, such as "self".
func senderKind(senderID string) string {
	jid, err := jidFromRemoteID(senderID)
	if err != nil {
		return ""
	}

	return jid.Server
}
