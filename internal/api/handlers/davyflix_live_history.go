package handlers

import (
	"context"
	"log/slog"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// isLibraryChannelPlay reports a DavyFlix Live channel: a film or episode that
// is on, not one the viewer picked. Its session ends like any other, but it is
// left out of the admin history, which also feeds Insights and Wrapped.
//
// A channel starts with client-owned progress. So do audiobooks, and parts of
// a multipart file have no resume point of their own either; those are plays
// and stay in the history. A virtual file can leave the catalog while its
// channel plays, so a client-owned session without a file counts as a channel.
func isLibraryChannelPlay(session *playback.Session, file *models.MediaFile) bool {
	if session == nil || !session.DisableProgressPersistence || session.IsJellyfinCompat {
		return false
	}
	return file == nil || (sessionOwnsResumeTimelineV3(file) && !models.IsAudioBaseType(file.BaseType))
}

// davyflixLiveSessionColumn is isLibraryChannelPlay for the admin session list,
// read from the request that started the session.
const davyflixLiveSessionColumn = `(NOT COALESCE(s.compat_origin, FALSE)
				AND COALESCE(mf.presentation_part_total, 1) <= 1
				AND COALESCE(mf.base_type, '') NOT IN ('audiobook', 'podcast')
				AND EXISTS (SELECT 1 FROM playback_v3_attempts live
					WHERE live.session_id = CASE WHEN s.session_id ~ '^[0-9a-f-]{36}$' THEN s.session_id::uuid END
					  AND live.normalized_request->>'progress_persistence' = 'client'))`

// davyflixChannelStartReader answers whether a session started as a DavyFlix
// Live channel, from what the database kept of its start.
type davyflixChannelStartReader interface {
	StartedWithClientProgress(ctx context.Context, sessionID string) (bool, error)
}

// StartedWithClientProgress reports a session whose start asked for
// client-owned progress, as a Live channel does. The attempt keeps the request
// while the session lives, and the lifecycle row keeps the policy for a day
// after it ends.
func (s *PGPlaybackAdminStore) StartedWithClientProgress(ctx context.Context, sessionID string) (bool, error) {
	if s == nil || s.pool == nil || lifecycleIDParam(sessionID) == nil {
		return false, nil
	}
	var client bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM playback_v3_attempts a
				WHERE a.session_id = $1::uuid AND a.normalized_request->>'progress_persistence' = 'client')
			OR EXISTS (SELECT 1 FROM playback_session_lifecycle lc
				WHERE lc.session_id = $1::uuid AND lc.progress_persistence_disabled
				  AND lc.frontend IN ('native', 'bridge'))`, lifecycleIDParam(sessionID)).Scan(&client)
	return client, err
}

// davyflixIsLibraryChannelPlay is isLibraryChannelPlay that also asks the
// database when the session in hand does not say so. A session copy can lose
// the in-memory policy (Live plays still reached the history on 1 January
// 2027), and the start request is where the policy was asked for.
func (h *PlaybackHandler) davyflixIsLibraryChannelPlay(ctx context.Context, session *playback.Session, file *models.MediaFile) bool {
	if isLibraryChannelPlay(session, file) {
		return true
	}
	if session == nil || session.IsJellyfinCompat {
		return false
	}
	if file != nil && (!sessionOwnsResumeTimelineV3(file) || models.IsAudioBaseType(file.BaseType)) {
		return false
	}
	reader, ok := h.AdminStore.(davyflixChannelStartReader)
	if !ok {
		return false
	}
	client, err := reader.StartedWithClientProgress(ctx, session.ID)
	if err != nil {
		slog.WarnContext(ctx, "could not read how a session started", "component", "api", "session", session.ID, "error", err)
		return false
	}
	return client
}
