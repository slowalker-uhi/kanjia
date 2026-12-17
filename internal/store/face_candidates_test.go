package store

import (
	"context"
	"errors"
	"testing"

	"kanjia/internal/face"
)

func candidateVec(seed float32) []byte {
	v := make([]float32, 128)
	for i := range v {
		v[i] = seed
	}
	return face.EncodeVec(v)
}

func TestBumpFaceCandidateReplacesVectorWithThumb(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	oldVec := candidateVec(0.5)
	newVec := candidateVec(0.9)
	id, err := st.InsertFaceCandidate(ctx, FaceCandidate{
		EventID: 7, LensID: "cam#1", ThumbPath: "/tmp/e7-0.jpg",
		Vec: oldVec, Score: 0.8, Quality: 0.5,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := st.BumpFaceCandidate(ctx, id, 2, 0.85, 0.9, face.StateUnknown, 0, "",
		"/tmp/e7-1.jpg", newVec, 2000); err != nil {
		t.Fatalf("bump: %v", err)
	}
	got, err := st.GetFaceCandidate(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.ThumbPath != "/tmp/e7-1.jpg" {
		t.Fatalf("thumb: %q", got.ThumbPath)
	}
	if string(got.Vec) != string(newVec) {
		t.Fatalf("vec should follow the replaced thumb")
	}
	var vh string
	if err := st.db.QueryRowContext(ctx, `SELECT vec_hash FROM face_candidates WHERE id = ?`, id).Scan(&vh); err != nil {
		t.Fatalf("vec_hash: %v", err)
	}
	if vh != VecHash(newVec) {
		t.Fatalf("vec_hash = %q, want %q", vh, VecHash(newVec))
	}
	// A bump without a new crop leaves both the thumbnail and the vector alone.
	if err := st.BumpFaceCandidate(ctx, id, 3, 0.9, 0.9, face.StateUnknown, 0, "", "", nil, 3000); err != nil {
		t.Fatalf("bump keep: %v", err)
	}
	got, _ = st.GetFaceCandidate(ctx, id)
	if got.ThumbPath != "/tmp/e7-1.jpg" || string(got.Vec) != string(newVec) {
		t.Fatalf("a bump without a new crop must keep thumb and vector: %+v", got)
	}
}

func TestFaceCandidateLifecycle(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	id, err := st.InsertFaceCandidate(ctx, FaceCandidate{
		EventID: 7, LensID: "cam#1", ThumbPath: "/tmp/e7-0.jpg",
		Vec: candidateVec(0.5), Score: 0.91,
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}

	// Unknown scope must include it; matching a person must hide it from that
	// scope but keep it under "all".
	unknown, err := st.ListFaceCandidates(ctx, 10, true)
	if err != nil || len(unknown) != 1 {
		t.Fatalf("list unknown: %v %v", unknown, err)
	}
	if err := st.MarkFaceCandidatePerson(ctx, id, 3, "张三"); err != nil {
		t.Fatalf("mark: %v", err)
	}
	unknown, _ = st.ListFaceCandidates(ctx, 10, true)
	if len(unknown) != 0 {
		t.Fatalf("named candidate should leave the unknown list: %v", unknown)
	}
	all, err := st.ListFaceCandidates(ctx, 10, false)
	if err != nil || len(all) != 1 || all[0].Name != "张三" || all[0].PersonID != 3 {
		t.Fatalf("list all: %+v %v", all, err)
	}

	got, err := st.GetFaceCandidate(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	vec, err := got.CandidateVector()
	if err != nil || len(vec) != 128 || vec[0] != 0.5 {
		t.Fatalf("vector round trip: %v %v", len(vec), err)
	}

	if err := st.DeleteFaceCandidate(ctx, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetFaceCandidate(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := st.DeleteFaceCandidate(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete should be ErrNotFound, got %v", err)
	}
}

// Enrolling a candidate is one transaction: a changed candidate, another
// person's candidate or a missing person must not leave a half-written face
// (KJ-R38-006).
func TestEnrollCandidateFaceAtomic(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	p1, err := st.CreatePerson(ctx, "甲", "")
	if err != nil {
		t.Fatalf("person 1: %v", err)
	}
	p2, err := st.CreatePerson(ctx, "乙", "")
	if err != nil {
		t.Fatalf("person 2: %v", err)
	}
	id, err := st.InsertFaceCandidate(ctx, FaceCandidate{
		EventID: 11, LensID: "cam#1", ThumbPath: "/tmp/e11-0-a.jpg",
		Vec: candidateVec(0.5), Score: 0.9,
	})
	if err != nil {
		t.Fatalf("insert candidate: %v", err)
	}
	cand, err := st.GetFaceCandidate(ctx, id)
	if err != nil {
		t.Fatalf("get candidate: %v", err)
	}
	vec := []float32(make([]float32, 128))
	for i := range vec {
		vec[i] = 0.25
	}
	faceCount := func(personID int64) int {
		t.Helper()
		var n int
		if err := st.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM faces WHERE person_id = ?`, personID).Scan(&n); err != nil {
			t.Fatalf("count faces: %v", err)
		}
		return n
	}

	// The candidate changed between the read and the enroll: nothing lands.
	if _, err := st.EnrollCandidateFace(ctx, cand, p1.ID, "stale-hash", vec,
		cand.ThumbPath, "candidate:1", p1.Name); !errors.Is(err, ErrFaceCandidateChanged) {
		t.Fatalf("stale hash error = %v, want ErrFaceCandidateChanged", err)
	}
	if n := faceCount(p1.ID); n != 0 {
		t.Fatalf("stale enroll left %d face(s)", n)
	}

	rec, err := st.EnrollCandidateFace(ctx, cand, p1.ID, cand.VecHash, vec,
		cand.ThumbPath, "candidate:1", p1.Name)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if rec.ID == 0 || rec.PersonID != p1.ID || faceCount(p1.ID) != 1 {
		t.Fatalf("enroll result: %+v faces=%d", rec, faceCount(p1.ID))
	}
	after, _ := st.GetFaceCandidate(ctx, id)
	if after.PersonID != p1.ID || after.Name != p1.Name {
		t.Fatalf("candidate not linked: %+v", after)
	}
	var labels int
	if err := st.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM event_faces WHERE event_id = 11 AND person_id = ?`, p1.ID).Scan(&labels); err != nil {
		t.Fatalf("count event_faces: %v", err)
	}
	if labels != 1 {
		t.Fatalf("event label rows = %d, want 1", labels)
	}

	// Same candidate, same person again: idempotent, still one face.
	again, err := st.EnrollCandidateFace(ctx, cand, p1.ID, cand.VecHash, vec,
		cand.ThumbPath, "candidate:1", p1.Name)
	if err != nil {
		t.Fatalf("repeat enroll: %v", err)
	}
	if again.ID != rec.ID || faceCount(p1.ID) != 1 {
		t.Fatalf("repeat enroll created a second face: %+v vs %+v, faces=%d", again, rec, faceCount(p1.ID))
	}

	// Another person's candidate is refused and untouched.
	if _, err := st.EnrollCandidateFace(ctx, cand, p2.ID, cand.VecHash, vec,
		cand.ThumbPath, "candidate:1", p2.Name); !errors.Is(err, ErrFaceCandidateEnrolled) {
		t.Fatalf("other person error = %v, want ErrFaceCandidateEnrolled", err)
	}
	if faceCount(p2.ID) != 0 {
		t.Fatalf("other-person enroll left %d face(s)", faceCount(p2.ID))
	}

	// Missing person: ErrNotFound, no face row.
	id2, err := st.InsertFaceCandidate(ctx, FaceCandidate{
		EventID: 12, LensID: "cam#1", ThumbPath: "/tmp/e12-0-a.jpg",
		Vec: candidateVec(0.7), Score: 0.8,
	})
	if err != nil {
		t.Fatalf("insert candidate 2: %v", err)
	}
	cand2, _ := st.GetFaceCandidate(ctx, id2)
	if _, err := st.EnrollCandidateFace(ctx, cand2, 99999, cand2.VecHash, vec,
		cand2.ThumbPath, "candidate:2", "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing person error = %v, want ErrNotFound", err)
	}
	after2, _ := st.GetFaceCandidate(ctx, id2)
	if after2.PersonID != 0 {
		t.Fatalf("missing-person enroll linked the candidate: %+v", after2)
	}
}

func TestPruneFaceCandidatesKeepsNewest(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if _, err := st.InsertFaceCandidate(ctx, FaceCandidate{
			EventID: int64(i + 1), Vec: candidateVec(float32(i)),
		}); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}
	n, err := st.PruneFaceCandidates(ctx, 2)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if n != 3 {
		t.Fatalf("want 3 removed, got %d", n)
	}
	left, _ := st.ListFaceCandidates(ctx, 10, false)
	if len(left) != 2 || left[0].EventID != 5 || left[1].EventID != 4 {
		t.Fatalf("unexpected survivors: %+v", left)
	}
	if total, _ := st.CountFaceCandidates(ctx); total != 2 {
		t.Fatalf("count: %d", total)
	}
}

func TestFaceCandidateRejectsEmptyVector(t *testing.T) {
	st := openTemp(t)
	if _, err := st.InsertFaceCandidate(context.Background(), FaceCandidate{EventID: 1}); err == nil {
		t.Fatal("expected an error for a missing vector")
	}
}

// A long event is recognised again on every detection burst. Each burst wrote
// the same crop file, so the picker showed the same face six times.
func TestFaceCandidateIgnoresRepeatedCrop(t *testing.T) {
	st := openTemp(t)
	ctx := context.Background()

	c := FaceCandidate{EventID: 9, LensID: "cam#1", ThumbPath: "/tmp/e9-0.jpg",
		Vec: candidateVec(0.4), Score: 0.83}
	if _, err := st.InsertFaceCandidate(ctx, c); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	if _, err := st.InsertFaceCandidate(ctx, c); err != nil {
		t.Fatalf("second insert must not fail: %v", err)
	}
	n, err := st.CountFaceCandidates(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("want 1 candidate, got %d", n)
	}

	// A different crop of the same event is still a separate face — and a
	// different crop means a different frame, hence a different vector. Two rows
	// with the same vector are the same picture stored twice, which the identity
	// index on (event_id, vec_hash) refuses.
	c.ThumbPath = "/tmp/e9-1.jpg"
	c.Vec = candidateVec(0.6)
	if _, err := st.InsertFaceCandidate(ctx, c); err != nil {
		t.Fatalf("third insert: %v", err)
	}
	if n, _ := st.CountFaceCandidates(ctx); n != 2 {
		t.Fatalf("want 2 candidates, got %d", n)
	}
}
