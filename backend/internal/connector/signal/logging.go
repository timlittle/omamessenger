package signal

// logging.go points signalmeow's own process-wide logger at this
// account's stderr. signalmeow logs some warn-and-above fields
// unsafely for this project's own privacy rules: a websocket request
// its server push could not recognise is logged whole, request body
// included, and other calls attach Signal's own account identifiers
// (see docs/decisions.md). filterWriter sits between zerolog's JSON
// encoding and logWriter, rebuilding every line from only its level,
// message and error, before any of it reaches the journal this
// helper's own stderr is written to. redactDigitRuns then replaces
// any run of digits long enough to be a phone number in what is left,
// since a message or error signalmeow keeps is plain Go string
// interpolation this package does not control, and an upstream change
// could start putting one there without this filter's own fields
// changing at all.
import (
	"encoding/json"
	"fmt"
	"log"
	"regexp"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
)

// phoneNumberPattern matches a run of digits long enough to be a
// phone number (E164 numbers run at least 7 digits, with an optional
// leading +), so redactDigitRuns can blank one out wherever it
// appears in a kept log field.
var phoneNumberPattern = regexp.MustCompile(`\+?\d{7,}`)

// redactDigitRuns replaces every match of phoneNumberPattern in line
// with a fixed placeholder, never the digits themselves.
func redactDigitRuns(line string) string {
	return phoneNumberPattern.ReplaceAllString(line, "[number]")
}

// SetUpLogging points signalmeow's process-wide logger at out, kept
// to warnings and above since signalmeow logs some fields unsafely
// (see this file's own doc comment), filtered by filterWriter first.
func SetUpLogging(out *log.Logger) {
	signalmeow.SetLogger(zerolog.New(filterWriter{out: logWriter{log: out}}).Level(zerolog.WarnLevel))
}

// filterWriter rebuilds each zerolog record it is given from only its
// level, message and error fields (see filterLogLine), dropping any
// other field signalmeow attached, before handing the reduced line to
// out.
type filterWriter struct {
	out logWriter
}

// Write filters p (see filterLogLine) and passes the result to
// w.out.Write; a line this cannot parse as zerolog's own JSON is
// dropped rather than logged verbatim, since an unfiltered field is
// exactly what this filter exists to keep out.
func (w filterWriter) Write(p []byte) (int, error) {
	line, err := filterLogLine(p)
	if err != nil {
		return len(p), nil //nolint:nilerr // deliberate: see the doc comment above
	}

	return w.out.Write([]byte(line))
}

// safeLogFields is the zerolog record filterLogLine keeps.
type safeLogFields struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Error   string `json:"error"`
}

// filterLogLine parses p as one of zerolog's own JSON records and
// rebuilds it from only its level, message and error, the fields safe
// to log under this project's own privacy rules, with any phone
// number redacted from both (see redactDigitRuns).
func filterLogLine(p []byte) (string, error) {
	var fields safeLogFields
	if err := json.Unmarshal(p, &fields); err != nil {
		return "", fmt.Errorf("signal: parse log line: %w", err)
	}

	line := fields.Level + ": " + redactDigitRuns(fields.Message)
	if fields.Error != "" {
		line += ": " + redactDigitRuns(fields.Error)
	}

	return line, nil
}

// logWriter adapts a standard logger to an io.Writer, so zerolog's own
// warning-and-above output reaches it.
type logWriter struct {
	log *log.Logger
}

// Write logs p as one line, trimming the trailing newline zerolog adds.
func (w logWriter) Write(p []byte) (int, error) {
	n := len(p)
	for n > 0 && (p[n-1] == '\n' || p[n-1] == '\r') {
		n--
	}

	w.log.Print(string(p[:n]))

	return len(p), nil
}
