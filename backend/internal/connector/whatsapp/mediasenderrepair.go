package whatsapp

// mediasenderrepair.go runs, once per account, ever, a repair pass
// over every message_keys row this account has ever saved, asking the
// app's own store to clear a message's media when its recorded sender
// disagrees with this key's own: v0.3.0-v0.3.5's addMessage merged a
// later message's media into an existing row by (conversation, remote
// id) alone, with no sender check, so a database kept since then can
// still show one sender's photo, sticker, poll or file under another
// sender's message (see docs/decisions.md). It runs as its own
// goroutine, in batches, so a large table never blocks Run's own
// startup or holds up a live write with one long transaction.

import (
	"context"
	"log"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/connector"
)

// mediaSenderRepairBatchSize bounds how many message_keys rows one
// read and one round of repair calls covers at a time.
const mediaSenderRepairBatchSize = 200

// repairMediaSenders runs this account's one-time media-sender repair
// pass, if it has not already finished and the current sink can
// perform it. Does nothing for a connector under test built without a
// media store, or a sink fake that does not implement the capability.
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

	cleared, completed := c.runMediaSenderRepairBatches(ctx, dev, media, repairer)
	if !completed {
		return
	}

	if err := media.markMediaSenderRepairDone(ctx, time.Now().Unix()); err != nil {
		log.Printf("whatsapp: media sender repair finished but its state was not saved, will retry")
		return
	}
	if cleared > 0 {
		log.Printf("whatsapp: media sender repair cleared %d message(s)", cleared)
	}
}

// runMediaSenderRepairBatches walks every message_keys row in
// mediaSenderRepairBatchSize batches, asking repairer to clear each
// one's message unless its sender agrees. completed is false when ctx
// is cancelled or a batch could not be read, so the caller leaves the
// pass unmarked and a later run retries from the start.
func (c *Connector) runMediaSenderRepairBatches(ctx context.Context, dev device, media *mediaStore, repairer connector.MediaSenderRepairer) (cleared int, completed bool) {
	var after int64
	for {
		if ctx.Err() != nil {
			return cleared, false
		}

		batch, err := media.mediaSenderRepairBatch(ctx, after, mediaSenderRepairBatchSize)
		if err != nil {
			return cleared, false
		}
		if len(batch) == 0 {
			return cleared, true
		}

		for _, cand := range batch {
			sender := repairSenderMatch(ctx, dev, cand)
			changed, _ := repairer.ClearMediaUnlessSender(ctx, c.account.ID, cand.conversationRemoteID, cand.messageRemoteID, sender)
			if changed {
				cleared++
			}
			after = cand.rowID
		}

		if len(batch) < mediaSenderRepairBatchSize {
			return cleared, true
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
// for the same genuine person, so a non-match must never be trusted to
// clear anything (see connector.MediaSenderRepairer's own doc comment
// and docs/decisions.md).
func repairSenderMatch(ctx context.Context, dev device, cand repairCandidate) connector.SenderMatch {
	if cand.senderIdentity == "self" {
		return connector.SenderMatch{Identities: []string{"self"}}
	}

	ids := actorIdentities(ctx, dev, cand.senderIdentity)

	return connector.SenderMatch{Identities: ids, Ambiguous: len(ids) == 1}
}
