package runtime

import (
	"errors"
	"strings"
	"time"

	"kanjia/internal/hub"
	"kanjia/internal/media"
	"kanjia/internal/rtspserver"
)

// rtspOpenTimeout bounds how long DESCRIBE waits for a keyframe (the camera
// GOP is ~3.4s, so 8s covers a slow upstream).
const rtspOpenTimeout = 8 * time.Second

type rtspVideo struct {
	gen   uint64
	ready bool
	last  media.Frame
}

// The SDP belongs to the connection, not the current generation. Check even
// deltas before keyframe/duplicate gating, including after a missed Reset.
func (v *rtspVideo) codecChanged(lens string, codec media.Codec, ev hub.Event) bool {
	return ev.Gen >= v.gen && ev.Frame.Lens == lens && !ev.Frame.Audio &&
		(!ev.Reset || ev.Frame.Codec != media.CodecUnknown) && ev.Frame.Codec != codec
}

// Reset may be lost to a full subscriber queue. Also gate the first video
// event of each new generation, even when its timestamp repeats.
func (v *rtspVideo) accept(lens string, ev hub.Event) bool {
	if ev.Gen < v.gen || ev.Frame.Audio || ev.Frame.Lens != lens && !(ev.Reset && ev.Frame.Lens == "") {
		return false
	}
	if ev.Reset || ev.Gen != v.gen {
		*v = rtspVideo{gen: ev.Gen}
	}
	if ev.Reset || !v.ready && !ev.Frame.Keyframe {
		return false
	}
	if v.ready && ev.Frame.PTS == v.last.PTS && !videoAfter(v.last, ev.Frame) {
		return false
	}
	v.last, v.ready = ev.Frame, true
	return true
}

// OpenLens hands a live lens to the RTSP server. The returned stream starts at
// the first keyframe, so the client can decode immediately.
func (r *Runtime) OpenLens(lens string) (*rtspserver.Stream, error) {
	cam := lens
	if i := strings.Index(lens, "#"); i > 0 {
		cam = lens[:i]
	}
	if r.hub == nil {
		return nil, errors.New("runtime: not started")
	}
	sub, err := r.hub.SubscribeViewerNoReseed(cam, lens)
	if err != nil {
		return nil, err
	}

	var first media.Frame
	var video rtspVideo
	var params [][]byte
	deadline := time.NewTimer(rtspOpenTimeout)
	defer deadline.Stop()

loop:
	for {
		select {
		case <-sub.Done():
			return nil, errors.New("runtime: stream ended")
		case ev, ok := <-sub.Events():
			if !ok {
				sub.Close()
				return nil, errors.New("runtime: stream ended")
			}
			if !video.accept(lens, ev) {
				continue
			}
			first = ev.Frame
			params = media.ParamSets(first.Codec, first.Data)
			break loop
		case <-deadline.C:
			sub.Close()
			return nil, errors.New("runtime: no keyframe from camera")
		}
	}

	out := make(chan media.Frame, 64)
	out <- first
	go func() {
		defer close(out)
		defer sub.Close()
		for {
			select {
			case <-sub.Done():
				return
			case ev, ok := <-sub.Events():
				if !ok || video.codecChanged(lens, first.Codec, ev) {
					return
				}
				if !video.accept(lens, ev) {
					continue
				}
				select {
				case out <- ev.Frame:
				default: // client too slow: drop instead of stalling the hub
					video.ready = false // a dropped key cannot seed dependent frames
				}
			}
		}
	}()

	return &rtspserver.Stream{
		Codec:  first.Codec,
		Params: params,
		Frames: out,
		Done:   sub.Done(),
		Close:  sub.Close,
	}, nil
}
