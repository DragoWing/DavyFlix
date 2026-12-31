package davyflixtips

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeNotifier keeps the kid from opening "film" and records the notices.
type fakeNotifier struct{ told []Notice }

func (f *fakeNotifier) DavyFlixCanOpen(_ context.Context, _ int, profileID, contentID string) (bool, error) {
	return profileID != "kid" || contentID != "film", nil
}

func (f *fakeNotifier) DavyFlixNotifyTip(_ context.Context, n Notice) error {
	f.told = append(f.told, n)
	return nil
}

//nolint:funlen // one database, one story: who, send, read, watch, dismiss
func TestDavyFlixTipsDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (id, username, email, password_hash, role, enabled) VALUES
			(1, 'one', 'one@example.test', 'x', 'admin', true), (2, 'two', 'two@example.test', 'x', 'user', true), (3, 'off', 'off@example.test', 'x', 'user', false);
		INSERT INTO user_profiles (id, user_id, name, is_primary, is_child) VALUES
			('main', 1, 'Main', true, false), ('kid', 1, 'Kid', false, true),
			('main', 2, 'Other', true, false), ('kid2', 2, 'Other kid', false, true), ('main', 3, 'Off', true, false);
		INSERT INTO media_items (content_id, type, title, sort_title) VALUES ('film', 'movie', 'Film', 'film'), ('show', 'series', 'Show', 'show');
		INSERT INTO episodes (content_id, series_id, season_number, episode_number, title) VALUES ('show-1', 'show', 1, 1, 'One')`)

	notifier, between, language := &fakeNotifier{}, false, ""
	s := NewService(pool, notifier, func(context.Context) bool { return between }, func(context.Context, int, string) string { return language })
	main1, kid, main2, kid2 := Profile{1, "main"}, Profile{1, "kid"}, Profile{2, "main"}, Profile{2, "kid2"}

	// Profile ids repeat across accounts, so an account's own "main" is not
	// another one's.
	for name, tc := range map[string]struct {
		from    Sender
		between bool
		want    []Profile
	}{
		"household only":             {Sender{Profile: main2}, false, []Profile{kid2}},
		"between accounts":           {Sender{Profile: main2}, true, []Profile{kid2, main1}},
		"a child stays home":         {Sender{Profile: kid2}, true, []Profile{main2}},
		"administrator":              {Sender{Profile: main1, Admin: true}, false, []Profile{kid, main2, kid2}},
		"admin account, no admin":    {Sender{Profile: kid}, false, []Profile{main1}},
		"never a disabled account's": {Sender{Profile: main1}, true, []Profile{kid, main2}},
	} {
		between = tc.between
		recipients, err := s.Recipients(ctx, tc.from)
		got := make([]Profile, 0, len(recipients))
		for _, r := range recipients {
			got = append(got, r.Profile)
			if r.Household != (r.UserID == tc.from.UserID) {
				t.Errorf("%s: household of %+v", name, r)
			}
		}
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, %v, want %v", name, got, err, tc.want)
		}
	}
	between = false

	if _, err := s.Send(ctx, Sender{Profile: main2}, "film", []Profile{main1}, ""); !errors.Is(err, ErrRecipientNotFound) {
		t.Fatalf("another account's profile: %v", err)
	}
	if _, err := s.Send(ctx, Sender{Profile: kid}, "film", []Profile{main1}, ""); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("a title the sender cannot open: %v", err)
	}
	admin := Sender{Profile: main1, Admin: true}
	skipped, err := s.Send(ctx, admin, "film", []Profile{kid, main2}, " Kijk \n dit ")
	if err != nil || len(skipped) != 1 || skipped[0].Profile != kid {
		t.Fatalf("skipped = %+v, %v", skipped, err)
	}
	if len(notifier.told) != 1 || notifier.told[0] != (Notice{To: main2, ItemID: "film", FromName: "Main", Message: "Kijk dit"}) {
		t.Fatalf("notices = %+v", notifier.told)
	}
	// Again the same day: the message changes, without another notification.
	if _, err := s.Send(ctx, admin, "film", []Profile{main2}, "Echt doen"); err != nil || len(notifier.told) != 1 {
		t.Fatalf("notices = %+v, %v", notifier.told, err)
	}
	if tips, err := s.Received(ctx, main2, "film"); err != nil || len(tips) != 1 || tips[0].Message != "Echt doen" {
		t.Fatalf("tips = %+v, %v", tips, err)
	}

	// A message sent after a tip without one is new to the recipient.
	for i, message := range []string{"", "Toch een berichtje"} {
		if _, err := s.Send(ctx, admin, "film", []Profile{kid2}, message); err != nil || len(notifier.told) != 2+i || notifier.told[1+i].Message != message {
			t.Fatalf("notices = %+v, %v", notifier.told, err)
		}
	}

	row := func(want string, items ...string) {
		t.Helper()
		title, got, err := s.Row(ctx, main2)
		if err != nil || title != want || !slices.Equal(got, items) {
			t.Fatalf("row = %q %v, %v, want %q %v", title, got, err, want, items)
		}
	}
	// An episode is tipped as its series.
	if _, err := s.Send(ctx, Sender{Profile: kid2}, "show-1", []Profile{main2}, ""); err != nil {
		t.Fatal(err)
	}
	row("Tips voor jou", "show", "film")
	language = "en-US"
	row("Tips for you", "show", "film")

	// A play from before the tip leaves it; one after it removes it.
	exec(`INSERT INTO user_watch_history (id, user_id, profile_id, media_item_id, watched_at, completed) VALUES
		('old', 2, 'main', 'film', now() - interval '1 year', true), ('new', 2, 'main', 'show-1', now() + interval '1 second', true)`)
	row("Tipped by Main", "film")
	if err := s.Dismiss(ctx, main2, "film"); err != nil {
		t.Fatal(err)
	}
	row("")
	if _, err := s.Send(ctx, admin, "film", []Profile{main2}, ""); err != nil || len(notifier.told) != 5 {
		t.Fatalf("a dismissed title sent again: %+v, %v", notifier.told, err)
	}

	exec(`INSERT INTO davyflix_tips (id, to_user_id, to_profile_id, from_user_id, from_profile_id, from_name, media_item_id)
		SELECT 'many-' || n, 2, 'main', 1, 'main', 'Main', 'x-' || n FROM generate_series(1, 49) n`)
	if _, err := s.Send(ctx, admin, "show", []Profile{main2}, ""); !errors.Is(err, ErrTooMany) {
		t.Fatalf("over the daily limit: %v", err)
	}
}
