package runtime

import (
	"runtime"
	"sync"
	"testing"
)

func TestPipelineStatsConcurrent(t *testing.T) {
	var r Runtime
	const rounds = 256
	start := make(chan struct{})
	var wg sync.WaitGroup
	// Two producers per counter on one lens (e.g. motion and AI events),
	// and a second lens to exercise concurrent map growth and isolation.
	for _, lens := range []string{"z", "a", "z"} {
		for _, write := range []func(string){r.pipeFrame, r.pipeMotion, r.pipeAI, r.pipeEvent, r.pipeClip} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for i := range rounds {
					write(lens)
					if i%16 == 0 {
						runtime.Gosched()
					}
				}
			}()
		}
	}
	close(start)
	for range rounds {
		for _, s := range r.PipelineStats() {
			for _, pair := range [][2]int64{
				{s.Frames, s.LastFrameMS}, {s.MotionRuns, s.LastMotionMS},
				{s.AIRuns, s.LastAIMS}, {s.Events, s.LastEventMS}, {s.Clips, s.LastClipMS},
			} {
				if (pair[0] == 0) != (pair[1] == 0) {
					wg.Wait()
					t.Fatalf("torn counter/timestamp: %+v", s)
				}
			}
		}
		runtime.Gosched()
	}
	wg.Wait()
	snap := r.PipelineStats()
	if len(snap) != 2 || snap[0].LensID != "a" || snap[1].LensID != "z" {
		t.Fatalf("expected sorted snapshots for two lenses: %+v", snap)
	}
	for i, s := range snap {
		want := int64((i + 1) * rounds)
		if s.Frames != want || s.MotionRuns != want || s.AIRuns != want || s.Events != want || s.Clips != want ||
			s.LastFrameMS <= 0 || s.LastMotionMS <= 0 || s.LastAIMS <= 0 || s.LastEventMS <= 0 || s.LastClipMS <= 0 {
			t.Fatalf("want %d complete updates per stage, got %+v", want, s)
		}
	}
	first := snap[0]
	snap[0] = LensPipelineStats{}
	if got := r.PipelineStats()[0]; got != first {
		t.Fatalf("mutating a snapshot changed live stats: %+v", got)
	}
}
