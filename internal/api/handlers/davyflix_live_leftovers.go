package handlers

// davyflixStillReporting leaves a playing session out of the live overview once
// nothing was heard of it for a minute and no server holds it. After a server
// restart such a session stays open for five minutes (lifecyclePlayingGrace), so
// that its viewer can carry on; the overview showed it as playing all that time,
// also when the viewer had long opened something else. A viewer who carries on
// reports within seconds and is listed again. DavyFlix fork.
const davyflixStillReporting = `
	  AND (lc.state = 'paused' OR GREATEST(a.updated_at, lc.updated_at, lc.activity_at) > NOW() - INTERVAL '1 minute')`
