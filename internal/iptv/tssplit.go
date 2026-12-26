package iptv

import (
	"bufio"
	"bytes"
	"time"
)

const (
	tsPacket = 188
	tsSync   = 0x47
	// shiftSegmentLength is what a segment is cut at, at the first keyframe
	// past it; without one, shiftSegmentMax cuts at any picture.
	shiftSegmentLength = 4 * time.Second
	shiftSegmentMax    = 12 * time.Second
	ptsClock           = 90000
	ptsWrap            = int64(1) << 33
)

// isTransportStream reports whether body starts with MPEG-TS packets.
func isTransportStream(body *bufio.Reader) bool {
	head, _ := body.Peek(tsPacket * 4)
	return syncOffset(head) >= 0
}

// syncOffset is where packets start in b: a sync byte that repeats.
func syncOffset(b []byte) int {
	for i := 0; i < tsPacket && i+2*tsPacket < len(b); i++ {
		if b[i] == tsSync && b[i+tsPacket] == tsSync && b[i+2*tsPacket] == tsSync {
			return i
		}
	}
	return -1
}

// tsSplitter cuts a transport stream into segments that each start with the
// program tables and a keyframe. It changes no packet.
type tsSplitter struct {
	rest  []byte
	joint []byte

	pat    []byte
	pmt    [][]byte
	pmtPID int
	// lead is the stream whose clock and keyframes the cuts follow: the
	// video, or the audio of a radio channel.
	leadPID   int
	leadType  byte
	firstPTS  int64
	lastPTS   int64
	hasPTS    bool
	startedAt time.Time
	now       func() time.Time
}

func newTSSplitter() *tsSplitter {
	return &tsSplitter{pmtPID: -1, leadPID: -1, startedAt: time.Now(), now: time.Now}
}

// elapsed is how long the segment being written runs.
func (s *tsSplitter) elapsed() time.Duration {
	if s.hasPTS {
		if d := ptsDiff(s.lastPTS, s.firstPTS); d > 0 && d < time.Minute {
			return d
		}
	}
	return min(max(s.now().Sub(s.startedAt), 100*time.Millisecond), time.Minute)
}

// split passes b on to write and calls cut between segments.
func (s *tsSplitter) split(b []byte, write func([]byte) error, cut func(time.Duration, bool) error) error {
	s.joint = append(append(s.joint[:0], s.rest...), b...)
	data := s.joint
	run, at := 0, 0
	for at+tsPacket <= len(data) {
		if data[at] != tsSync {
			// Bytes were lost: find the packets again, dropping the scrap.
			if err := write(data[run:at]); err != nil {
				return err
			}
			next, found := resync(data, at)
			run, at = next, next
			if !found {
				break
			}
			continue
		}
		packet := data[at : at+tsPacket]
		if dur, jump, ok := s.boundary(packet); ok {
			if err := write(data[run:at]); err != nil {
				return err
			}
			run = at
			if err := cut(dur, jump); err != nil {
				return err
			}
			if err := s.writeTables(write); err != nil {
				return err
			}
		}
		at += tsPacket
	}
	if err := write(data[run:at]); err != nil {
		return err
	}
	s.rest = append(s.rest[:0], data[at:]...)
	return nil
}

// resync is where the packets go on after lost bytes at at, and whether they
// were found again.
func resync(data []byte, at int) (int, bool) {
	if skip := syncOffset(data[at:]); skip >= 0 {
		return at + skip, true
	}
	if len(data)-at > 4*tsPacket {
		at = len(data) - 3*tsPacket
	}
	return at, false
}

// writeTables starts a segment with the program tables.
func (s *tsSplitter) writeTables(write func([]byte) error) error {
	if err := write(s.pat); err != nil {
		return err
	}
	for _, p := range s.pmt {
		if err := write(p); err != nil {
			return err
		}
	}
	return nil
}

