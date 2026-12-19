package api

import "testing"

func TestMetaQuestionState(t *testing.T) {
	awaiting, queued := metaQuestionState(`{"_pending_question":"{\"id\":\"q1\"}","_question_queue":"[{\"content\":\"a\"},{\"content\":\"b\"}]"}`)
	if !awaiting || queued != 2 {
		t.Fatalf("awaiting=%v queued=%d, want true/2", awaiting, queued)
	}
	awaiting, queued = metaQuestionState(`{"_pending_question":"","_question_queue":""}`)
	if awaiting || queued != 0 {
		t.Fatalf("idle: awaiting=%v queued=%d", awaiting, queued)
	}
	_, queued = metaQuestionState(`{"_question_queue":"not-json"}`)
	if queued != 0 {
		t.Fatalf("malformed queue counted as %d, want 0", queued)
	}
	if awaiting, queued := metaQuestionState("bad"); awaiting || queued != 0 {
		t.Fatalf("malformed meta: awaiting=%v queued=%d", awaiting, queued)
	}
	// Attention's awaiting definition stays as it was: an approval counts too.
	if !metaHasPending(`{"_pending_approval":"{\"id\":\"a1\"}"}`) {
		t.Fatal("metaHasPending lost pending approvals")
	}
	if metaHasPending(`{"_question_queue":"[{}]"}`) {
		t.Fatal("metaHasPending must not treat a queue as awaiting")
	}
}
