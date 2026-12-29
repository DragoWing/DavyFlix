package catalog

// davyflixNextUpReleaseLateral follows nextUpReleaseLateral and decides when a
// next-up episode of a virtual library came out.
//
// DavyFlix fork: upstream uses the moment the episode reached the library. A
// virtual library adds every aired season of a series at once, so an old
// series moved to the front when a collection sync or a new listing added its
// files, ahead of a series whose next episode had just aired. A virtual episode
// therefore goes by its air date, refined to the arrival when it arrived around
// that date. Without an air date, or before it, nothing says it is new.
// Files on disk keep the upstream rule.
const davyflixNextUpReleaseLateral = `
		LEFT JOIN LATERAL (
			SELECT CASE
				WHEN NOT EXISTS (
					SELECT 1 FROM media_files vf
					WHERE vf.episode_id = e_rel.content_id
					  AND vf.missing_since IS NULL
					  AND (vf.container = 'virtual' OR vf.file_path LIKE 'virtual://%%')
				) THEN released.released_at
				WHEN released.released_at BETWEEN e_rel.air_date - interval '2 days' AND e_rel.air_date + interval '14 days'
					THEN released.released_at
				WHEN e_rel.air_date <= now() THEN e_rel.air_date::timestamptz
			END AS released_at
			FROM episodes e_rel
			WHERE e_rel.content_id = next_ep.content_id
		) came_out ON true`
