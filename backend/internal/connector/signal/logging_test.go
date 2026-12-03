package signal

import (
	"bytes"
	"log"
	"testing"
)

// TestLogWriter_TrimsNewline checks that a logged line's trailing
// newline, which zerolog always writes, does not become a blank line
// in the standard logger's own output.
func TestLogWriter_TrimsNewline(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := logWriter{log: log.New(&buf, "", 0)}

	n, err := w.Write([]byte("hello\n"))
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if n != len("hello\n") {
		t.Errorf("Write() = %d, want %d", n, len("hello\n"))
	}
	if got := buf.String(); got != "hello\n" {
		t.Errorf("logged = %q, want %q", got, "hello\n")
	}
}

// TestLogWriter_NoTrailingNewline checks a line with no trailing
// newline is logged unchanged.
func TestLogWriter_NoTrailingNewline(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := logWriter{log: log.New(&buf, "", 0)}

	if _, err := w.Write([]byte("hello")); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if got := buf.String(); got != "hello\n" {
		t.Errorf("logged = %q, want %q", got, "hello\n")
	}
}

// TestSetUpLogging_DoesNotPanic checks that pointing signalmeow's
// logger at a standard logger does not panic.
func TestSetUpLogging_DoesNotPanic(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	SetUpLogging(log.New(&buf, "", 0))
}

// TestFilterLogLine_KeepsOnlyLevelMessageAndError confirms a field
// signalmeow attached beyond those three, such as a websocket
// request's own raw body, never survives the filter.
func TestFilterLogLine_KeepsOnlyLevelMessageAndError(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		line string
		want string
	}{
		{
			name: "message alone",
			line: `{"level":"warn","message":"Unknown websocket request message"}`,
			want: "warn: Unknown websocket request message",
		},
		{
			name: "message and error",
			line: `{"level":"warn","error":"session not found","message":"Failed to fetch keys for recipient"}`,
			want: "warn: Failed to fetch keys for recipient: session not found",
		},
		{
			name: "an unsafe field is dropped",
			line: `{"level":"warn","message":"Unknown websocket request message","req":{"body":"ZmFrZSBjaXBoZXJ0ZXh0"}}`,
			want: "warn: Unknown websocket request message",
		},
		{
			name: "an identifier field is dropped",
			line: `{"level":"warn","message":"Failed to fetch keys for recipient","recipient_id":"9b2f..."}`,
			want: "warn: Failed to fetch keys for recipient",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := filterLogLine([]byte(c.line))
			if err != nil || got != c.want {
				t.Errorf("filterLogLine(%q) = %q, %v; want %q", c.line, got, err, c.want)
			}
		})
	}
}

// TestFilterLogLine_RejectsUnparsableInput confirms a line that is not
// zerolog's own JSON is refused rather than passed through, so an
// unexpected shape cannot smuggle an unfiltered field past the filter.
func TestFilterLogLine_RejectsUnparsableInput(t *testing.T) {
	t.Parallel()

	if _, err := filterLogLine([]byte("not json")); err == nil {
		t.Error("filterLogLine(not json) = nil error, want one")
	}
}

// TestFilterWriter_DropsAnUnparsableLineRatherThanLogItVerbatim
// confirms filterWriter never falls back to logging raw, unfiltered
// bytes when it cannot parse them as zerolog's own JSON.
func TestFilterWriter_DropsAnUnparsableLineRatherThanLogItVerbatim(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := filterWriter{out: logWriter{log: log.New(&buf, "", 0)}}

	n, err := w.Write([]byte("not json\n"))
	if err != nil || n != len("not json\n") {
		t.Fatalf("Write() = %d, %v", n, err)
	}
	if buf.Len() != 0 {
		t.Errorf("logged = %q, want nothing for an unparsable line", buf.String())
	}
}

// TestFilterWriter_LogsAFilteredLine confirms a real zerolog record
// reaches the underlying logger reduced to level and message.
func TestFilterWriter_LogsAFilteredLine(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := filterWriter{out: logWriter{log: log.New(&buf, "", 0)}}

	line := `{"level":"warn","message":"Received rate limited"}` + "\n"
	if _, err := w.Write([]byte(line)); err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if got := buf.String(); got != "warn: Received rate limited\n" {
		t.Errorf("logged = %q, want %q", got, "warn: Received rate limited\n")
	}
}
