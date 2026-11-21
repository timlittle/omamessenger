//go:build cgo

package main

import (
	"log"

	"github.com/timlittle/omamessenger/backend/internal/connector"
	"github.com/timlittle/omamessenger/backend/internal/connector/signal"
)

// signalProviders returns the Signal provider: this build was linked
// against libsignal-ffi. Only nofake.go's own providers() calls this,
// so golangci-lint's fake-tagged build sees it as unused rather than
// missing its one, real-build-only caller.
func signalProviders() []connector.Provider { //nolint:unused // deliberate: nofake.go calls this, excluded from the fake-tagged build golangci-lint analyzes (see .golangci.yml)
	return []connector.Provider{signal.Provider{}}
}

// signalSetUpLogging points signalmeow's own logger at out.
func signalSetUpLogging(out *log.Logger) {
	signal.SetUpLogging(out)
}
