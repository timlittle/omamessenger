package server

import (
	"strings"
	"testing"
)

// Internal test: the HTML-escaping setting lives on the stream's own
// encoder, which server_test's black-box session only reaches through
// a jsonrpc2.Conn that decodes before a test could see the raw bytes.

// fakeReadWriteCloser is a minimal io.ReadWriteCloser over a
// strings.Builder, enough to drive plainStream's WriteObject without a
// real connection.
type fakeReadWriteCloser struct {
	strings.Builder
}

func (fakeReadWriteCloser) Read([]byte) (int, error) { return 0, nil }
func (fakeReadWriteCloser) Close() error             { return nil }

// TestPlainStream_WriteObjectLeavesHTMLUnescaped checks the stream
// used for every reply and event writes "<", ">" and "&" as themselves,
// not Go's default escaped form ("<" for "<", and the like): this
// is a stdio pipe to our own helper, never a browser, and the sixfold
// inflation was most of what pushed a large message's own line past
// what the UI could parse without stalling.
func TestPlainStream_WriteObjectLeavesHTMLUnescaped(t *testing.T) {
	var rw fakeReadWriteCloser
	stream := newPlainStream(&rw)

	if err := stream.WriteObject(struct {
		Text string `json:"text"`
	}{Text: "<b>&</b>"}); err != nil {
		t.Fatalf("WriteObject: %v", err)
	}

	got := rw.String()
	if !strings.Contains(got, "<b>&</b>") {
		t.Fatalf("WriteObject wrote %q, want the literal text unescaped", got)
	}
	if strings.Contains(got, "u003c") {
		t.Fatalf("WriteObject wrote %q, want HTML escaping off", got)
	}
}
