package fake

import (
	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/domain"
)

// Provider is a connector.Provider for a fake account, so the fake
// build's own accounts.add never reaches the network: Prepare and Forget
// have nothing to do, and Connect hands back a fresh, scriptless fake
// connector that connects at once with no seeded conversations. New and
// NewDemo's own connectors already cover scripted scenarios; an account
// added this way exists only to prove accounts.add itself never starts
// a real WhatsApp or Telegram sign-in in this build.
type Provider struct {
	// ServiceID is the service this provider answers for ("whatsapp",
	// "telegram" or "signal").
	ServiceID string
	// DisplayName is the name the UI shows for it.
	DisplayName string
}

var _ connector.Provider = Provider{}

// Service returns the service id this provider handles.
func (p Provider) Service() string {
	return p.ServiceID
}

// Name returns the human-readable name the UI shows.
func (p Provider) Name() string {
	return p.DisplayName
}

// Prepare does nothing: a fake account needs nothing saved before it
// first connects.
func (Provider) Prepare(_, _ string, _ map[string]string) error {
	return nil
}

// Connect returns a fresh fake connector for account, with no scripted
// conversations.
func (Provider) Connect(account domain.Account, _ string) connector.Connector {
	return newConnector(accountScript{account: account})
}

// Forget does nothing: a fake account has nothing on disk to delete.
func (Provider) Forget(_, _ string) error {
	return nil
}
