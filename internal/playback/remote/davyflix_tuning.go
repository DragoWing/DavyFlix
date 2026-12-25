package remote

import (
	"bytes"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DavyFlix Control adds one thing to the shared Play, Pause and Seek: the
// remote can change volume, speed, quality and tracks of one screen. These
// changes concern a single player and never its group's clock, so they have
// their own lane beside the operations. A lost one is simply given again.
const (
	actionTune   = "tune"
	platformWeb  = "web"
	tuneMS       = 15_000
	maxTunings   = 32
	maxTuneItems = 100
)

// RemoteOption is one choice a remote can offer for a player.
type RemoteOption struct {
	ID       string `json:"id" minLength:"1" maxLength:"256"`
	Label    string `json:"label" maxLength:"200"`
	Selected bool   `json:"selected,omitempty"`
}

// RemoteControls is what a player says a remote can change, and its state.
type RemoteControls struct {
	Duration float64 `json:"duration,omitempty" minimum:"0"`
	// Volume runs from 0 to 100. Missing when this device cannot change it.
	Volume    *int           `json:"volume,omitempty" minimum:"0" maximum:"100" nullable:"false"`
	Muted     bool           `json:"muted,omitempty"`
	Speed     float64        `json:"speed,omitempty" minimum:"0" maximum:"4"`
	Speeds    []float64      `json:"speeds,omitempty" maxItems:"100" nullable:"false"`
	Qualities []RemoteOption `json:"qualities,omitempty" maxItems:"100" nullable:"false"`
	Audio     []RemoteOption `json:"audio,omitempty" maxItems:"100" nullable:"false"`
	Subtitles []RemoteOption `json:"subtitles,omitempty" maxItems:"100" nullable:"false"`
}

// RemoteTuning names what to change. The IDs come from RemoteControls.
type RemoteTuning struct {
	Volume       *int     `json:"volume,omitempty" minimum:"0" maximum:"100" nullable:"false"`
	Muted        *bool    `json:"muted,omitempty" nullable:"false"`
	Speed        *float64 `json:"speed,omitempty" minimum:"0" maximum:"4" nullable:"false"`
	QualityID    string   `json:"quality_id,omitempty" maxLength:"256"`
	AudioID      string   `json:"audio_id,omitempty" maxLength:"256"`
	SubtitleID   string   `json:"subtitle_id,omitempty" maxLength:"256"`
	SubtitlesOff bool     `json:"subtitles_off,omitempty"`
}

type tuning struct {
	ID       string
	DeviceID string
	Session  string
	By       string `json:",omitempty"`
	ByName   string `json:",omitempty"`
	Values   RemoteTuning
	Until    int64
}

func validSpeed(v float64) bool { return !math.IsNaN(v) && v >= 0.25 && v <= 4 }

func validOptions(options []RemoteOption) bool {
	return len(options) <= maxTuneItems && !slices.ContainsFunc(options, func(o RemoteOption) bool {
		return !validID(o.ID) || utf8.RuneCountInString(o.Label) > 200 || strings.ContainsFunc(o.Label, unicode.IsControl)
	})
}

func validID(id string) bool {
	return id != "" && len(id) <= 256 && !strings.ContainsFunc(id, unicode.IsControl)
}

func (c *RemoteControls) valid() bool {
	return c == nil || validPosition(&c.Duration) && (c.Volume == nil || *c.Volume >= 0 && *c.Volume <= 100) &&
		(c.Speed == 0 || validSpeed(c.Speed)) && len(c.Speeds) <= maxTuneItems &&
		!slices.ContainsFunc(c.Speeds, func(v float64) bool { return !validSpeed(v) }) &&
		validOptions(c.Qualities) && validOptions(c.Audio) && validOptions(c.Subtitles)
}

func (v RemoteTuning) valid() bool {
	if v == (RemoteTuning{}) || v.SubtitlesOff && v.SubtitleID != "" {
		return false
	}
	for _, id := range []string{v.QualityID, v.AudioID, v.SubtitleID} {
		if id != "" && !validID(id) {
			return false
		}
	}
	return (v.Volume == nil || *v.Volume >= 0 && *v.Volume <= 100) && (v.Speed == nil || validSpeed(*v.Speed))
}

// over puts the newest choices on top of ones the player has yet to take.
func (v RemoteTuning) over(old RemoteTuning) RemoteTuning {
	if v.Volume == nil {
		v.Volume = old.Volume
	}
	if v.Muted == nil {
		v.Muted = old.Muted
	}
	if v.Speed == nil {
		v.Speed = old.Speed
	}
	if v.QualityID == "" {
		v.QualityID = old.QualityID
	}
	if v.AudioID == "" {
		v.AudioID = old.AudioID
	}
	if v.SubtitleID == "" && !v.SubtitlesOff {
		v.SubtitleID, v.SubtitlesOff = old.SubtitleID, old.SubtitlesOff
	}
	return v
}

// reportControls stores what a player offers. It wakes the others only for a
// real change.
func (r *room) reportControls(d *device, controls *RemoteControls) {
	if d.SessionID == "" {
		controls = nil
	}
	// Compare what the room stores: an empty list reads back as none.
	before, err := json.Marshal(d.Controls)
	if err != nil {
		return
	}
	after, err := json.Marshal(controls)
	if err != nil || bytes.Equal(before, after) {
		return
	}
	d.Controls = controls
	r.Revision++
}

func (r *room) tune(self string, req OperationRequest, now int64) error {
	if !canonical(req.ID) || req.Tuning == nil || !req.Tuning.valid() || len(req.TargetIDs) != 0 || req.Position != nil {
		return ErrInvalid
	}
	d := r.Devices[req.SourceID]
	if d == nil || d.Until <= now {
		return ErrNotFound
	}
	if d.SessionID == "" || d.SessionID != req.SessionID {
		return ErrConflict
	}
	if req.Tuning.Speed != nil && *req.Tuning.Speed != 1 && d.GroupID != "" {
		return ErrConflict // Screens that play together share one clock.
	}
	next := tuning{ID: req.ID, DeviceID: d.ID, Session: d.SessionID, Values: *req.Tuning, Until: now + tuneMS}
	if owner := r.Devices[self]; owner != nil {
		next.By, next.ByName = signInID(owner.Login), owner.Name
	}
	for _, old := range r.Tunings {
		if old.ID == req.ID {
			return nil // A repeated request.
		}
		if old.DeviceID == d.ID && old.Session == d.SessionID {
			next.Values = next.Values.over(old.Values)
		}
	}
	r.Tunings = slices.DeleteFunc(r.Tunings, func(old tuning) bool { return old.DeviceID == d.ID })
	if len(r.Tunings) >= maxTunings {
		return ErrConflict
	}
	r.Tunings = append(r.Tunings, next)
	r.Revision++
	return nil
}

// expireTunings drops what the player did not take in time, or was meant for
// a player that is gone.
func (r *room) expireTunings(now int64) {
	before := len(r.Tunings)
	r.Tunings = slices.DeleteFunc(r.Tunings, func(t tuning) bool {
		d := r.Devices[t.DeviceID]
		return t.Until <= now || d == nil || d.SessionID != t.Session
	})
	if len(r.Tunings) != before {
		r.Revision++
	}
}

func (r *room) tuningCommands(self string) []RemoteCommand {
	var commands []RemoteCommand
	for _, t := range r.Tunings {
		if t.DeviceID != self {
			continue
		}
		values := t.Values
		commands = append(commands, RemoteCommand{
			OperationAction: actionTune, ID: t.ID, OperationID: t.ID, Action: actionTune, ExpiresAtMS: t.Until,
			RequestedBy: t.By, RequestedByName: t.ByName, Tuning: &values,
			RemotePlayback: RemotePlayback{SessionID: t.Session},
		})
	}
	return commands
}

// answerTuning settles a tuning command. False when the command is not one.
func (r *room) answerTuning(self string, req ResponseRequest) (bool, error) {
	i := slices.IndexFunc(r.Tunings, func(t tuning) bool { return t.ID == req.CommandID && t.DeviceID == self })
	if i < 0 {
		return false, nil
	}
	if req.Result != resultApplied && req.Result != statusFailed {
		return true, ErrInvalid
	}
	r.Tunings = slices.Delete(r.Tunings, i, i+1)
	r.Revision++
	return true, nil
}
