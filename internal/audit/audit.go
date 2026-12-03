// Package audit writes one-line audit records for previews and submission
// attempts. Callers must never pass credential values in the reason.
package audit

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

// Logger writes newline-delimited audit records.
type Logger struct {
	mu  sync.Mutex
	w   io.Writer
	now func() time.Time
}

// New returns a Logger using the real clock.
func New(w io.Writer) *Logger {
	return NewWithClock(w, time.Now)
}

// NewWithClock returns a Logger with an injectable clock, for tests.
func NewWithClock(w io.Writer, now func() time.Time) *Logger {
	return &Logger{w: w, now: now}
}

// Log writes: timestamp action=<action> outcome=<outcome> reason="<reason>".
// The reason is collapsed to a single line. Credential values must not be
// included by the caller.
func (l *Logger) Log(action, outcome, reason string) {
	if l == nil || l.w == nil {
		return
	}
	action = oneLine(action)
	outcome = oneLine(outcome)
	reason = oneLine(reason)
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(
		l.w,
		"%s action=%s outcome=%s reason=%q\n",
		l.now().UTC().Format(time.RFC3339),
		action,
		outcome,
		reason,
	)
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
