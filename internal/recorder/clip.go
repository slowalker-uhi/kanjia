package recorder

import (
	"errors"
	"fmt"
	"os"
	"time"

	"kanjia/internal/media"
)

// Event clip ring (KJ-R41).
//
// The motion/AI pre-roll ring is consumed by the recorder when a recording
// starts, so it cannot also serve an event clip: by the time an AI event row
// exists the target trigger may already have taken the ring. The clip ring is
// a second, bounded rolling buffer of complete GOPs (plus a short audio tail)
// that is never consumed. It is fed for every video frame while the lens is
// enabled, in every recording mode, and only read by SnapshotClipRing.
const (
	clipRingMarginUS = int64(3 * time.Second / time.Microsecond)
	clipAudioMax     = 4 << 20
	clipAudioKeepUS  = int64(20 * time.Second / time.Microsecond)
)

func (r *Recorder) clipKeepUS() int64 {
	pre := r.opt.ClipPre.Microseconds()
	if pre < 0 {
		pre = 0
	}
	return pre + clipRingMarginUS
}

func (r *Recorder) feedClipRing(f media.Frame) {
	if r.opt.ClipRingDisabled {
		return
	}
	r.clipPTS = f.PTS
	startable := false
	if f.Keyframe {
		if params := media.ParamSets(f.Codec, f.Data); len(params) > 0 {
			r.params = params
			r.paramsCodec = f.Codec
			startable = true
		} else if r.paramsCodec == f.Codec && len(r.params) > 0 {
			startable = true
		} else if f.HasParams {
			startable = true
		}
	}
	if f.Keyframe && startable {
		r.clipGOPs = append(r.clipGOPs, gop{frames: []media.Frame{f}, bytes: int64(len(f.Data)), startPTS: f.PTS})
		r.clipBytes += int64(len(f.Data))
	} else if len(r.clipGOPs) > 0 {
		g := &r.clipGOPs[len(r.clipGOPs)-1]
		g.frames = append(g.frames, f)
		g.bytes += int64(len(f.Data))
		r.clipBytes += int64(len(f.Data))
	} else {
		return
	}
	cutoff := f.PTS - r.clipKeepUS()
	for len(r.clipGOPs) > 1 && r.clipGOPs[1].startPTS <= cutoff {
		r.dropOldestClipGOP()
	}
	max := r.opt.ClipMax
	for len(r.clipGOPs) > 1 && r.clipBytes > max {
		r.dropOldestClipGOP()
	}
	if len(r.clipGOPs) == 1 && r.clipBytes > 2*max {
		r.clipGOPs = nil
		r.clipBytes = 0
	}
}

func (r *Recorder) dropOldestClipGOP() {
	if len(r.clipGOPs) == 0 {
		return
	}
	r.clipBytes -= r.clipGOPs[0].bytes
	if r.clipBytes < 0 {
		r.clipBytes = 0
	}
	r.clipGOPs = r.clipGOPs[1:]
}

func (r *Recorder) feedClipAudio(f media.Frame) {
	if r.opt.ClipRingDisabled {
		return
	}
	r.clipAudio = append(r.clipAudio, f)
	r.clipAudioBytes += int64(len(f.Data))
	cutoff := f.PTS - clipAudioKeepUS
	i := 0
	for i < len(r.clipAudio) && (r.clipAudio[i].PTS < cutoff || r.clipAudioBytes > clipAudioMax) {
		r.clipAudioBytes -= int64(len(r.clipAudio[i].Data))
		i++
	}
	if i > 0 {
		r.clipAudio = append([]media.Frame(nil), r.clipAudio[i:]...)
	}
	if r.clipAudioBytes < 0 {
		r.clipAudioBytes = 0
	}
}

// SnapshotClipRing returns a copy of the ring frames from the oldest complete
// GOP that can serve the pre-roll of a trigger at anchorUS, plus the audio
// packets inside that range. The ring is not modified.
func (r *Recorder) SnapshotClipRing(anchorUS int64) ([]media.Frame, []media.Frame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.clipGOPs) == 0 {
		return nil, nil
	}
	preUS := r.opt.ClipPre.Microseconds()
	if preUS < 0 {
		preUS = 0
	}
	cutoff := anchorUS - preUS
	from := 0
	for from+1 < len(r.clipGOPs) && r.clipGOPs[from+1].startPTS <= cutoff {
		from++
	}
	var video []media.Frame
	startUS := r.clipGOPs[from].startPTS
	for i := from; i < len(r.clipGOPs); i++ {
		video = append(video, r.clipGOPs[i].frames...)
	}
	var audio []media.Frame
	for _, a := range r.clipAudio {
		if a.PTS >= startUS && a.PTS <= r.clipPTS+500_000 {
			audio = append(audio, a)
		}
	}
	return video, audio
}

