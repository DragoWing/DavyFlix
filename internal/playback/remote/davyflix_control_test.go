package remote

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestDavyFlixTuneReachesOnePlayerDB(t *testing.T) {
	f := newSeriesFixture(t, 1)
	tv, phone := f.screen("TV"), f.screen("Phone")
	phone.platform = "android"
	phone.report(0)
	tv.play(0, uuid.NewString(), 20)
	tune := func(session string, values RemoteTuning) error {
		_, err := f.api.Operate(t.Context(), phone.Actor, OperationRequest{ID: uuid.NewString(), Action: actionTune, SourceID: tv.snap.SelfID, SessionID: session, Tuning: &values})
		return err
	}
	quiet, louder, fast := 20, 40, 1.5
	if err := tune(tv.session, RemoteTuning{Volume: &quiet, SubtitleID: "nl"}); err != nil {
		t.Fatal(err)
	}
	// A slider sends a stream of these. Only the newest value counts, and the
	// other choices survive.
	if err := tune(tv.session, RemoteTuning{Volume: &louder, Speed: &fast}); err != nil {
		t.Fatal(err)
	}
	phone.report(0)
	tv.report(21)
	if len(phone.snap.Commands) != 0 || len(tv.snap.Commands) != 1 {
		t.Fatalf("phone %+v, tv %+v", phone.snap.Commands, tv.snap.Commands)
	}
	cmd := tv.snap.Commands[0]
	if cmd.Action != actionTune || cmd.SessionID != tv.session || *cmd.Tuning.Volume != louder || *cmd.Tuning.Speed != fast || cmd.Tuning.SubtitleID != "nl" {
		t.Fatalf("command %+v %+v", cmd, cmd.Tuning)
	}
	tv.keep(f.api.Respond(t.Context(), tv.Actor, response(cmd, resultApplied)))
	if len(tv.snap.Commands) != 0 {
		t.Fatalf("still pending: %+v", tv.snap.Commands)
	}
	if err := tune(uuid.NewString(), RemoteTuning{Volume: &quiet}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a stale remote changed the player: %v", err)
	}
	if err := tune(tv.session, RemoteTuning{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an empty change got through: %v", err)
	}
	stranger := Actor{UserID: f.user, ProfileID: "other", LoginID: uuid.NewString()}
	if _, err := f.api.Operate(t.Context(), stranger, OperationRequest{ID: uuid.NewString(), Action: actionTune, SourceID: tv.snap.SelfID, SessionID: tv.session, Tuning: &RemoteTuning{Volume: &quiet}}); err == nil {
		t.Fatal("another profile reached the player")
	}
}

// An AIOStreams release can be gone by the time the other screen starts it.
func TestDavyFlixHandoffAcceptsAnotherReleaseDB(t *testing.T) {
	for _, virtual := range []bool{true, false} {
		f := newSeriesFixture(t, 1)
		tv, phone := f.screen("TV"), f.screen("Phone")
		phone.platform = "android"
		if virtual {
			if _, err := f.pool.Exec(t.Context(), `UPDATE media_files SET file_path='virtual://series/'||id WHERE id=$1`, f.files[0]); err != nil {
				t.Fatal(err)
			}
		}
		other := f.version(0)
		tv.report(0)
		phone.play(0, uuid.NewString(), 600)
		phone.keep(f.api.Operate(t.Context(), phone.Actor, OperationRequest{ID: uuid.NewString(), Action: actionMove, SourceID: phone.snap.SelfID, SessionID: phone.session, TargetIDs: []string{tv.snap.SelfID}}))
		tv.obey(commandOffer)
		phone.obey(commandYield)
		tv.report(0)
		if len(tv.snap.Commands) != 1 || tv.snap.Commands[0].Action != commandStart {
			t.Fatalf("commands %+v", tv.snap.Commands)
		}
		cmd := tv.snap.Commands[0]
		f.files[0] = other
		tv.play(0, cmd.PlaybackAttemptID, -1)
		answer := response(cmd, resultStarted)
		answer.SessionID = tv.session
		_, err := f.api.Respond(t.Context(), tv.Actor, answer)
		if (err == nil) != virtual {
			t.Fatalf("virtual %v: %v", virtual, err)
		}
	}
}

// A player repeats its controls with every report. Unchanged ones must not
// wake the profile's other screens, or they all report again without end.
func TestDavyFlixRepeatedControlsChangeNothing(t *testing.T) {
	d := &device{ID: uuid.NewString()}
	d.SessionID = uuid.NewString()
	r := &room{Devices: map[string]*device{d.ID: d}}
	volume := 40
	r.reportControls(d, &RemoteControls{Volume: &volume})
	r.reportControls(d, &RemoteControls{Volume: &volume, Qualities: []RemoteOption{}})
	if r.Revision != 1 {
		t.Fatalf("revision %d", r.Revision)
	}
}
