// Package ratelimit protects the helper's own log output from any one
// flood: a bad protocol message, a repeated diagnostic, a libsignal
// warning storm. Everything the helper writes to stderr passes
// through one shared Writer, so no single noisy source can fill a
// parent process's log or terminal.
package ratelimit

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// Writer wraps an io.Writer with a token bucket: ratePerSecond tokens
// refill every second, up to burst banked at once, and each accepted
// write spends one. A write past the bucket is dropped and counted,
// and the count is reported in a single summary line once the bucket
// has room again, rather than once per drop.
type Writer struct {
	mu sync.Mutex

	out   io.Writer
	rate  float64
	burst float64

	tokens     float64
	last       time.Time
	suppressed int
}

// NewWriter returns a Writer over out, with ratePerSecond tokens
// refilling the bucket every second and burst tokens banked to start.
func NewWriter(out io.Writer, ratePerSecond float64, burst int) *Writer {
	return &Writer{out: out, rate: ratePerSecond, burst: float64(burst), tokens: float64(burst), last: time.Now()}
}

// Write accepts or drops p as one log line under the bucket. It
// always reports success and the full length to the caller: a dropped
// log line is never the caller's own error.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.refill()
	w.flushSuppressed()

	if w.tokens < 1 {
		w.suppressed++
		return len(p), nil
	}

	w.tokens--
	_, err := w.out.Write(p)

	return len(p), err
}

// refill adds tokens for the time elapsed since the last call,
// capped at w.burst.
func (w *Writer) refill() {
	now := time.Now()
	elapsed := now.Sub(w.last).Seconds()
	w.last = now

	w.tokens = min(w.burst, w.tokens+elapsed*w.rate)
}

// flushSuppressed writes one summary line for every line dropped
// since the last one, spending a token the same as any other line, if
// the bucket has room for it.
func (w *Writer) flushSuppressed() {
	if w.suppressed == 0 || w.tokens < 1 {
		return
	}

	w.tokens--
	count := w.suppressed
	w.suppressed = 0

	// Best effort: a failure to report the drop count changes nothing
	// about the line that follows it.
	_, _ = fmt.Fprintf(w.out, "ratelimit: %d log line(s) suppressed\n", count)
}