// SnapshotClipRing reads the clip ring of a lens without touching its target
// pre-roll ring or arming state.
func (m *Manager) SnapshotClipRing(lens string, anchorUS int64) ([]media.Frame, []media.Frame) {
	m.mu.Lock()
	if m.closed || m.enabled[lens] || m.opt.ClipRingDisabled {
		m.mu.Unlock()
		return nil, nil
	}
	r := m.recs[lens]
	m.mu.Unlock()
	if r == nil {
		return nil, nil
	}
	return r.SnapshotClipRing(anchorUS)
}

// ClipWriteResult reports what a clip file actually contains.
type ClipWriteResult struct {
	Path        string
	Bytes       int64
	Frames      int
	AudioFrames int
	StartUS     int64
	EndUS       int64
	DurationMS  int64
	Codec       string
	Width       int
	Height      int
	AudioOn     bool
}

// WriteClip muxes compressed source frames (starting at a keyframe) into a
// standalone MP4 using the same fragment writer as recording segments. The
// caller writes to a temporary name and renames after validation.
func WriteClip(path string, frames []media.Frame, audio []media.Frame, audioOn bool) (ClipWriteResult, error) {
	var res ClipWriteResult
	if len(frames) == 0 {
		return res, errors.New("clip: no video frames")
	}
	first := frames[0]
	if !first.Keyframe {
		return res, errors.New("clip: first frame is not a keyframe")
	}
	params := media.ParamSets(first.Codec, first.Data)
	if len(params) == 0 {
		for _, f := range frames {
			if f.Keyframe {
				if p := media.ParamSets(f.Codec, f.Data); len(p) > 0 {
					params = p
					break
				}
			}
		}
	}
	width, height, conf, ok := buildConfig(first.Codec, params)
	if !ok {
		return res, fmt.Errorf("clip: no parameter sets for codec %s", first.Codec)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return res, err
	}
	fail := func(err error) (ClipWriteResult, error) {
		file.Close()
		os.Remove(path)
		return ClipWriteResult{}, err
	}
	init := buildInit(first.Codec, width, height, conf, audioSpec{
		On: audioOn, Codec: media.AudioOpus, Rate: defaultAudioRate, Channels: 1,
	})
	if _, err := file.Write(init); err != nil {
		return fail(err)
	}
	seg := &segment{
		file:      file,
		path:      path,
		codec:     first.Codec,
		width:     width,
		height:    height,
		startUS:   first.PTS,
		startMS:   first.PTS / 1000,
		lastPTS:   first.PTS,
		offset:    int64(len(init)),
		audioOn:   audioOn,
		audioRate: defaultAudioRate,
		vStartPTS: first.PTS,
	}
	for _, f := range frames {
		if f.Audio {
			continue
		}
		if err := seg.appendFrame(f); err != nil {
			return fail(err)
		}
	}
	lastVideoPTS := seg.lastPTS
	if audioOn {
		for _, a := range audio {
			if a.Audio == false {
				continue
			}
			if a.PTS < first.PTS || a.PTS > lastVideoPTS+500_000 {
				continue
			}
			if err := seg.addAudio(a); err != nil {
				return fail(err)
			}
		}
	}
	info := seg.finish("", "clip")
	if info.Error != "" {
		os.Remove(path)
		return ClipWriteResult{}, errors.New("clip: " + info.Error)
	}
	res = ClipWriteResult{
		Path: path, Bytes: info.Bytes, Frames: info.Frames, AudioFrames: info.AudioFrames,
		StartUS: first.PTS, EndUS: seg.lastPTS, DurationMS: (seg.lastPTS - first.PTS) / 1000,
		Codec: info.Codec, Width: info.Width, Height: info.Height, AudioOn: audioOn,
	}
	return res, nil
}
