package httpapi

import (
	"context"
	"sync"
	"time"
)

// A tab that watches live video keeps a lease (KJ-UI-R23-001).
//
// The write deadline in handlers_live.go only notices a client that stops
// reading. A tab whose JavaScript is frozen, throttled in the background or
// killed without a pagehide keeps accepting bytes, so its socket stays healthy
// and the stream would live for ever. The lease models the thing the socket
// cannot express: the operator's intent to keep watching.
//
// The page renews its lease while it is on #/live. A stream whose lease has not
// been renewed for liveLeaseTTL is cancelled even though its socket is fine. The
// lease is per browser tab, not per lens, so it costs one small request every
// ten seconds instead of a heartbeat per stream — the page only has six
// connections and the media already uses four of them.
const (
	liveLeaseTTL  = 45 * time.Second
	liveLeaseTick = 5 * time.Second
)

type leaseEntry struct {
	last    time.Time
	next    int
	cancels map[int]context.CancelFunc
}

type liveLease struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]*leaseEntry
}

func newLiveLease(ttl time.Duration) *liveLease {
	if ttl <= 0 {
		ttl = liveLeaseTTL
	}
	return &liveLease{ttl: ttl, now: time.Now, entries: make(map[string]*leaseEntry)}
}

// touch creates the lease or renews it, and reports the lifetime it now has.
func (l *liveLease) touch(id string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[id]
	if e == nil {
		e = &leaseEntry{cancels: make(map[int]context.CancelFunc)}
		l.entries[id] = e
	}
	e.last = l.now()
	return l.ttl
}

// register ties one stream's cancel function to a lease and returns the function
// that unregisters it when the handler finishes on its own.
func (l *liveLease) register(id string, cancel context.CancelFunc) func() {
	l.mu.Lock()
	e := l.entries[id]
	if e == nil {
		e = &leaseEntry{cancels: make(map[int]context.CancelFunc)}
		l.entries[id] = e
	}
	e.last = l.now()
	n := e.next
	e.next++
	e.cancels[n] = cancel
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		if cur := l.entries[id]; cur != nil {
			delete(cur.cancels, n)
			if len(cur.cancels) == 0 && l.now().Sub(cur.last) > l.ttl {
				delete(l.entries, id)
			}
		}
		l.mu.Unlock()
	}
}

// release ends the lease now: every stream registered under it is cancelled.
func (l *liveLease) release(id string) int {
	l.mu.Lock()
	e := l.entries[id]
	delete(l.entries, id)
	l.mu.Unlock()
	if e == nil {
		return 0
	}
	for _, cancel := range e.cancels {
		cancel()
	}
	return len(e.cancels)
}

// sweep cancels the streams of every lease that has gone quiet for longer than
// the TTL and reports how many streams it ended.
func (l *liveLease) sweep() int {
	now := l.now()
	l.mu.Lock()
	var dead []context.CancelFunc
	for id, e := range l.entries {
		if now.Sub(e.last) <= l.ttl {
			continue
		}
		for _, cancel := range e.cancels {
			dead = append(dead, cancel)
		}
		delete(l.entries, id)
	}
	l.mu.Unlock()
	for _, cancel := range dead {
		cancel()
	}
	return len(dead)
}

// count is how many streams a lease still holds; used by tests and diagnostics.
func (l *liveLease) count(id string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e := l.entries[id]; e != nil {
		return len(e.cancels)
	}
	return 0
}
