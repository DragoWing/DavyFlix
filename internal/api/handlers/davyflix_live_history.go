package handlers

import (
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