// boundary reads one packet and reports whether a new segment starts at it,
// how long the finished one is, and whether the clock jumped.
func (s *tsSplitter) boundary(p []byte) (time.Duration, bool, bool) {
	pid := int(p[1]&0x1f)<<8 | int(p[2])
	starts := p[1]&0x40 != 0
	payload := p[4:]
	randomAccess := false
	if p[3]&0x20 != 0 {
		n := int(p[4])
		if n > 0 && n <= tsPacket-5 {
			randomAccess = p[5]&0x40 != 0
		}
		payload = p[min(5+n, tsPacket):]
	}
	if p[3]&0x10 == 0 {
		payload = nil
	}
	switch {
	case pid == 0 && starts:
		if section := psiSection(payload, 0x00); len(section) >= 16 {
			s.pat = bytes.Clone(p)
			for e := section[8 : len(section)-4]; len(e) >= 4; e = e[4:] {
				if e[0] != 0 || e[1] != 0 {
					s.pmtPID = int(e[2]&0x1f)<<8 | int(e[3])
					break
				}
			}
		}
		return 0, false, false
	case pid == s.pmtPID:
		if starts {
			s.pmt = s.pmt[:0]
			s.readPMT(psiSection(payload, 0x02))
		}
		if len(s.pmt) < 4 {
			s.pmt = append(s.pmt, bytes.Clone(p))
		}
		return 0, false, false
	case pid != s.leadPID || !starts || s.pat == nil:
		return 0, false, false
	}
	pts, ok := pesPTS(payload)
	if !ok {
		return 0, false, false
	}
	if !s.hasPTS {
		s.firstPTS, s.lastPTS, s.hasPTS = pts, pts, true
		return 0, false, false
	}
	// Pictures arrive in decoding order, so times step back a little.
	step := ptsDiff(pts, s.lastPTS)
	jump := step < -5*time.Second || step > 10*time.Second
	length := ptsDiff(pts, s.firstPTS)
	due := length >= shiftSegmentMax || length >= shiftSegmentLength && (randomAccess || s.keyframe(payload))
	if !jump && !due {
		if step > 0 {
			s.lastPTS = pts
		}
		return 0, false, false
	}
	if jump {
		length = s.elapsed()
	}
	s.firstPTS, s.lastPTS, s.startedAt = pts, pts, s.now()
	return length, jump, true
}

// readPMT picks the stream the cuts follow. section may be cut short by the
// end of its first packet; the video comes first in practice.
func (s *tsSplitter) readPMT(section []byte) {
	if len(section) < 12 {
		return
	}
	info := int(section[10]&0x0f)<<8 | int(section[11])
	if 12+info > len(section) {
		return
	}
	audio, audioType := -1, byte(0)
	for e := section[12+info:]; len(e) >= 5; {
		kind, pid := e[0], int(e[1]&0x1f)<<8|int(e[2])
		switch kind {
		case 0x01, 0x02, 0x10, 0x1b, 0x24, 0x33:
			s.setLead(pid, kind)
			return
		case 0x03, 0x04, 0x0f, 0x11, 0x81, 0x87:
			if audio < 0 {
				audio, audioType = pid, kind
			}
		}
		n := 5 + (int(e[3]&0x0f)<<8 | int(e[4]))
		if n > len(e) {
			break
		}
		e = e[n:]
	}
	if audio >= 0 {
		s.setLead(audio, audioType)
	}
}

func (s *tsSplitter) setLead(pid int, kind byte) {
	if s.leadPID != pid {
		s.leadPID, s.hasPTS = pid, false
	}
	s.leadType = kind
}

// keyframe reports whether a picture starts decoding afresh, for encoders
// that do not flag it in the packet header. Parameter sets come before the
// slices, so the first packet shows them.
func (s *tsSplitter) keyframe(pes []byte) bool {
	switch s.leadType {
	case 0x03, 0x04, 0x0f, 0x11, 0x81, 0x87:
		return true // every audio frame
	}
	for {
		i := bytes.Index(pes, []byte{0, 0, 1})
		if i < 0 || i+3 >= len(pes) {
			return false
		}
		b := pes[i+3]
		pes = pes[i+3:]
		switch s.leadType {
		case 0x1b:
			if t := b & 0x1f; t == 5 || t == 7 {
				return true
			}
		case 0x24:
			if t := b >> 1 & 0x3f; t >= 19 && t <= 21 || t == 32 || t == 33 {
				return true
			}
		case 0x01, 0x02:
			if b == 0xb3 {
				return true
			}
		}
	}
}

// psiSection is the table that starts in payload, as far as the packet holds
// it, when it is of the wanted kind.
func psiSection(payload []byte, table byte) []byte {
	if len(payload) == 0 || int(payload[0])+1+8 > len(payload) {
		return nil
	}
	section := payload[1+int(payload[0]):]
	if section[0] != table {
		return nil
	}
	n := 3 + (int(section[1]&0x0f)<<8 | int(section[2]))
	return section[:min(n, len(section))]
}

func pesPTS(p []byte) (int64, bool) {
	if len(p) < 14 || p[0] != 0 || p[1] != 0 || p[2] != 1 || p[7]&0x80 == 0 {
		return 0, false
	}
	return int64(p[9]>>1&7)<<30 | int64(p[10])<<22 | int64(p[11]>>1)<<15 | int64(p[12])<<7 | int64(p[13]>>1), true
}

// ptsDiff is a-b on the 33-bit clock.
func ptsDiff(a, b int64) time.Duration {
	d := (a - b + ptsWrap) % ptsWrap
	if d > ptsWrap/2 {
		d -= ptsWrap
	}
	return time.Duration(d) * time.Second / ptsClock
}
