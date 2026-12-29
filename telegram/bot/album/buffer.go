// Package album groups observed Telegram media messages in bounded memory.
// A quiet period is not evidence that an album is complete. Applications own
// acknowledgement, durable state, late arrivals and output reconciliation.
package album

import (
	"cmp"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/mymmrac/telego"
)

// Key identifies a media group within one bot's chat or connected account.
// Use a separate Buffer per bot.
type Key struct {
	ChatID               int64
	MediaGroupID         string
	BusinessConnectionID string
	GuestQueryID         string
}

// KeyOf reports the group of an ordinary observed media message. Messages
// without a group or positive message ID are not candidates.
func KeyOf(message telego.Message) (Key, bool) {
	if message.Chat.ID == 0 || message.MessageID <= 0 || message.MediaGroupID == "" {
		return Key{}, false
	}
	return Key{
		ChatID: message.Chat.ID, MediaGroupID: message.MediaGroupID,
		BusinessConnectionID: message.BusinessConnectionID, GuestQueryID: message.GuestQueryID,
	}, true
}

// Group contains the observed messages in ascending MessageID order. It does
// not imply that all messages have arrived.
type Group struct {
	Key      Key
	Messages []telego.Message
}

// Options bounds the number of pending groups, the quiet period after the
// latest unique message, and maximum time since the first unique message.
type Options struct {
	MaxGroups int
	Quiet     time.Duration
	MaxAge    time.Duration
}

const maxMessages = 10 // Telegram's media group size.

// Buffer is a concurrent, volatile, bot-scoped collection. It starts no
// goroutines and never evicts data implicitly. Create it using New.
type Buffer struct {
	mu      sync.Mutex
	options Options
	groups  map[Key]*pending
}

type pending struct {
	first, last time.Time
	messages    []telego.Message
}

// New creates a buffer with explicit positive capacity and timing bounds.
func New(options Options) (*Buffer, error) {
	if options.MaxGroups <= 0 || options.Quiet <= 0 || options.MaxAge < options.Quiet {
		return nil, errors.New("album: invalid limits")
	}
	return &Buffer{options: options, groups: make(map[Key]*pending)}, nil
}

// Add buffers one new message. A duplicate MessageID within a pending group
// returns false without extending its quiet period. Capacity or expiry errors
// do not remove or change pending messages; flush explicitly before retrying.
// Nested message data is retained as provided; do not mutate it after Add.
func (b *Buffer) Add(now time.Time, message telego.Message) (bool, error) {
	key, ok := KeyOf(message)
	if !ok {
		return false, errors.New("album: message has no valid group")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	group := b.groups[key]
	if group == nil {
		if len(b.groups) >= b.options.MaxGroups {
			return false, errors.New("album: pending group limit reached")
		}
		group = &pending{first: now, last: now}
		b.groups[key] = group
	} else {
		for _, m := range group.messages {
			if m.MessageID == message.MessageID {
				return false, nil
			}
		}
		if b.due(now, group) {
			return false, errors.New("album: flush due group before adding")
		}
		if len(group.messages) >= maxMessages {
			return false, errors.New("album: group message limit reached")
		}
	}
	group.messages = append(group.messages, message)
	if now.After(group.last) {
		group.last = now
	}
	return true, nil
}

// Flush removes a pending group and transfers its observed messages to the
// caller. No duplicate history is retained after removal.
func (b *Buffer) Flush(key Key) (Group, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	p := b.groups[key]
	if p == nil {
		return Group{}, false
	}
	return b.take(key, p), true
}

// FlushDue removes groups whose quiet period or maximum age has elapsed.
// Output order is deterministic by group identity. This is not proof of a
// complete album; late messages are the application's responsibility.
func (b *Buffer) FlushDue(now time.Time) []Group {
	return b.flush(func(p *pending) bool { return b.due(now, p) })
}

// FlushAll removes all pending groups in deterministic group identity order,
// for example when explicitly draining an application.
func (b *Buffer) FlushAll() []Group {
	return b.flush(func(*pending) bool { return true })
}

func (b *Buffer) flush(ready func(*pending) bool) []Group {
	b.mu.Lock()
	defer b.mu.Unlock()
	var groups []Group
	for key, p := range b.groups {
		if ready(p) {
			groups = append(groups, b.take(key, p))
		}
	}
	slices.SortFunc(groups, func(a, c Group) int {
		return cmp.Or(
			cmp.Compare(a.Key.ChatID, c.Key.ChatID),
			cmp.Compare(a.Key.BusinessConnectionID, c.Key.BusinessConnectionID),
			cmp.Compare(a.Key.GuestQueryID, c.Key.GuestQueryID),
			cmp.Compare(a.Key.MediaGroupID, c.Key.MediaGroupID),
		)
	})
	return groups
}

func (b *Buffer) due(now time.Time, p *pending) bool {
	return now.Sub(p.last) >= b.options.Quiet || now.Sub(p.first) >= b.options.MaxAge
}

func (b *Buffer) take(key Key, p *pending) Group {
	delete(b.groups, key)
	slices.SortFunc(p.messages, func(a, c telego.Message) int {
		return cmp.Compare(a.MessageID, c.MessageID)
	})
	return Group{Key: key, Messages: p.messages}
}
