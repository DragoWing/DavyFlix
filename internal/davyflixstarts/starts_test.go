package davyflixstarts

import (
	"context"
	"strconv"
	"testing"
	"time"
)

func TestStartsJoinFirstFrameAndStayBounded(t *testing.T) {
	s := &Store{}
	for i := range keep + 5 {
		s.Add(Start{AttemptID: strconv.Itoa(i)})
	}
	last := strconv.Itoa(keep + 4)
	s.FirstFrame(last, "850")
	s.FirstFrame(last, "9000") // a replan of the same attempt
	s.FirstFrame("unknown", "1")
	s.FirstFrame(strconv.Itoa(keep+3), "NaN")
	got := s.Latest()
	if len(got) != keep || got[0].FirstFrame != 850*time.Millisecond || got[1].FirstFrame != 0 {
		t.Fatalf("len=%d newest=%+v next=%+v", len(got), got[0], got[1])
	}
}

func TestTraceIsOnlyPreparedWhenEveryResolutionWas(t *testing.T) {
	ctx, trace := WithTrace(context.Background())
	if _, ok := trace.Finish(); ok {
		t.Fatal("a start without a virtual source is not recorded")
	}
	Resolved(ctx, "a", time.Second, 0, time.Second, false)
	Resolved(ctx, "b", 0, time.Second, 0, true)
	got, ok := trace.Finish()
	if !ok || got.Prepared || got.ContentID != "b" || got.Listing != time.Second || got.Link != time.Second {
		t.Fatalf("got %+v", got)
	}
}

func TestRequestsBeforeTheirStartAreKeptAndBounded(t *testing.T) {
	s := &Store{}
	for range keepRequests + 1 {
		s.Request("session", "bytes=0-", time.Now().Add(-time.Second))()
	}
	s.Request("session-2", "bytes=9-", time.Now())
	s.Add(Start{AttemptID: "a", SessionID: "session"})
	got := s.Latest()[0].Requests
	if len(got) != keepRequests || got[0].Wait < time.Second {
		t.Fatalf("got %+v", got)
	}
	for i := range keep {
		s.Request("other-"+strconv.Itoa(i), "", time.Now())
	}
	if len(s.requests) != keep || len(s.Latest()[0].Requests) != 0 {
		t.Fatalf("%d sessions kept", len(s.requests))
	}
}

func TestStartTellsWhatWasPreparedBeforePlay(t *testing.T) {
	s := &Store{}
	s.Preparing("film", PrepareAsked, 5)
	s.Preparing("film", PrepareAsked, 5) // a heartbeat
	s.Preparing("film", PrepareStarted, 5)
	pressed := time.Now()
	s.Preparing("film", PrepareReady, 5) // too late for this start
	s.Add(Start{AttemptID: "a", ContentID: "film", At: pressed.Add(time.Second), Server: time.Second})
	got := s.Latest()[0].Preparation
	if len(got) != 2 || got[0].Stage != PrepareAsked || got[1].Stage != PrepareStarted {
		t.Fatalf("got %+v", got)
	}
}
