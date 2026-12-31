package opslog

// davyflixPlaybackSession is the playback session a record belongs to, which
// "View logs" in the playback history filters on. Many playback log lines name
// it "session" instead of "playback_session_id", and lines of the playback
// component name it "session_id", so without this a play that ran without
// errors had no findable log line. Elsewhere "session_id" is a login session.
func davyflixPlaybackSession(component string, attrs map[string]any) string {
	keys := []string{"playback_session_id", "session"}
	if component == "playback" {
		keys = append(keys, "session_id")
	}
	for _, key := range keys {
		if id, _ := attrs[key].(string); id != "" {
			return id
		}
	}
	return ""
}
