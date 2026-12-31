package apiv2

import (
	"context"
	"net/http"
	"strings"
)

const playbackManifestOperation = "getPlaybackManifest"

// davyflixPathPlaybackSession is the playback session named in the path of a
// playback or stream operation. Other operations use session_id for a login
// session, or for an administrator's action on someone's play.
func davyflixPathPlaybackSession(pattern, sessionID string) string {
	if strings.HasPrefix(pattern, Prefix+"/playback/") || strings.HasPrefix(pattern, Prefix+"/stream/") {
		return sessionID
	}
	return ""
}

// davyflixNotePlaybackSession files the request log line of a playback start
// under the session it created, which its path does not name.
func davyflixNotePlaybackSession(ctx context.Context, sessionID string) {
	if o := observationFrom(ctx); o != nil && sessionID != "" {
		o.davyflixPlaybackSession = sessionID
	}
}

// davyflixPlaybackSessionToLog is the playback session to put on the request
// log line. Progress reports, segments and manifests arrive every few seconds:
// filed under the session they would push the lines about how it played off
// the first page of "View logs", so they are only when they fail.
func (o *observation) davyflixPlaybackSessionToLog(status int) string {
	switch o.operationID {
	case opUpdatePlaybackProgress, playbackSegmentOperation, playbackManifestOperation:
		if status < http.StatusBadRequest {
			return ""
		}
	}
	return o.davyflixPlaybackSession
}
