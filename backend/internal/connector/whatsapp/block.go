package whatsapp

// block.go implements connector.Blocker: blocking or unblocking a
// contact through WhatsApp's own account-wide block list
// (whatsmeow.Client.UpdateBlocklist, wrapped as device.updateBlocklist
// for testability the same way every other per-contact call here is).
// WhatsApp's API has no equivalent "report as spam" call of its own,
// so this connector does not implement connector.SpamReporter;
// app.Commands.ReportSpam still blocks the contact through this, and
// hides the conversation locally instead (see docs/decisions.md).

import (
	"context"
	"fmt"
	"log"
	"time"

	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

var _ connector.Blocker = (*Connector)(nil)

// blockTimeout bounds how long SetBlocked waits for WhatsApp to accept
// a block or unblock, matching this connector's other per-contact
// calls such as SetPinned and SetArchived.
const blockTimeout = 30 * time.Second

// SetBlocked blocks or unblocks conv's contact with WhatsApp.
func (c *Connector) SetBlocked(ctx context.Context, conv domain.Conversation, blocked bool) error {
	dev, _, err := c.session()
	if err != nil {
		return err
	}

	jid, err := jidFromRemoteID(conv.RemoteID)
	if err != nil {
		return fmt.Errorf("whatsapp: set blocked: %w", err)
	}

	blockCtx, cancel := context.WithTimeout(ctx, blockTimeout)
	defer cancel()
	if err := dev.updateBlocklist(blockCtx, jid, blocked); err != nil {
		return fmt.Errorf("whatsapp: set blocked: %w", err)
	}

	return nil
}

// syncBlocklist reports the service's current blocked contacts, so a
// block made before this run, or on another device, starts out agreed
// here too. Best effort: a failure here must never cost the
// connection Run already has, and the sink given to this run may not
// keep the report at all (see connector.BlockReporter).
func (c *Connector) syncBlocklist(ctx context.Context, dev device, media *mediaStore, sink connector.Sink) {
	reporter, ok := sink.(connector.BlockReporter)
	if !ok {
		return
	}

	blockCtx, cancel := context.WithTimeout(ctx, blockTimeout)
	defer cancel()
	list, err := dev.blocklist(blockCtx)
	if err != nil || list == nil {
		if err != nil {
			logBlocklistSyncFailed(err)
		}
		return
	}

	for _, item := range list.Items {
		if jid, ok := blockedJID(item); ok {
			reporter.Blocked(ctx, c.account.ID, chatID(ctx, dev, media, jid), true)
		}
	}
}

// handleBlocklist reports every contact a live blocklist change leaves
// blocked or unblocked. An "action" change lists exactly what changed;
// any other shape (Telegram calls this "modify": refetch the whole
// list) is handled by re-running syncBlocklist instead.
func (c *Connector) handleBlocklist(ctx context.Context, sink connector.Sink, dev device, media *mediaStore, e *events.Blocklist) {
	if e.Action != events.BlocklistActionDefault {
		c.syncBlocklist(ctx, dev, media, sink)
		return
	}

	reporter, ok := sink.(connector.BlockReporter)
	if !ok {
		return
	}

	for _, change := range e.Changes {
		reporter.Blocked(ctx, c.account.ID, chatID(ctx, dev, media, change.JID), change.Action == events.BlocklistChangeActionBlock)
	}
}

// blockedJID is the phone JID or, lacking one, the LID of an active
// blocklist entry, or false for an inactive one or one with neither
// form resolved yet.
func blockedJID(item types.BlocklistItem) (types.JID, bool) {
	if !item.Active {
		return types.JID{}, false
	}

	if !item.PN.IsEmpty() {
		return item.PN, true
	}
	if !item.LID.IsEmpty() {
		return item.LID, true
	}

	return types.JID{}, false
}

// logBlocklistSyncFailed reports that fetching the service's blocked
// contacts failed, so the block list syncs again on a later run or
// live change rather than being guessed at. The error itself is never
// logged: whatsmeow's own store errors are not guaranteed free of a
// JID or similar detail (see logOrganizeReadFailed).
func logBlocklistSyncFailed(_ error) {
	log.Print("whatsapp: blocked contacts sync failed")
}
