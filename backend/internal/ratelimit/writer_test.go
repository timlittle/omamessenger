package ratelimit_test

import (
	"bytes"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/timlittle/omamessenger/backend/internal/ratelimit"
)

// TestWriter_PassesABurstThenDropsExcess confirms a writer may use up
// to burst lines right away, and that anything past the burst is
// dropped rather than written.
func TestWriter_PassesABurstThenDropsExcess(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := ratelimit.NewWriter(&buf, 20, 5)

	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte("line\n")); err != nil {
			t.Fatalf("Write() = %v, want no error within the burst", err)
		}
	}
	if _, err := w.Write([]byte("dropped\n")); err != nil {
		t.Fatalf("Write() = %v, want no error even when dropped", err)
	}

	got := buf.String()
	if strings.Count(got, "line\n") != 5 {
		t.Errorf("wrote %q, want exactly the 5-line burst", got)
	}
	if strings.Contains(got, "dropped") {
		t.Errorf("wrote %q, want the line past the burst dropped", got)
	}
}

// TestWriter_ReportsSuppressedCountOnceTheBucketRefills confirms lines
// dropped past the burst are counted and reported in a single summary
// line, once the bucket has room again - not one line per drop.
func TestWriter_ReportsSuppressedCountOnceTheBucketRefills(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		w := ratelimit.NewWriter(&buf, 5, 5)

		for i := 0; i < 5; i++ {
			_, _ = w.Write([]byte("line\n"))
		}
		_, _ = w.Write([]byte("extra one\n"))
		_, _ = w.Write([]byte("extra two\n"))
		_, _ = w.Write([]byte("extra three\n"))

		time.Sleep(time.Second)
		synctest.Wait()

		_, _ = w.Write([]byte("after\n"))

		got := buf.String()
		if !strings.Contains(got, "3 log line(s) suppressed") {
			t.Errorf("log = %q, want a summary line reporting 3 suppressed lines", got)
		}
		if !strings.Contains(got, "after\n") {
			t.Errorf("log = %q, want the next line through once the bucket refilled", got)
		}
		if strings.Contains(got, "extra") {
			t.Errorf("log = %q, want none of the dropped lines written verbatim", got)
		}
	})
}

// TestWriter_NeverErrorsOnADroppedLine confirms a dropped line is
// never reported back to the caller as a write failure: logging is
// best effort, and a caller must never treat a drop as its own error.
func TestWriter_NeverErrorsOnADroppedLine(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	w := ratelimit.NewWriter(&buf, 1, 1)

	_, _ = w.Write([]byte("first\n"))
	n, err := w.Write([]byte("second\n"))
	if err != nil {
		t.Errorf("Write() error = %v, want nil even when dropped", err)
	}
	if n != len("second\n") {
		t.Errorf("Write() n = %d, want len(p) even when dropped", n)
	}
}
