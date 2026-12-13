package httpapi

import (
	"context"
	"testing"
	"time"
)

// KJ-UI-R23-001: a lease that stops being renewed must cancel its streams even
// though nothing about the socket has changed.
func TestQuietLeaseCancelsItsStreams(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := newLiveLease(45 * time.Second)
	l.now = func() time.Time { return now }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	unregister := l.register("tab-1", cancel)
	defer unregister()
	if l.count("tab-1") != 1 {
		t.Fatalf("registered streams = %d, want 1", l.count("tab-1"))
	}

	// Still inside the TTL: nothing is cancelled.
	now = now.Add(40 * time.Second)
	if n := l.sweep(); n != 0 {
		t.Fatalf("sweep inside the ttl cancelled %d streams", n)
	}
	if ctx.Err() != nil {
		t.Fatal("stream was cancelled before its lease expired")
	}

	// Past the TTL without a renewal: the stream ends.
	now = now.Add(6 * time.Second)
	if n := l.sweep(); n != 1 {
		t.Fatalf("sweep after the ttl cancelled %d streams, want 1", n)
	}
	if ctx.Err() == nil {
		t.Fatal("expired lease left its stream running")
	}
	if l.count("tab-1") != 0 {
		t.Fatalf("expired lease still holds %d streams", l.count("tab-1"))
	}
}

// A page that keeps renewing is never cut off, however long it watches.
func TestRenewedLeaseKeepsWatching(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := newLiveLease(45 * time.Second)
	l.now = func() time.Time { return now }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	unregister := l.register("tab-2", cancel)
	defer unregister()

	for i := 0; i < 10; i++ {
		now = now.Add(10 * time.Second)
		l.touch("tab-2")
		if n := l.sweep(); n != 0 {
			t.Fatalf("renewed lease was cancelled at step %d", i)
		}
	}
	if ctx.Err() != nil {
		t.Fatal("renewed lease ended its stream")
	}
}

// Leaving the page releases at once; it does not wait for the TTL.
func TestReleaseEndsEveryStreamOfTheLease(t *testing.T) {
	l := newLiveLease(45 * time.Second)
	ctxs := make([]context.Context, 3)
	cancels := make([]context.CancelFunc, 3)
	for i := range ctxs {
		ctxs[i], cancels[i] = context.WithCancel(context.Background())
		defer cancels[i]()
		l.register("tab-3", cancels[i])
	}
	if n := l.release("tab-3"); n != 3 {
		t.Fatalf("release ended %d streams, want 3", n)
	}
	for i, ctx := range ctxs {
		if ctx.Err() == nil {
			t.Fatalf("stream %d survived the release", i)
		}
	}
	if l.count("tab-3") != 0 {
		t.Fatalf("released lease still holds %d streams", l.count("tab-3"))
	}
}

// A handler that finishes on its own unregisters; the lease is then dropped once
// it is also quiet, so the registry cannot grow with dead tabs.
func TestFinishedStreamsLeaveNoEntryBehind(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := newLiveLease(45 * time.Second)
	l.now = func() time.Time { return now }

	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	unregister := l.register("tab-4", cancel)
	unregister()
	if l.count("tab-4") != 0 {
		t.Fatalf("unregistered stream still counted: %d", l.count("tab-4"))
	}
	now = now.Add(46 * time.Second)
	l.sweep()
	l.mu.Lock()
	_, still := l.entries["tab-4"]
	l.mu.Unlock()
	if still {
		t.Fatal("quiet lease with no streams was kept")
	}
}

// One tab's expiry must not touch another tab's streams.
func TestOneLeaseExpiresWithoutTouchingAnother(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	l := newLiveLease(45 * time.Second)
	l.now = func() time.Time { return now }

	quiet, cancelQuiet := context.WithCancel(context.Background())
	defer cancelQuiet()
	l.register("quiet", cancelQuiet)

	busy, cancelBusy := context.WithCancel(context.Background())
	defer cancelBusy()
	l.register("busy", cancelBusy)

	now = now.Add(30 * time.Second)
	l.touch("busy")
	now = now.Add(20 * time.Second)
	if n := l.sweep(); n != 1 {
		t.Fatalf("sweep ended %d streams, want 1", n)
	}
	if quiet.Err() == nil {
		t.Fatal("quiet tab was not reclaimed")
	}
	if busy.Err() != nil {
		t.Fatal("renewed tab was reclaimed by another tab's expiry")
	}
}
