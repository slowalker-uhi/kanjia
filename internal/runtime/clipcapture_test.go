package runtime

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"kanjia/internal/media"
	"kanjia/internal/recorder"
	"kanjia/internal/store"
)

func clipKey(ptsUS int64) media.Frame {
	nal := func(b ...byte) []byte { return append([]byte{0, 0, 0, 1}, b...) }
	data := nal(0x67, 0x42, 0x00, 0x1e, 0x95, 0xa8, 0x28, 0x0f, 0x00, 0x44, 0xfc, 0xb8, 0x08, 0x80)
	data = append(data, nal(0x68, 0xce, 0x3c, 0x80)...)
	data = append(data, nal(0x65, 0x88, 0x84, 0x00, 0x33, 0xff)...)
	return media.Frame{Codec: media.CodecH264, Keyframe: true, HasParams: true, PTS: ptsUS, Data: data, Lens: "cam#1"}
}

func clipInter(ptsUS int64) media.Frame {
	payload := make([]byte, 400)
	return media.Frame{Codec: media.CodecH264, PTS: ptsUS, Data: append([]byte{0, 0, 0, 1, 0x41, 0x9a}, payload...), Lens: "cam#1"}
}

func clipTestRuntime(t *testing.T) (*Runtime, *recorder.Manager) {
	t.Helper()
	r := newTestRuntime(t)
	r.ctx = context.Background()
	r.cfg.Storage.EventClipEnabled = true
	r.cfg.Storage.EventClipPreSec = 5
	r.cfg.Storage.EventClipPostSec = 5
	mgr := recorder.NewManager(recorder.Options{
		Root: r.cfg.Storage.RecordingsDir, ClipPre: 5 * time.Second, ClipMax: 12 << 20,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	r.rec = mgr
	mgr.SetLens("cam#1", true)
	r.clips = newClipManager(r)
	t.Cleanup(r.clips.close)
	return r, mgr
}

func TestClipKeepsDistinctRTSPPicturesFromOneRead(t *testing.T) {
	r, mgr := clipTestRuntime(t)
	defer mgr.Close()
	base := time.Now().UnixMicro()
	key, p := clipKey(base), clipInter(base)
	key.RTSPReadPTS, p.RTSPReadPTS = true, true
	key.Seq, p.Seq = 1, 2
	mgr.Write(key)
	mgr.Write(p)
	ev := store.Event{ID: 1, LensID: key.Lens, Type: "motion"}
	if !r.clips.register(ev, time.UnixMicro(base), "motion", 1, mgr.LensGeneration(ev.LensID)) {
		t.Fatal("register")
	}
	r.clips.feed(p) // duplicate of snapshot tail
	p.Seq++
	r.clips.feed(p)
	r.clips.feed(p) // duplicate of live tail
	r.clips.mu.Lock()
	defer r.clips.mu.Unlock()
	frames := r.clips.sessions[key.Lens][0].frames
	if len(frames) != 3 || frames[1].Seq != 2 || frames[2].Seq != 3 {
		t.Fatalf("same-read frames lost or duplicated: %d", len(frames))
	}
	if _, _, ok := clipContinuity(frames, base); !ok {
		t.Fatal("ordered same-read pictures rejected")
	}
	for _, bad := range [][]media.Frame{{p, p}, {p, key}, {clipKey(base), clipInter(base)}} {
		if _, _, ok := clipContinuity(bad, base); ok {
			t.Fatal("duplicate, reversed or unmarked timestamps accepted")
		}
	}
}

func TestClipManagerWritesClipFromRingAndFeed(t *testing.T) {
	r, mgr := clipTestRuntime(t)
	ctx := context.Background()
	base := time.Now().Add(-20 * time.Second).UnixMicro()
	// 4 seconds of pre-roll frames in the recorder ring (1s GOP).
	for i := 0; i < 4; i++ {
		pts := base + int64(i)*1_000_000
		mgr.Write(clipKey(pts))
		mgr.Write(clipInter(pts + 500_000))
	}
	ev := store.Event{LensID: "cam#1", Type: "motion", Level: 1, StartMS: (base + 5_000_000) / 1000, EndMS: (base + 10_000_000) / 1000}
	id, err := r.st.InsertEvent(ctx, ev)
	if err != nil {
		t.Fatalf("insert event: %v", err)
	}
	ev.ID = id
	anchor := time.UnixMicro(base + 5_000_000)
	gen, gerr := r.st.BumpEventClipGen(ctx, id)
	if gerr != nil {
		t.Fatalf("bump gen: %v", gerr)
	}
	r.clips.register(ev, anchor, "motion", gen, mgr.LensGeneration(ev.LensID))
	// Post-roll frames until the deadline (anchor+5s).
	for i := 5; i <= 10; i++ {
		pts := base + int64(i)*1_000_000
		mgr.Write(clipKey(pts))
		r.clips.feed(clipKey(pts))
	}
	deadline := time.Now().Add(5 * time.Second)
	var got store.Event
	for time.Now().Before(deadline) {
		e, err := r.st.GetEvent(ctx, id)
		if err == nil && (e.ClipStatus == "ready" || e.ClipStatus == "partial") {
			got = e
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got.ClipStatus != "ready" && got.ClipStatus != "partial" {
		t.Fatalf("clip status = %q error=%q", got.ClipStatus, got.ClipError)
	}
	if got.ClipPath == "" || got.ClipBytes <= 0 || got.ClipDurationMS <= 0 {
		t.Fatalf("clip meta = %+v", got)
	}
	fi, err := os.Stat(got.ClipPath)
	if err != nil || fi.Size() != got.ClipBytes {
		t.Fatalf("clip file: err=%v size=%d want=%d", err, fi.Size(), got.ClipBytes)
	}
	if got.ClipActualFromMS > (base+1_000_000)/1000 || got.ClipActualToMS < (base+9_000_000)/1000 {
		t.Fatalf("actual window = %d..%d, anchor=%d", got.ClipActualFromMS, got.ClipActualToMS, got.ClipAnchorMS)
	}
	if got.ClipSource != "live_ring" || got.ClipCodec != "h264" || got.ClipWidth == 0 {
		t.Fatalf("clip source/codec = %q/%q/%d", got.ClipSource, got.ClipCodec, got.ClipWidth)
	}
}

func TestRegisterEventClipDisabledLensMarksBlocked(t *testing.T) {
	r, mgr := clipTestRuntime(t)
	mgr.SetLens("cam#2", false)
	ctx := context.Background()
	id, err := r.st.InsertEvent(ctx, store.Event{LensID: "cam#2", Type: "motion", Level: 1, StartMS: 1, EndMS: 2})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	r.registerEventClip(store.Event{ID: id, LensID: "cam#2"}, time.Now(), "motion", mgr.LensGeneration("cam#2"))
	got, err := r.st.GetEvent(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ClipStatus != "blocked" || got.ClipError != "record_disabled" {
		t.Fatalf("status=%q err=%q", got.ClipStatus, got.ClipError)
	}
}

func TestClipManagerResetLensFinalisesOpenSession(t *testing.T) {
	r, mgr := clipTestRuntime(t)
	ctx := context.Background()
	base := time.Now().Add(-20 * time.Second).UnixMicro()
	mgr.Write(clipKey(base))
	mgr.Write(clipKey(base + 1_000_000))
	id, _ := r.st.InsertEvent(ctx, store.Event{LensID: "cam#1", Type: "motion", Level: 1, StartMS: base / 1000, EndMS: base/1000 + 1000})
	ev, _ := r.st.GetEvent(ctx, id)
	gen, _ := r.st.BumpEventClipGen(ctx, id)
	r.clips.register(ev, time.UnixMicro(base+1_000_000), "motion", gen, mgr.LensGeneration(ev.LensID))
	// Reconnect: the session is closed with the frames captured so far.
	r.clips.feed(clipInter(base + 1_500_000))
	r.clips.resetLens("cam#1")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		e, err := r.st.GetEvent(ctx, id)
		if err == nil && e.ClipStatus != "" && e.ClipStatus != "pending" {
			if e.ClipStatus == "failed" {
				t.Fatalf("reset clip failed: %s", e.ClipError)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("reset session was not finalised")
}
