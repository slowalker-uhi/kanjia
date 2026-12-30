package runtime

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
)

// PlayOptions describes an on-the-fly H.264 rendition of one recorded segment.
type PlayOptions struct {
	Height int     // target height, 0 = 720
	From   float64 // start offset inside the segment, seconds
	FPS    int     // 0 keeps the source rate
}

// StreamPlayback transcodes a recorded segment to H.264 and streams it as a
// fragmented MP4, so the browser can start playing before the whole window is
// encoded. Recordings are HEVC; browsers without a hardware decoder cannot play
// them, and this is the fallback path for those clients.
func (r *Runtime) StreamPlayback(ctx context.Context, segID int64, w io.Writer, opt PlayOptions) error {
	seg, err := r.st.GetSegment(ctx, segID)
	if err != nil {
		return err
	}
	f, err := r.st.OpenSegmentRead(ctx, seg)
	if err != nil {
		return err
	}
	defer f.Close()
	var inputs []*os.File
	path := recordingInput(f, &inputs)
	return r.transcodeFileTo(ctx, path, w, opt, inputs)
}

// clipCompatSem bounds concurrent on-demand compat transcodes of event clips:
// the NAS has four cores and raw recording must stay the priority.
var clipCompatSem = make(chan struct{}, 2)

// StreamClipPlayback transcodes one event clip file to H.264/AAC and streams
// it as fragmented MP4 for browsers that cannot decode the native HEVC/Opus
// clip. It never touches the source clip file.
func (r *Runtime) StreamClipPlayback(ctx context.Context, clipPath string, w io.Writer, opt PlayOptions) error {
	if clipPath == "" {
		return fmt.Errorf("clip has no file")
	}
	select {
	case clipCompatSem <- struct{}{}:
		defer func() { <-clipCompatSem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return r.transcodeFileTo(ctx, clipPath, w, opt, nil)
}

func (r *Runtime) transcodeFileTo(ctx context.Context, inputPath string, w io.Writer, opt PlayOptions, inputs []*os.File) error {
	height := opt.Height
	if height <= 0 {
		height = 720
	}
	if height < 240 {
		height = 240
	}
	if height > 2160 {
		height = 2160
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if opt.From > 0.05 {
		args = append(args, "-ss", strconv.FormatFloat(opt.From, 'f', 3, 64))
	}
	// Opus cannot go into MP4 for every browser, so the sound track is
	// re-encoded to AAC while the picture is re-encoded to H.264. Segments
	// recorded before v0.27 have no audio track at all, and then this simply
	// produces none.
	args = append(args, "-i", inputPath,
		"-c:a", "aac", "-b:a", "64k", "-ar", "48000", "-ac", "1")
	rate := "1000k"
	switch {
	case height <= 480:
		rate = "600k"
	case height > 720:
		rate = "2500k"
	}
	args = append(args, r.h264Args(height, rate, opt.FPS)...)
	args = append(args, "-movflags", "frag_keyframe+empty_moov+default_base_moof", "-f", "mp4", "pipe:1")

	cmd := exec.CommandContext(ctx, r.cfg.FFmpegPath(), args...)
	cmd.ExtraFiles = inputs
	cmd.Stdout = w
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	buf := make([]byte, 8192)
	tail := make([]byte, 0, 8192)
	for {
		n, rerr := stderr.Read(buf)
		if n > 0 {
			tail = append(tail, buf[:n]...)
			if len(tail) > 8192 {
				tail = tail[len(tail)-8192:]
			}
		}
		if rerr != nil {
			break
		}
	}
	if werr := cmd.Wait(); werr != nil && ctx.Err() == nil {
		return fmt.Errorf("ffmpeg: %w: %s", werr, string(tail))
	}
	return nil
}
