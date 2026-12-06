// Package mail defines the outgoing message and the Sender seam. The SMTP adapter
// implements Sender; tests use an in-memory one.
package mail

import (
	"context"
	"sync"
)

// Message is one plain-text email.
type Message struct {
	To      string
	Subject string
	Text    string
}

// Sender delivers a message or returns why it could not. A nil error means the server
// accepted it.
type Sender interface {
	Send(ctx context.Context, m Message) error
}

// Memory keeps every message it is given. It is the test Sender.
type Memory struct {
	mu   sync.Mutex // guards msgs
	msgs []Message
}

// Send implements Sender.
func (m *Memory) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
	return nil
}

// Messages returns a copy of what was sent, oldest first.
func (m *Memory) Messages() []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Message(nil), m.msgs...)
}
