package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type AuditLog struct {
	path string
	mu   sync.Mutex
}

type AuditEvent struct {
	ID               string    `json:"id"`
	Time             time.Time `json:"time"`
	Action           string    `json:"action"`
	Outcome          string    `json:"outcome"`
	Reason           string    `json:"reason,omitempty"`
	TransactionID    string    `json:"transactionId,omitempty"`
	SubmissionNumber string    `json:"submissionNumber,omitempty"`
	PayloadSHA256    string    `json:"payloadSha256,omitempty"`
	GatewayURL       string    `json:"gatewayUrl,omitempty"`
	GatewayTest      bool      `json:"gatewayTest,omitempty"`
	HTTPStatus       int       `json:"httpStatus,omitempty"`
	DurationMS       int64     `json:"durationMs,omitempty"`
	RemoteAddr       string    `json:"remoteAddr,omitempty"`
	Missing          []string  `json:"missing,omitempty"`
}

func NewAuditLog(path string) *AuditLog {
	return &AuditLog{path: path}
}

func (a *AuditLog) Path() string {
	return a.path
}

func (a *AuditLog) Append(event AuditEvent) error {
	_, err := a.AppendEvent(event)
	return err
}

// AppendEvent writes one append-only JSONL audit record and returns the event
// with the generated ID/timestamp filled in.
func (a *AuditLog) AppendEvent(event AuditEvent) (AuditEvent, error) {
	if a == nil {
		return event, fmt.Errorf("audit log is not configured")
	}
	if strings.TrimSpace(a.path) == "" {
		return event, fmt.Errorf("audit log path is empty")
	}
	if event.ID == "" {
		id, err := newEventID()
		if err != nil {
			return event, fmt.Errorf("generate audit event id: %w", err)
		}
		event.ID = id
	}
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	} else {
		event.Time = event.Time.UTC()
	}

	line, err := json.Marshal(event)
	if err != nil {
		return event, fmt.Errorf("encode audit event: %w", err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	dir := filepath.Dir(a.path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return event, fmt.Errorf("create audit directory %q: %w", dir, err)
		}
	}
	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return event, fmt.Errorf("open audit log %q: %w", a.path, err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return event, fmt.Errorf("write audit log %q: %w", a.path, err)
	}
	if err := f.Sync(); err != nil {
		return event, fmt.Errorf("sync audit log %q: %w", a.path, err)
	}
	return event, nil
}

func (a *AuditLog) Tail(limit int) ([]AuditEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	f, err := os.Open(a.path)
	if err != nil {
		if os.IsNotExist(err) {
			return []AuditEvent{}, nil
		}
		return nil, fmt.Errorf("open audit log: %w", err)
	}
	defer f.Close()

	var events []AuditEvent
	scanner := bufio.NewScanner(f)
	// Audit lines are small JSON documents, but allow a generous line size.
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event AuditEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read audit log: %w", err)
	}
	if len(events) > limit {
		events = events[len(events)-limit:]
	}
	return events, nil
}

func (a *AuditLog) Writable() bool {
	if a == nil || strings.TrimSpace(a.path) == "" {
		return false
	}
	dir := filepath.Dir(a.path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return false
		}
	}
	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func newEventID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "evt_" + hex.EncodeToString(b), nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
