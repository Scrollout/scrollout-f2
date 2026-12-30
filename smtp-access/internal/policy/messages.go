package policy

import (
	"sync"
	"time"

	"github.com/Scrollout/scrollout-f2-gateway/smtp-access/internal/revisions"
)

// maxMessages limits the memory. If a message is lost, its next recipient counts as a first one,
// and the check of all recipients in package messagesettings still refuses a second domain.
const maxMessages = 100_000

type message struct {
	revision revisions.Number
	domain   string
}

// messages remembers each message until a time after its first recipient.
type messages struct {
	keep  time.Duration
	limit int

	mutex sync.Mutex
	known map[string]message
	// All instances in the order of their start.
	order []started
}

type started struct {
	instance string
	at       time.Time
}

func newMessages(keep time.Duration, limit int) *messages {
	return &messages{keep: keep, limit: limit, known: map[string]message{}}
}

func (m *messages) find(instance string) (message, bool) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.forget()
	found, known := m.known[instance]
	return found, known
}

func (m *messages) add(instance string, added message) {
	m.mutex.Lock()
	defer m.mutex.Unlock()
	m.known[instance] = added
	m.order = append(m.order, started{instance, time.Now()})
	m.forget()
}

func (m *messages) forget() {
	for len(m.order) > 0 && (len(m.order) > m.limit || time.Since(m.order[0].at) >= m.keep) {
		delete(m.known, m.order[0].instance)
		m.order = m.order[1:]
	}
}
