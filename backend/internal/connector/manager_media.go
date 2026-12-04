package connector

// manager_media.go holds Manager's two media-download entry points,
// split out of manager.go to keep that file under its line limit.

import (
	"context"
	"fmt"

	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// FetchMedia asks the conversation's connector to download a message's
// media; see MediaFetcher.FetchMedia for what dest's fields mean.
// messageSenderID is the app's own record of who sent the message,
// passed on to a connector that asked for it through
// SenderMediaFetcher, to check against its own cached key (see
// Manager.React's own doc comment).
func (m *Manager) FetchMedia(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string, dest MediaDestination) error {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return err
	}

	if sf, ok := c.(SenderMediaFetcher); ok {
		return sf.FetchMediaAs(ctx, conv, messageRemoteID, messageSenderID, dest)
	}

	fetcher, ok := c.(MediaFetcher)
	if !ok {
		return fmt.Errorf("connector: %w: %q", ErrNoMedia, conv.AccountID)
	}

	return fetcher.FetchMedia(ctx, conv, messageRemoteID, dest.Path, dest.Auto)
}

// CheckMediaSender asks the conversation's connector whether
// messageSenderID agrees with its own saved key for messageRemoteID,
// without downloading anything, for a caller about to serve a cached
// copy (see SenderCheckingMediaFetcher). A connector that cannot
// check this, or none at all for the account, trivially agrees: there
// is nothing on record to disagree with.
func (m *Manager) CheckMediaSender(ctx context.Context, conv domain.Conversation, messageRemoteID, messageSenderID string) (bool, error) {
	c, err := m.connectorFor(conv.AccountID)
	if err != nil {
		return true, nil //nolint:nilerr // deliberate: no connector means nothing on record to disagree with
	}

	checker, ok := c.(SenderCheckingMediaFetcher)
	if !ok {
		return true, nil
	}

	return checker.CheckMediaSender(ctx, conv, messageRemoteID, messageSenderID)
}
