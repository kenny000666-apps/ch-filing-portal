package audit

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestLogFormatAndSingleLine(t *testing.T) {
	var buf bytes.Buffer
	clock := func() time.Time {
		return time.Date(2026, time.December, 3, 12, 34, 56, 0, time.UTC)
	}
	logger := NewWithClock(&buf, clock)
	logger.Log("submit", "failure", "missing required environment variable CH_PRESENTER_ID\nsecond line")

	got := buf.String()
	wantParts := []string{
		"2026-12-03T12:34:56Z",
		"action=submit",
		"outcome=failure",
		`reason="missing required environment variable CH_PRESENTER_ID second line"`,
	}
	for _, want := range wantParts {
		if !strings.Contains(got, want) {
			t.Errorf("log line missing %q: %q", want, got)
		}
	}
	if strings.Count(got, "\n") != 1 {
		t.Errorf("log output must be exactly one line, got %q", got)
	}
}

func TestNilLoggerIsSafe(t *testing.T) {
	var logger *Logger
	logger.Log("preview", "success", "no panic")
}
