package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kanjia/internal/store"
)

func TestClipInventoryCountsSharedPathReferences(t *testing.T) {
	r := newTestRuntime(t)
	ctx := context.Background()
	clipInventoryCache.Lock()
	clipInventoryCache.valid = false
	clipInventoryCache.Unlock()
	t.Cleanup(func() {
		clipInventoryCache.Lock()
		clipInventoryCache.valid = false
		clipInventoryCache.Unlock()
	})

	clips := r.cfg.ClipsDir()
	if clips == "" {
		t.Fatal("clips dir not configured")
	}
	shared := filepath.Join(clips, "shared.mp4")
	if err := os.WriteFile(shared, make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(clips, "gone.mp4")

	base := time.Now().UnixMilli() - 60_000
	insert := func() int64 {
		id, err := r.st.InsertEvent(ctx, store.Event{
			LensID: "cam1#1", Type: "motion", StartMS: base, EndMS: base + 1000,
			Detections: "[]",
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	e1, e2, e3, e4 := insert(), insert(), insert(), insert()
	exec := func(q string, args ...any) {
		if _, err := r.st.ExecWrite(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE events SET clip_path=?, clip_status='ready' WHERE id=?", shared, e1)
	exec("UPDATE events SET clip_path=?, clip_status='ready' WHERE id=?", shared, e2)
	exec("UPDATE events SET clip_path=?, clip_status='ready' WHERE id=?", missing, e3)
	exec("UPDATE events SET clip_path='', clip_status='pending' WHERE id=?", e4)

	inv, err := r.ClipInventory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inv.RefCount != 3 || inv.Verified != 2 || inv.Missing != 1 || inv.Unknown != 0 {
		t.Fatalf("inventory refs=%d verified=%d missing=%d unknown=%d, want 3/2/1/0",
			inv.RefCount, inv.Verified, inv.Missing, inv.Unknown)
	}
	if inv.KnownBytes != 100 {
		t.Fatalf("known bytes = %d, want 100 (bytes counted once per distinct file)", inv.KnownBytes)
	}
	if inv.Pending != 1 || inv.Unverified != 1 {
		t.Fatalf("pending=%d unverified=%d, want 1/1", inv.Pending, inv.Unverified)
	}
}
