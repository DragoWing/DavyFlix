package ai

import (
	"context"
	"sync"
	"time"
)

// DavyFlix: cues a live job (one started from a playing session) has produced
// so far, kept in memory on the node that runs it. Clients without the
// realtime channel, such as the Android apps, read them with the job's status
// and show them until the finished track is stored. After the job ends they
// stay readable for liveCueRetention, so a client's last poll still sees them.
//
// The buffer is per node: on a multi-node deployment a status read served by
// another node sees no cues, and the client keeps waiting for the stored track
// as before.

const liveCueRetention = 2 * time.Minute

// maxLiveCueRead bounds one read, so a late poll on a long file stays small.
const maxLiveCueRead = 400

type liveCueBuffer struct {
	mu   sync.Mutex
	jobs map[int64][]SubtitleCue
}

func newLiveCueBuffer() *liveCueBuffer {
	return &liveCueBuffer{jobs: map[int64][]SubtitleCue{}}
}

func (b *liveCueBuffer) add(jobID int64, cues []SubtitleCue) {
	if b == nil || len(cues) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.jobs[jobID] = append(b.jobs[jobID], cues...)
}

// finish drops a job's cues after the retention window.
func (b *liveCueBuffer) finish(jobID int64) {
	if b == nil {
		return
	}
	time.AfterFunc(liveCueRetention, func() {
		b.mu.Lock()
		delete(b.jobs, jobID)
		b.mu.Unlock()
	})
}

// read returns the cues from position since in arrival order and the position
// to ask from next time.
func (b *liveCueBuffer) read(jobID int64, since int) ([]SubtitleCue, int) {
	if b == nil {
		return nil, since
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	cues := b.jobs[jobID]
	if since < 0 || since > len(cues) {
		since = 0
	}
	end := min(len(cues), since+maxLiveCueRead)
	out := make([]SubtitleCue, end-since)
	copy(out, cues[since:end])
	return out, end
}

// LiveCues returns the cues a live job has produced from position since, and
// the position to ask from next time (DavyFlix).
func (s *Service) LiveCues(jobID int64, since int) ([]SubtitleCue, int) {
	return s.live.read(jobID, since)
}

// liveJob reports a job started from a playing session (DavyFlix: with or
// without a realtime channel to it). Live jobs translate playhead-first in
// small steps and keep their cues for polling clients.
func (s *Service) liveJob(job *Job) bool {
	return job.SessionID != ""
}

// notifies reports a live job whose session has a realtime channel.
func (s *Service) notifies(job *Job) bool {
	return s.liveJob(job) && s.notifierFor(job) != nil
}

// emitLiveCues keeps cues for polling clients and streams them over the
// realtime channel when there is one.
func (s *Service) emitLiveCues(ctx context.Context, job *Job, trackKey string, cues []SubtitleCue, done, total int) {
	s.live.add(job.ID, cues)
	if s.notifies(job) {
		s.notifierFor(job).TranslationCues(ctx, job.SessionID, job.MediaFileID, job.ID, trackKey,
			toStreamCues(cues), done, total)
	}
}
