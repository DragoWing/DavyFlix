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
