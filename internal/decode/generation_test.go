package decode

import (
	"context"
	"testing"
	"time"
)

func TestGenerationQueue(t *testing.T) {
	e := New(Options{})
	old := e.in
	for i := 0; i <= cap(old); i++ {
		e.WriteGen([]byte("old"), true, 0)
	}
	if len(old) != cap(old) || e.GapDrops() != 1 {
		t.Fatal("old queue not saturated")
	}
	// Simulate a consumer still busy processing a previous image.
	for i := 0; i < cap(e.out); i++ {
		e.out <- Frame{Gen: 0}
	}
	e.WriteGen([]byte("delta"), false, 3)
	cur := e.in
	if cur == old || len(cur) != 0 || len(old) != cap(old) {
		t.Fatal("shared queue or leading delta accepted")
	}
	key := []byte("new")
	e.WriteGen(key, true, 3)
	key[0] = '!'
	e.WriteGen([]byte("late key"), true, 0)
	e.WriteGen([]byte("late delta"), false, 2)
	e.WriteGen([]byte("tail"), false, 3)
	if e.in != cur || e.gen != 3 || len(cur) != 2 || e.skipping {
		t.Fatal("late input rolled back the active queue")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got, err := firstKey(ctx, cur); err != nil || string(got) != "new" {
		t.Fatalf("first key=%q err=%v", got, err)
	}
	if got := <-cur; string(got.data) != "tail" || got.key {
		t.Fatalf("tail=%+v", got)
	}
	if len(e.out) != 0 {
		t.Fatal("retired pictures can still crowd out the first new output")
	}
}

func TestGenerationRestartSkipsDelta(t *testing.T) {
	e := New(Options{})
	e.Write([]byte("delta"), false)
	e.Write([]byte("key"), true)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if got, err := firstKey(ctx, e.in); err != nil || string(got) != "key" {
		t.Fatalf("restart=%q err=%v", got, err)
	}
}
